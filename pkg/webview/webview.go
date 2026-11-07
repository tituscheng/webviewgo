package webview

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/tituscheng/webviewgo/internal/cookie"
	"github.com/tituscheng/webviewgo/internal/core"
	"github.com/tituscheng/webviewgo/internal/js"
	"github.com/tituscheng/webviewgo/internal/profile"
	"github.com/tituscheng/webviewgo/internal/state"
	"github.com/tituscheng/webviewgo/internal/types"
)

// WebView is the primary interface for controlling a native webview window.
type WebView interface {
	Run() error
	Terminate()
	Destroy() error

	SetTitle(title string)
	SetSize(width, height int, hint Hint)
	SetMinSize(width, height int)
	SetMaxSize(width, height int)
	SetFullscreen(fullscreen bool)
	SetAlwaysOnTop(alwaysOnTop bool)
	Show()
	Hide()

	Navigate(url string) error
	LoadHTML(html, baseURL string) error
	Reload()
	Back()
	Forward()

	Eval(script string) error
	// Init installs script at document start on every navigation, including
	// subframes, and evaluates it once in the current document. Use this for
	// page hooks that must survive a full load. Eval alone is wiped on navigation.
	Init(script string) error
	Bind(name string, fn any) error

	// BindRaw is the high-performance variant of Bind. It bypasses reflection
	// and the standard JSON (de)serialization used by Bind. The handler receives
	// the raw JSON-encoded argument array (as produced by the browser's
	// postMessage) and must return a JSON-encoded value (as a string that will
	// be inserted directly into the resolve expression).
	//
	// Use BindRaw for hot paths where you control serialization (e.g. with
	// jsoniter, msgpack, protobuf, or a binary format encoded inside a JSON string).
	BindRaw(name string, fn func(args json.RawMessage) (json.RawMessage, error)) error

	CookieManager() CookieManager
	RegisterScheme(scheme string, handler SchemeHandler) error

	OpenDialog(opts OpenDialogOptions) ([]string, error)
	SaveDialog(opts SaveDialogOptions) (string, error)
	MessageDialog(opts MessageDialogOptions) (DialogResult, error)

	ClipboardReadText() (string, error)
	ClipboardWriteText(text string) error
	Notify(title, body string) error

	// VirtualURL is the loopback origin for Options.VirtualHost.
	// It is empty when no virtual host was configured.
	VirtualURL() string
	// Events is the Go and page event bus.
	Events() *Bus
	// Call invokes a binding in-process. Native windows return ErrNotScripted.
	Call(name string, args ...any) (json.RawMessage, error)
	// CapturePNG returns a PNG of the current document.
	CapturePNG(ctx context.Context) ([]byte, error)
	// PrintPDF returns a PDF of the current document.
	PrintPDF(ctx context.Context) ([]byte, error)
	// SetZoom sets the page zoom and includes it in RestoreWindow.
	SetZoom(z float64)
	// RefreshTheme rewrites the injected appearance CSS variables.
	RefreshTheme() error
}

// webview is the concrete implementation of WebView.
type webview struct {
	platform    core.Platform
	cm          types.CookieManager
	logger      *slog.Logger
	mu          sync.RWMutex
	ctx         context.Context
	cancel      context.CancelFunc
	userAgent   string
	uaInjected  bool
	prof        *profile.Profile
	sharedCM    bool
	policy      types.PolicyFunc
	onDownload  func(types.Download) error
	events      *Bus
	vhost       *virtualHost
	instance    *Instance
	stateDB     *sql.DB
	stateMu     sync.Mutex
	restore     bool
	injectTheme bool
	themeJS     string
	approved    map[string]int
	win         types.WindowState
	releaseSync func()
	releaseSlot func()
	destroyed   bool
}

var openExternalFn = core.OpenExternal

// New creates a WebView with the given options.
func New(opts Options) (WebView, error) {
	return NewWithContext(context.Background(), opts)
}

// NewWithContext creates a WebView bound to a context.
func NewWithContext(ctx context.Context, opts Options) (WebView, error) {
	return open(ctx, opts, nil, nil, false)
}

