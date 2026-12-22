// Package compat provides a familiar API for users migrating from
// github.com/webview/webview_go. It wraps the modern pkg/webview API
// with the legacy function names.
package compat

import (
	"fmt"

	"github.com/tituscheng/webviewgo/pkg/webview"
)

// WebView is an alias for compatibility.
type WebView = webview.WebView

// Hint is an alias for compatibility.
type Hint = webview.Hint

const (
	HintNone  = webview.HintNone
	HintMin   = webview.HintMin
	HintMax   = webview.HintMax
	HintFixed = webview.HintFixed
)

// New creates a webview in compatibility mode.
// Must be called from the main goroutine (same as the underlying webview
// package — the core backend locks to the main OS thread in init()).
// Panics on error (matches legacy API). Use NewE for error-returning variant.
func New(debug bool) WebView {
	wv, err := NewE(debug)
	if err != nil {
		panic(fmt.Sprintf("compat: failed to create webview: %v", err))
	}
	return wv
}

// NewE creates a webview in compatibility mode, returning an error instead of panicking.
// Must be called from the main goroutine (same as the underlying webview
// package — the core backend locks to the main OS thread in init()).
func NewE(debug bool) (WebView, error) {
	return webview.New(webview.Options{
		Devtools: debug,
		AppName:  "webviewgo-compat",
	})
}

// Destroy releases the webview. Panics on error (matches legacy API).
// Use DestroyE for error-returning variant.
func Destroy(w WebView) {
	if err := DestroyE(w); err != nil {
		panic(fmt.Sprintf("compat: Destroy failed: %v", err))
	}
}

// DestroyE releases the webview, returning an error instead of panicking.
func DestroyE(w WebView) error {
	return w.Destroy()
}

// Run starts the event loop. Panics on error (matches legacy API).
// Use RunE for error-returning variant.
func Run(w WebView) {
	if err := RunE(w); err != nil {
		panic(fmt.Sprintf("compat: Run failed: %v", err))
	}
}

// RunE starts the event loop, returning an error instead of panicking.
func RunE(w WebView) error {
	return w.Run()
}

// Terminate signals the event loop to stop.
func Terminate(w WebView) {
	w.Terminate()
}

// Navigate loads a URL. Panics on error (matches legacy API).
// Use NavigateE for error-returning variant.
func Navigate(w WebView, url string) {
	if err := NavigateE(w, url); err != nil {
		panic(fmt.Sprintf("compat: Navigate failed: %v", err))
	}
}

// NavigateE loads a URL, returning an error instead of panicking.
func NavigateE(w WebView, url string) error {
	return w.Navigate(url)
}

// SetTitle sets the window title.
func SetTitle(w WebView, title string) {
	w.SetTitle(title)
}

// SetSize sets the window size.
func SetSize(w WebView, width, height int, hint Hint) {
	w.SetSize(width, height, hint)
}

// Bind registers a Go function callable from JS.
func Bind(w WebView, name string, fn any) error {
	return w.Bind(name, fn)
}

// Eval evaluates JavaScript in the webview. Panics on error.
// Use EvalE for error-returning variant.
func Eval(w WebView, script string) {
	if err := EvalE(w, script); err != nil {
		panic(fmt.Sprintf("compat: Eval failed: %v", err))
	}
}

// EvalE evaluates JavaScript in the webview, returning an error instead of panicking.
func EvalE(w WebView, script string) error {
	return w.Eval(script)
}

// Init injects JavaScript before page load (best-effort via eval). Panics on error.
// Use InitE for error-returning variant.
func Init(w WebView, js string) {
	if err := InitE(w, js); err != nil {
		panic(fmt.Sprintf("compat: Init failed: %v", err))
	}
}

// InitE injects JavaScript before page load, returning an error instead of panicking.
func InitE(w WebView, js string) error {
	return w.Eval(js)
}
