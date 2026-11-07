package webview

import "errors"

// ErrNavigationDenied is returned when Policy rejects a URL.
var ErrNavigationDenied = errors.New("webview: navigation denied")

// ErrAlreadyRunning is returned when SingleInstance finds a live primary
// process. LaunchURL has already been forwarded.
var ErrAlreadyRunning = errors.New("webview: another instance is running")

// ErrNotScripted is returned by Call on a native webview. Call runs bindings
// in-process and is available on the headless backend.
var ErrNotScripted = errors.New("webview: Call is only available on the headless backend")

// ErrCaptureUnavailable is returned when the backend cannot snapshot the page.
var ErrCaptureUnavailable = errors.New("webview: capture is not available")

// errNavigationHandled means the policy consumed the URL.
var errNavigationHandled = errors.New("webview: navigation handled")