func open(ctx context.Context, opts Options, prof *profile.Profile, cm *cookie.Manager, shared bool) (*webview, error) {
	if opts.Profile == "" {
		opts.Profile = "default"
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.AppName == "" && opts.DataDir == "" && prof == nil {
		if exe := os.Args[0]; exe != "" {
			opts.AppName = filepath.Base(exe)
		} else {
			opts.AppName = "webviewgo"
		}
	}

	var err error
	if prof == nil {
		prof, err = profile.New(opts.AppName, opts.Profile, opts.DataDir)
		if err != nil {
			return nil, fmt.Errorf("webview: resolve profile: %w", err)
		}
	}

	var inst *Instance
	if opts.SingleInstance {
		inst, err = AcquireInstance(prof.Dir, opts.LaunchURL, func(raw string) {
			if opts.OnOpenURL == nil || raw == "" {
				return
			}
			u, perr := url.Parse(raw)
			if perr != nil {
				opts.Logger.Warn("deep link parse failed", "err", perr)
				return
			}
			opts.OnOpenURL(u)
		})
		if err != nil {
			return nil, err
		}
	}

	win := types.WindowState{Width: opts.Width, Height: opts.Height, DevTools: opts.Devtools, Zoom: 1}
	var stateDB *sql.DB
	if opts.RestoreWindow {
		stateDB, err = prof.OpenDB("state")
		if err != nil {
			if inst != nil {
				_ = inst.Close()
			}
			return nil, err
		}
		if err := state.Migrate(ctx, stateDB); err != nil {
			_ = stateDB.Close()
			if inst != nil {
				_ = inst.Close()
			}
			return nil, err
		}
		if saved, ok, lerr := state.Load(ctx, stateDB); lerr != nil {
			_ = stateDB.Close()
			if inst != nil {
				_ = inst.Close()
			}
			return nil, lerr
		} else if ok {
			win = saved
			if saved.Width > 0 {
				opts.Width = saved.Width
			}
			if saved.Height > 0 {
				opts.Height = saved.Height
			}
			opts.Devtools = opts.Devtools || saved.DevTools
			opts.Center = false
		}
	}

	opts.Schemes = logSchemes(opts.Logger, opts.Schemes)
	releaseSlot, err := acquireNativeWindow(opts.Headless)
	if err != nil {
		closeQuiet(stateDB, inst)
		return nil, err
	}
	p, err := core.New(opts)
	if err != nil {
		releaseSlot()
		closeQuiet(stateDB, inst)
		return nil, fmt.Errorf("webview: create platform backend: %w", err)
	}

	ownsCM := cm == nil
	if cm == nil {
		cm, err = cookie.NewManager(prof.CookieDB())
		if err != nil {
			releaseSlot()
			_ = p.Destroy()
			closeQuiet(stateDB, inst)
			return nil, fmt.Errorf("webview: open cookie manager: %w", err)
		}
	}

	ctx, cancel := context.WithCancel(ctx)
	wv := &webview{
		platform:    p,
		cm:          cm,
		logger:      opts.Logger,
		ctx:         ctx,
		cancel:      cancel,
		prof:        prof,
		sharedCM:    shared && !ownsCM,
		policy:      opts.Policy,
		onDownload:  opts.OnDownload,
		instance:    inst,
		stateDB:     stateDB,
		restore:     opts.RestoreWindow,
		injectTheme: opts.InjectTheme,
		win:         win,
		releaseSlot: releaseSlot,
	}
	wv.events = newBus(wv)

	if opts.UserAgent != "" {
		if setter, ok := p.(interface{ SetUserAgent(string) }); ok {
			setter.SetUserAgent(opts.UserAgent)
		} else {
			wv.userAgent = opts.UserAgent
		}
	}

	wv.attachHooks()
	if err := wv.startVirtualHost(opts); err != nil {
		_ = wv.Destroy()
		return nil, err
	}
	wv.installRuntimeScripts()
	wv.restoreFrame()
	wv.startCookiePoll()

	go func() {
		<-ctx.Done()
		wv.Terminate()
	}()
	return wv, nil
}

func closeQuiet(db *sql.DB, inst *Instance) {
	if db != nil {
		_ = db.Close()
	}
	if inst != nil {
		_ = inst.Close()
	}
}

func (w *webview) Run() error {
	return w.platform.Run()
}

func (w *webview) Terminate() {
	_ = w.saveWindowState()
	w.cancel()
	w.platform.Terminate()
}

func (w *webview) Destroy() error {
	w.mu.Lock()
	if w.destroyed {
		w.mu.Unlock()
		return nil
	}
	w.destroyed = true
	release := w.releaseSlot
	w.mu.Unlock()

	saveErr := w.saveWindowState()
	if w.releaseSync != nil {
		w.releaseSync()
	}
	if release != nil {
		release()
	}
	w.cancel()
	if w.vhost != nil {
		_ = w.vhost.Close()
	}
	if w.instance != nil {
		_ = w.instance.Close()
	}
	w.closeStateDB()
	if w.cm != nil && !w.sharedCM {
		if err := w.cm.Close(); err != nil {
			w.logger.Warn("cookie manager close failed", "error", err)
		}
	}
	if err := w.platform.Destroy(); err != nil {
		return errors.Join(saveErr, err)
	}
	return saveErr
}

func (w *webview) SetTitle(title string)           { w.platform.SetTitle(title) }
func (w *webview) SetMinSize(width, height int)    { w.platform.SetMinSize(width, height) }
func (w *webview) SetMaxSize(width, height int)    { w.platform.SetMaxSize(width, height) }
func (w *webview) SetAlwaysOnTop(alwaysOnTop bool) { w.platform.SetAlwaysOnTop(alwaysOnTop) }
func (w *webview) Show()                           { w.platform.Show() }
func (w *webview) Hide()                           { w.platform.Hide() }
func (w *webview) Navigate(rawURL string) error {
	start := time.Now()
	defer func() {
		w.logger.Debug("navigate", "url", rawURL, "ms", time.Since(start).Milliseconds())
	}()
	skip, err := w.decide(rawURL)
	if err != nil {
		return err
	}
	if skip {
		return nil
	}
	// The macOS delegate classifies the same load. The token makes that
	// second call allow it without running Policy again.
	w.noteApproved(rawURL)
	w.injectUserAgent()
	if err := w.platform.Navigate(rawURL); err != nil {
		w.unnoteApproved(rawURL)
		return err
	}
	return nil
}

func (w *webview) LoadHTML(html, baseURL string) error {
	if baseURL != "" && !w.hasNavigationDelegate() {
		skip, err := w.decide(baseURL)
		if err != nil {
			return err
		}
		if skip {
			return nil
		}
	}
	w.injectUserAgent()
	return w.platform.LoadHTML(html, baseURL)
}

func (w *webview) injectUserAgent() {
	w.mu.Lock()
	if w.userAgent == "" || w.uaInjected {
		w.mu.Unlock()
		return
	}
	w.uaInjected = true
	ua := w.userAgent
	w.mu.Unlock()

	script := fmt.Sprintf(`navigator.__defineGetter__('userAgent', function(){ return %q; });`, ua)
	if err := w.platform.Eval(script); err != nil {
		w.logger.Warn("user-agent fallback injection failed", "error", err)
	}
}
func (w *webview) Reload()                  { w.platform.Reload() }
func (w *webview) Back()                    { w.platform.Back() }
func (w *webview) Forward()                 { w.platform.Forward() }
func (w *webview) Eval(script string) error { return w.platform.Eval(script) }

func (w *webview) Init(script string) error { return w.platform.Init(script) }

func (w *webview) Bind(name string, fn any) error {
	start := time.Now()
	defer func() {
		w.logger.Debug("bind", "name", name, "ms", time.Since(start).Milliseconds())
	}()
	if !isValidJSIdentifier(name) {
		return fmt.Errorf("webview: Bind %q: name must be a valid JavaScript identifier", name)
	}
	bridge, err := js.Wrap(fn)
	if err != nil {
		return fmt.Errorf("webview: Bind %q: %w", name, err)
	}
	return w.platform.Bind(name, bridge)
}

func (w *webview) BindRaw(name string, fn func(args json.RawMessage) (json.RawMessage, error)) error {
	if !isValidJSIdentifier(name) {
		return fmt.Errorf("webview: BindRaw %q: name must be a valid JavaScript identifier", name)
	}
	return w.platform.BindRaw(name, fn)
}

// isValidJSIdentifier reports whether name is a safe top-level identifier to
// interpolate into the injected bridge script. This prevents script injection
// through the binding name (which is otherwise written verbatim into JS).
func isValidJSIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_', r == '$':
			// always allowed
		case (r >= '0' && r <= '9') && i > 0:
			// digits allowed, but not as the first character
		default:
			return false
		}
	}
	return true
}

