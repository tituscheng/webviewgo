package webview

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/tituscheng/webviewgo/internal/core"
	"github.com/tituscheng/webviewgo/internal/state"
	"github.com/tituscheng/webviewgo/internal/types"
)

func (w *webview) attachHooks() {
	if setter, ok := w.platform.(interface {
		SetPolicy(func(string) types.Decision)
	}); ok {
		setter.SetPolicy(w.classify)
	}
	if setter, ok := w.platform.(interface {
		SetDownloadHandler(func(types.Download) error)
	}); ok {
		setter.SetDownloadHandler(w.onDownload)
	}
	if setter, ok := w.platform.(interface {
		SetEventHandler(func(string, json.RawMessage))
	}); ok {
		setter.SetEventHandler(func(name string, payload json.RawMessage) {
			if w.events != nil {
				w.events.Dispatch(name, payload)
			}
		})
	}
	if syncer, ok := w.platform.(interface {
		SyncCookiesToNative([]types.Cookie) error
	}); ok {
		if setter, ok := w.cm.(interface {
			PushSync(func([]types.Cookie) error) func()
		}); ok {
			w.releaseSync = setter.PushSync(syncer.SyncCookiesToNative)
		}
	}
}

func (w *webview) hasNavigationDelegate() bool {
	_, ok := w.platform.(interface {
		SetPolicy(func(string) types.Decision)
	})
	return ok
}

// noteApproved records that Navigate already classified raw. The platform
// delegate consumes the token and allows the load without calling Policy again.
func (w *webview) noteApproved(raw string) {
	if w.policy == nil || !w.hasNavigationDelegate() {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.approved == nil {
		w.approved = map[string]int{}
	}
	w.approved[raw]++
}

func (w *webview) unnoteApproved(raw string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := w.approved[raw]
	if n <= 1 {
		delete(w.approved, raw)
		return
	}
	w.approved[raw] = n - 1
}

func (w *webview) classify(raw string) types.Decision {
	w.mu.Lock()
	if n := w.approved[raw]; n > 0 {
		if n == 1 {
			delete(w.approved, raw)
		} else {
			w.approved[raw] = n - 1
		}
		w.mu.Unlock()
		return types.DecisionAllow
	}
	w.mu.Unlock()
	if w.policy == nil {
		return types.DecisionAllow
	}
	req, err := http.NewRequest(http.MethodGet, raw, nil)
	if err != nil {
		return types.DecisionDeny
	}
	return w.policy(req)
}

func (w *webview) decide(raw string) (skip bool, err error) {
	switch w.classify(raw) {
	case types.DecisionAllow:
		return false, nil
	case types.DecisionOpenExternal:
		if err := openExternalFn(raw); err != nil {
			return false, fmt.Errorf("webview: open external: %w", err)
		}
		return true, nil
	case types.DecisionDownload:
		if w.onDownload == nil {
			return false, ErrNavigationDenied
		}
		if err := w.onDownload(types.Download{URL: raw}); err != nil {
			return false, fmt.Errorf("webview: download: %w", err)
		}
		return true, nil
	default:
		return false, ErrNavigationDenied
	}
}

func (w *webview) startVirtualHost(opts Options) error {
	if opts.VirtualHost == "" && opts.Handler == nil && opts.Root == nil {
		return nil
	}
	host := opts.VirtualHost
	if host == "" {
		host = "app.localhost"
	}
	vh, err := startVirtualHost(host, opts.Root, opts.Handler)
	if err != nil {
		return err
	}
	w.vhost = vh
	return nil
}

func (w *webview) installRuntimeScripts() {
	post := core.WebKitBridgePost
	if p, ok := w.platform.(interface{ BridgePostExpr() string }); ok {
		post = p.BridgePostExpr()
	}
	if err := w.platform.Init(core.EventBootstrap(post)); err != nil {
		w.logger.Debug("bridge bootstrap init failed", "err", err)
	}
	if w.injectTheme {
		script := themeScript(w.currentTheme())
		w.mu.Lock()
		w.themeJS = script
		w.mu.Unlock()
		if err := w.platform.Init(script); err != nil {
			w.logger.Debug("theme init failed", "err", err)
		}
	}
}

func (w *webview) restoreFrame() {
	w.mu.RLock()
	win := w.win
	w.mu.RUnlock()
	if win.Zoom > 0 {
		w.SetZoom(win.Zoom)
	}
	if fr, ok := w.platform.(interface {
		SetFrame(x, y, width, height int)
	}); ok && (win.X != 0 || win.Y != 0) {
		fr.SetFrame(win.X, win.Y, win.Width, win.Height)
	}
	if win.Fullscreen {
		w.SetFullscreen(true)
	}
}

func (w *webview) saveWindowState() error {
	w.stateMu.Lock()
	defer w.stateMu.Unlock()
	if !w.restore || w.stateDB == nil {
		return nil
	}
	st := w.snapshotState()
	// The webview context is already cancelled on Terminate. Saving with it
	// drops the geometry on the normal shutdown path.
	err := state.Save(context.Background(), w.stateDB, st)
	if err != nil {
		w.logger.Warn("save window state failed", "err", err)
	}
	return err
}

func (w *webview) closeStateDB() {
	w.stateMu.Lock()
	defer w.stateMu.Unlock()
	if w.stateDB == nil {
		return
	}
	_ = w.stateDB.Close()
	w.stateDB = nil
}

func (w *webview) snapshotState() types.WindowState {
	if src, ok := w.platform.(interface {
		WindowState() (types.WindowState, bool)
	}); ok {
		if st, ok := src.WindowState(); ok {
			w.mu.Lock()
			if !st.DevTools {
				st.DevTools = w.win.DevTools
			}
			if st.Zoom == 0 {
				st.Zoom = w.win.Zoom
			}
			w.win = st
			w.mu.Unlock()
		}
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.win
}

func (w *webview) startCookiePoll() {
	puller, ok := w.platform.(types.CookiePuller)
	if !ok || w.cm == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-w.ctx.Done():
				return
			case <-ticker.C:
				gen := uint64(0)
				if stamped, ok := w.cm.(interface{ FlushGen() uint64 }); ok {
					gen = stamped.FlushGen()
				}
				cookies, err := puller.PullCookies()
				if err != nil {
					w.logger.Debug("cookie pull failed", "err", err)
					continue
				}
				var ingestErr error
				if stamped, ok := w.cm.(interface {
					IngestFrom(uint64, []types.Cookie) error
				}); ok {
					ingestErr = stamped.IngestFrom(gen, cookies)
				} else {
					ingestErr = w.cm.Ingest(cookies)
				}
				if ingestErr != nil {
					w.logger.Debug("cookie ingest failed", "err", ingestErr)
				}
			}
		}
	}()
}

func logSchemes(logger *slog.Logger, schemes map[string]types.SchemeHandler) map[string]types.SchemeHandler {
	if len(schemes) == 0 {
		return schemes
	}
	out := make(map[string]types.SchemeHandler, len(schemes))
	for name, handler := range schemes {
		out[name] = logScheme(logger, name, handler)
	}
	return out
}

func logScheme(logger *slog.Logger, name string, handler types.SchemeHandler) types.SchemeHandler {
	if handler == nil {
		return nil
	}
	return func(req *types.Request) *types.Response {
		start := time.Now()
		resp := handler(req)
		code := 0
		if resp != nil {
			code = resp.StatusCode
		}
		if logger != nil {
			logger.Debug("scheme request", "scheme", name, "status", code, "ms", time.Since(start).Milliseconds())
		}
		return resp
	}
}
