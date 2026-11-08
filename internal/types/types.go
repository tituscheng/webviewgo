package types

import (
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"time"
)

// Options configures a new WebView instance.
type Options struct {
	DataDir   string
	AppName   string
	Profile   string
	Title     string
	Width     int
	Height    int
	Resizable bool
	// HideDock keeps this macOS process out of the Dock. A helper that lives
	// inside another app bundle otherwise shows a second copy of that icon.
	HideDock    bool
	Frameless   bool
	Transparent bool
	Center      bool
	UserAgent   string
	// Proxy configures an upstream HTTP proxy for the webview's network stack.
	//
	// Not yet implemented by any backend; setting it currently has no effect.
	Proxy    *url.URL
	Devtools bool
	Headless bool
	Logger   *slog.Logger
	// OnDrop is invoked when files are dropped onto the window.
	//
	// Not yet implemented by any backend; the callback is currently never
	// invoked.
	OnDrop func(files []string)
	// Schemes registers custom URL scheme handlers before the native webview is
	// created. Required on macOS where WKURLSchemeHandler must be installed on
	// WKWebViewConfiguration prior to WKWebView creation. Handlers registered
	// here are also applied on Linux and headless backends at creation time.
	Schemes map[string]SchemeHandler

	// Policy classifies navigations. Nil allows every URL. macOS also applies
	// the policy to navigations that start inside the page.
	Policy PolicyFunc

	// OnDownload runs when Policy returns DecisionDownload, and on macOS when
	// the response MIME type cannot be shown.
	OnDownload func(Download) error

	// VirtualHost is the hostname of a loopback HTTP server that serves Handler
	// or Root. It must be "localhost", "127.0.0.1", or a name ending in
	// ".localhost" so the origin is a secure context. The bound URL is
	// available from WebView.VirtualURL.
	VirtualHost string

	// Handler serves VirtualHost. It takes precedence over Root.
	Handler http.Handler

	// Root serves VirtualHost when Handler is nil.
	Root fs.FS

	// RestoreWindow loads bounds, zoom, and the DevTools flag from the profile
	// database, and writes them again when the webview is destroyed.
	RestoreWindow bool

	// InjectTheme installs the OS appearance as CSS variables on :root.
	InjectTheme bool

	// SingleInstance allows one live process per profile directory. A second
	// New forwards LaunchURL to the first and returns ErrAlreadyRunning.
	SingleInstance bool

	// LaunchURL is delivered to OnOpenURL in the primary process. A secondary
	// process forwards it over the instance socket instead of opening a window.
	LaunchURL string

	// OnOpenURL receives deep links delivered to the primary instance.
	OnOpenURL OpenURLFunc

	// Dialogs answers dialogs in headless mode. Native backends ignore it.
	Dialogs DialogHandler
}

// Cookie represents an HTTP cookie with session isolation.
type Cookie struct {
	SessionID string
	Name      string
	Value     string
	Domain    string
	Path      string
	Expires   time.Time
	Secure    bool
	HTTPOnly  bool
	// HostOnly marks a cookie that may only be sent to the exact host that set
	// it (i.e. the cookie was set without an explicit Domain attribute). When
	// false the cookie is a domain cookie and also matches subdomains.
	HostOnly bool
	SameSite SameSite
	Raw      string
}

// SameSite describes the SameSite attribute.
type SameSite int

const (
	// SameSiteDefault means the cookie did not specify SameSite. Browsers
	// treat this as Lax. Zero value so unset cookies are not synced as None.
	SameSiteDefault SameSite = iota
	SameSiteLax
	SameSiteStrict
	SameSiteNone
)

// CookieManager controls cookie storage and synchronization.
type CookieManager interface {
	SetCookie(c Cookie) error
	GetCookies(url string, sessionID string) ([]Cookie, error)
	DeleteCookie(name, domain, path string) error
	Clear() error
	ClearSession(sessionID string) error
	SaveSession(sessionID string) error
	LoadSession(sessionID string) error
	AsJar() http.CookieJar
	// Ingest stores cookies observed from the native webview. It does not
	// push them back to the native store.
	Ingest(cookies []Cookie) error
	Close() error
}

// SchemeHandler handles requests for a custom URL scheme.
type SchemeHandler func(req *Request) *Response

// Request represents a custom scheme request.
type Request struct {
	Method  string
	URL     string
	Headers http.Header
	Body    []byte
}

// Response is the handler's reply.
type Response struct {
	StatusCode    int
	Headers       http.Header
	Body          io.Reader
	ContentLength int64
}

// Hint controls how window size is interpreted.
type Hint int

const (
	HintNone Hint = iota
	HintMin
	HintMax
	HintFixed
)

// DialogResult is the outcome of a message dialog.
type DialogResult int

const (
	DialogCancel DialogResult = iota
	DialogOK
	DialogYes
	DialogNo
	DialogAbort
	DialogRetry
	DialogIgnore
)

// DialogLevel controls the message dialog icon.
type DialogLevel int

const (
	DialogInfo DialogLevel = iota
	DialogWarning
	DialogError
	DialogQuestion
)

// DialogButtons controls which buttons appear.
type DialogButtons int

const (
	DialogButtonsOK DialogButtons = iota
	DialogButtonsOKCancel
	DialogButtonsYesNo
	DialogButtonsYesNoCancel
	DialogButtonsRetryCancel
	DialogButtonsAbortRetryIgnore
)

// OpenDialogOptions configures a file-open dialog.
type OpenDialogOptions struct {
	Title         string
	Directory     string
	DefaultFile   string
	Filters       []FileFilter
	AllowFiles    bool
	AllowDirs     bool
	AllowMultiple bool
}

// SaveDialogOptions configures a file-save dialog.
type SaveDialogOptions struct {
	Title       string
	Directory   string
	DefaultFile string
	Filters     []FileFilter
}

// MessageDialogOptions configures a message dialog.
type MessageDialogOptions struct {
	Title   string
	Message string
	Level   DialogLevel
	Buttons DialogButtons
}

// FileFilter describes a file type filter for dialogs.
type FileFilter struct {
	DisplayName string
	Pattern     string
}

// DefaultOptions returns Options with sensible defaults.
func DefaultOptions() Options {
	return Options{
		Title:     "WebView",
		Width:     1024,
		Height:    768,
		Resizable: true,
		Center:    true,
		Profile:   "default",
		Logger:    slog.Default(),
	}
}
