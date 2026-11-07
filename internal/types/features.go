package types

import (
	"context"
	"net/http"
	"net/url"
)

// Decision is the outcome of a navigation policy check.
type Decision int

const (
	// DecisionAllow loads the URL in the webview.
	DecisionAllow Decision = iota
	// DecisionDeny cancels the navigation.
	DecisionDeny
	// DecisionOpenExternal cancels the navigation and opens the URL with the OS.
	DecisionOpenExternal
	// DecisionDownload cancels the navigation and reports it to OnDownload.
	DecisionDownload
)

// PolicyFunc classifies a navigation. A nil policy allows every URL.
type PolicyFunc func(r *http.Request) Decision

// Download describes a navigation the policy classified as a file download.
// The library does not write the response body. Callers fetch URL with the
// profile cookie jar when they want the bytes.
type Download struct {
	URL           string
	SuggestedName string
	MIME          string
}

// DialogHandler answers native dialogs. Headless mode calls it so tests can
// exercise success paths. Native backends keep their OS dialogs.
type DialogHandler interface {
	OpenDialog(opts OpenDialogOptions) ([]string, error)
	SaveDialog(opts SaveDialogOptions) (string, error)
	MessageDialog(opts MessageDialogOptions) (DialogResult, error)
}

// Appearance is the OS light or dark setting.
type Appearance int

const (
	AppearanceLight Appearance = iota
	AppearanceDark
)

// Theme is the set of tokens injected as CSS variables on :root.
type Theme struct {
	Appearance    Appearance
	Accent        string
	ReducedMotion bool
	Locale        string
}

// WindowState is the persisted geometry of a window.
type WindowState struct {
	X          int
	Y          int
	Width      int
	Height     int
	Fullscreen bool
	Zoom       float64
	DevTools   bool
}

// Capturer takes a picture of the current document.
type Capturer interface {
	CapturePNG(ctx context.Context) ([]byte, error)
	PrintPDF(ctx context.Context) ([]byte, error)
}

// CookiePuller reads cookies currently held by the native webview.
type CookiePuller interface {
	PullCookies() ([]Cookie, error)
}

// LoginPredicate reports whether a sign-in flow is finished.
type LoginPredicate func(cookies []Cookie) bool

// OpenURLFunc receives a deep link.
type OpenURLFunc func(u *url.URL)
