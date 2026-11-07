package core

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tituscheng/webviewgo/internal/types"
)

// headlessWebView is a no-UI backend for CI/testing.
type headlessWebView struct {
	mu          sync.RWMutex
	url         string
	html        string
	baseURL     string
	title       string
	width       int
	height      int
	terminated  atomic.Bool
	bindings    map[string]func([]any) (any, error)
	rawBindings map[string]func(json.RawMessage) (json.RawMessage, error)
	schemes     map[string]types.SchemeHandler
	evals       []string
	dialogs     types.DialogHandler
	onEvent     func(string, json.RawMessage)
	x, y        int
	fullscreen  bool
	zoom        float64
	devtools    bool
	userScripts []string
}

func newHeadless(opts types.Options) (Platform, error) {
	w := &headlessWebView{
		title:       opts.Title,
		width:       opts.Width,
		height:      opts.Height,
		bindings:    make(map[string]func([]any) (any, error)),
		rawBindings: make(map[string]func(json.RawMessage) (json.RawMessage, error)),
		schemes:     make(map[string]types.SchemeHandler),
		dialogs:     opts.Dialogs,
		devtools:    opts.Devtools,
		zoom:        1,
	}
	for scheme, handler := range opts.Schemes {
		w.schemes[scheme] = handler
	}
	return w, nil
}

func (w *headlessWebView) Run() error {
	for !w.terminated.Load() {
		// Avoid busy-waiting; 100ms is responsive enough for headless tests.
		time.Sleep(100 * time.Millisecond)
	}
	return nil
}

func (w *headlessWebView) Terminate() {
	w.terminated.Store(true)
}

func (w *headlessWebView) Destroy() error {
	w.Terminate()
	return nil
}

func (w *headlessWebView) SetTitle(title string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.title = title
}

func (w *headlessWebView) SetSize(width, height int, hint types.Hint) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.width = width
	w.height = height
}

func (w *headlessWebView) SetMinSize(width, height int) {}
func (w *headlessWebView) SetMaxSize(width, height int) {}
func (w *headlessWebView) SetFullscreen(fullscreen bool) {
	w.mu.Lock()
	w.fullscreen = fullscreen
	w.mu.Unlock()
}
func (w *headlessWebView) SetAlwaysOnTop(bool) {}
func (w *headlessWebView) Show()               {}
func (w *headlessWebView) Hide()               {}

func (w *headlessWebView) Navigate(urlStr string) error {
	if _, err := url.Parse(urlStr); err != nil {
		return fmt.Errorf("headless: invalid url: %w", err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.url = urlStr
	return nil
}

func (w *headlessWebView) LoadHTML(html, baseURL string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.html = html
	w.baseURL = baseURL
	return nil
}

func (w *headlessWebView) Reload()  {}
func (w *headlessWebView) Back()    {}
func (w *headlessWebView) Forward() {}

func (w *headlessWebView) Eval(script string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.evals = append(w.evals, script)
	return nil
}

func (w *headlessWebView) Init(script string) error {
	w.mu.Lock()
	w.userScripts = append(w.userScripts, script)
	w.mu.Unlock()
	return w.Eval(script)
}

// ReplaceDocumentScript swaps a document-start script recorded by Init.
func (w *headlessWebView) ReplaceDocumentScript(prev, next string) error {
	if prev == next {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for i, s := range w.userScripts {
		if s == prev {
			w.userScripts[i] = next
			return nil
		}
	}
	w.userScripts = append(w.userScripts, next)
	return nil
}

// DocumentScripts returns the document-start scripts installed so far.
func (w *headlessWebView) DocumentScripts() []string {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return append([]string(nil), w.userScripts...)
}

func (w *headlessWebView) Bind(name string, fn func(args []any) (any, error)) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.rawBindings[name]; ok {
		return fmt.Errorf("webview: Bind %q: already bound as raw binding", name)
	}
	w.bindings[name] = fn
	return nil
}

func (w *headlessWebView) BindRaw(name string, fn func(json.RawMessage) (json.RawMessage, error)) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.bindings[name]; ok {
		return fmt.Errorf("webview: BindRaw %q: already bound as normal binding", name)
	}
	if _, ok := w.rawBindings[name]; ok {
		return fmt.Errorf("webview: BindRaw %q: already bound", name)
	}
	w.rawBindings[name] = fn
	return nil
}

func (w *headlessWebView) RegisterScheme(scheme string, handler types.SchemeHandler) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.schemes[scheme] = handler
	return nil
}