func (w *webview) CookieManager() CookieManager {
	return w.cm
}

func (w *webview) RegisterScheme(scheme string, handler SchemeHandler) error {
	if err := w.platform.RegisterScheme(scheme, logScheme(w.logger, scheme, handler)); err != nil {
		return fmt.Errorf("webview: RegisterScheme %q: %w", scheme, err)
	}
	return nil
}

func (w *webview) OpenDialog(opts OpenDialogOptions) ([]string, error) {
	if !opts.AllowFiles && !opts.AllowDirs {
		opts.AllowFiles = true
	}
	return w.platform.OpenDialog(opts)
}

func (w *webview) SaveDialog(opts SaveDialogOptions) (string, error) {
	return w.platform.SaveDialog(opts)
}

func (w *webview) MessageDialog(opts MessageDialogOptions) (DialogResult, error) {
	return w.platform.MessageDialog(opts)
}

func (w *webview) ClipboardReadText() (string, error)   { return w.platform.ClipboardReadText() }
func (w *webview) ClipboardWriteText(text string) error { return w.platform.ClipboardWriteText(text) }
func (w *webview) Notify(title, body string) error      { return w.platform.Notify(title, body) }

func (w *webview) VirtualURL() string {
	if w.vhost == nil {
		return ""
	}
	return w.vhost.URL
}

