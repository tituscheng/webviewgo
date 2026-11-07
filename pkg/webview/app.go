package webview

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"

	"github.com/tituscheng/webviewgo/internal/cookie"
	"github.com/tituscheng/webviewgo/internal/profile"
)

// App owns one profile, one cookie database, and any number of windows.
type App struct {
	base   Options
	prof   *profile.Profile
	cm     *cookie.Manager
	inst   *Instance
	logger *slog.Logger
	onOpen func(*url.URL)
}

// NewApp opens the profile and, when SingleInstance is set, takes the
// process lock. A second call in another process returns ErrAlreadyRunning
// after forwarding LaunchURL.
func NewApp(opts Options) (*App, error) {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Profile == "" {
		opts.Profile = "default"
	}
	prof, err := profile.New(opts.AppName, opts.Profile, opts.DataDir)
	if err != nil {
		return nil, err
	}
	cm, err := cookie.NewManager(prof.CookieDB())
	if err != nil {
		return nil, err
	}
	app := &App{
		base:   opts,
		prof:   prof,
		cm:     cm,
		logger: opts.Logger,
		onOpen: opts.OnOpenURL,
	}
	if opts.SingleInstance {
		inst, err := AcquireInstance(prof.Dir, opts.LaunchURL, app.deliver)
		if err != nil {
			_ = cm.Close()
			return nil, err
		}
		app.inst = inst
	}
	return app, nil
}

func (a *App) deliver(raw string) {
	if a.onOpen == nil || raw == "" {
		return
	}
	u, err := url.Parse(raw)
	if err != nil {
		a.logger.Warn("deep link parse failed", "err", err)
		return
	}
	a.onOpen(u)
}

// Session returns the shared cookie session.
func (a *App) Session() *Session {
	return &Session{prof: a.prof, cm: a.cm, logger: a.logger, owned: false}
}

// ProfileDir returns the profile directory.
func (a *App) ProfileDir() string { return a.prof.Dir }

// NewWindow opens a window that shares the app cookie database and profile.
func (a *App) NewWindow(ctx context.Context, opts Options) (WebView, error) {
	if a == nil || a.cm == nil {
		return nil, fmt.Errorf("webview: new window: nil app")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if opts.Title == "" {
		opts.Title = a.base.Title
	}
	if opts.Width == 0 {
		opts.Width = a.base.Width
	}
	if opts.Height == 0 {
		opts.Height = a.base.Height
	}
	if opts.Logger == nil {
		opts.Logger = a.logger
	}
	if opts.Schemes == nil {
		opts.Schemes = a.base.Schemes
	}
	if opts.Policy == nil {
		opts.Policy = a.base.Policy
	}
	if opts.OnDownload == nil {
		opts.OnDownload = a.base.OnDownload
	}
	if opts.Handler == nil {
		opts.Handler = a.base.Handler
	}
	if opts.Root == nil {
		opts.Root = a.base.Root
	}
	if opts.VirtualHost == "" {
		opts.VirtualHost = a.base.VirtualHost
	}
	opts.DataDir = a.prof.Dir
	opts.AppName = a.prof.AppName
	opts.Profile = a.prof.Name
	opts.SingleInstance = false
	opts.Headless = opts.Headless || a.base.Headless
	opts.InjectTheme = opts.InjectTheme || a.base.InjectTheme
	opts.RestoreWindow = opts.RestoreWindow || a.base.RestoreWindow
	return open(ctx, opts, a.prof, a.cm, true)
}

// Close destroys no windows by itself. It releases the cookie database and
// the single-instance lock. Close windows before calling Close.
func (a *App) Close() error {
	var err error
	if a.inst != nil {
		err = a.inst.Close()
	}
	if a.cm != nil {
		if cerr := a.cm.Close(); err == nil {
			err = cerr
		}
	}
	return err
}