func (w *headlessWebView) OpenDialog(opts types.OpenDialogOptions) ([]string, error) {
	if w.dialogs != nil {
		return w.dialogs.OpenDialog(opts)
	}
	return nil, fmt.Errorf("headless: OpenDialog not supported")
}

func (w *headlessWebView) SaveDialog(opts types.SaveDialogOptions) (string, error) {
	if w.dialogs != nil {
		return w.dialogs.SaveDialog(opts)
	}
	return "", fmt.Errorf("headless: SaveDialog not supported")
}

func (w *headlessWebView) MessageDialog(opts types.MessageDialogOptions) (types.DialogResult, error) {
	if w.dialogs != nil {
		return w.dialogs.MessageDialog(opts)
	}
	return types.DialogCancel, fmt.Errorf("headless: MessageDialog not supported")
}

// Call invokes a bound function and returns its JSON result.
func (w *headlessWebView) Call(name string, args []any) (json.RawMessage, error) {
	w.mu.RLock()
	fn := w.bindings[name]
	raw := w.rawBindings[name]
	w.mu.RUnlock()
	if raw != nil {
		b, err := json.Marshal(args)
		if err != nil {
			return nil, fmt.Errorf("headless: marshal args: %w", err)
		}
		return raw(b)
	}
	if fn == nil {
		return nil, fmt.Errorf("webview: unknown binding %q", name)
	}
	res, err := fn(args)
	if err != nil {
		return nil, err
	}
	if res == nil {
		return json.RawMessage("null"), nil
	}
	b, err := json.Marshal(res)
	if err != nil {
		return nil, fmt.Errorf("headless: marshal result: %w", err)
	}
	return b, nil
}

// SetEventHandler receives events posted by page script.
func (w *headlessWebView) SetEventHandler(fn func(string, json.RawMessage)) {
	w.mu.Lock()
	w.onEvent = fn
	w.mu.Unlock()
}

// DeliverEvent is the headless stand-in for a page calling __webviewgo.emit.
func (w *headlessWebView) DeliverEvent(name string, payload json.RawMessage) {
	w.mu.RLock()
	fn := w.onEvent
	w.mu.RUnlock()
	if fn != nil {
		fn(name, payload)
	}
}

// DebugEvals returns scripts passed to Eval.
func (w *headlessWebView) DebugEvals() []string {
	w.mu.RLock()
	defer w.mu.RUnlock()
	out := make([]string, len(w.evals))
	copy(out, w.evals)
	return out
}

// SetZoom records the page zoom used by window-state restore.
func (w *headlessWebView) SetZoom(z float64) {
	w.mu.Lock()
	w.zoom = z
	w.mu.Unlock()
}

// SetFrame records origin and size.
func (w *headlessWebView) SetFrame(x, y, width, height int) {
	w.mu.Lock()
	w.x, w.y, w.width, w.height = x, y, width, height
	w.mu.Unlock()
}

// WindowState returns the geometry recorded by this headless webview.
func (w *headlessWebView) WindowState() (types.WindowState, bool) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return types.WindowState{
		X:          w.x,
		Y:          w.y,
		Width:      w.width,
		Height:     w.height,
		Fullscreen: w.fullscreen,
		Zoom:       w.zoom,
		DevTools:   w.devtools,
	}, true
}

func (w *headlessWebView) lookupBinding(name string) bridgeBindings {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return bridgeBindings{w.rawBindings[name], w.bindings[name]}
}

func (w *headlessWebView) isTerminated() bool {
	return w.terminated.Load()
}

func (w *headlessWebView) ClipboardReadText() (string, error) {
	return "", nil
}

func (w *headlessWebView) ClipboardWriteText(text string) error {
	return nil
}

func (w *headlessWebView) Notify(title, body string) error {
	return nil
}