func (w *webview) Events() *Bus { return w.events }

func (w *webview) Call(name string, args ...any) (json.RawMessage, error) {
	caller, ok := w.platform.(interface {
		Call(name string, args []any) (json.RawMessage, error)
	})
	if !ok {
		return nil, ErrNotScripted
	}
	return caller.Call(name, args)
}

func (w *webview) CapturePNG(ctx context.Context) ([]byte, error) {
	c, ok := w.platform.(types.Capturer)
	if !ok {
		return nil, ErrCaptureUnavailable
	}
	return c.CapturePNG(ctx)
}

func (w *webview) PrintPDF(ctx context.Context) ([]byte, error) {
	c, ok := w.platform.(types.Capturer)
	if !ok {
		return nil, ErrCaptureUnavailable
	}
	return c.PrintPDF(ctx)
}

func (w *webview) SetZoom(z float64) {
	if z <= 0 {
		return
	}
	w.mu.Lock()
	w.win.Zoom = z
	w.mu.Unlock()
	if p, ok := w.platform.(interface{ SetZoom(float64) }); ok {
		p.SetZoom(z)
	}
}

func (w *webview) SetSize(width, height int, hint Hint) {
	w.mu.Lock()
	w.win.Width = width
	w.win.Height = height
	w.mu.Unlock()
	w.platform.SetSize(width, height, hint)
}

func (w *webview) SetFullscreen(fullscreen bool) {
	w.mu.Lock()
	w.win.Fullscreen = fullscreen
	w.mu.Unlock()
	w.platform.SetFullscreen(fullscreen)
}

var _ WebView = (*webview)(nil)

// Compile-time interface checks for internal wiring.
var _ CookieManager = (*cookie.Manager)(nil)
var _ http.CookieJar = (*cookie.Jar)(nil)
