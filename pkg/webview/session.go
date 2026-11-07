package webview

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/tituscheng/webviewgo/internal/cookie"
	"github.com/tituscheng/webviewgo/internal/profile"
	"github.com/tituscheng/webviewgo/internal/types"
)

// SessionOptions selects the profile a Session stores cookies in.
type SessionOptions struct {
	AppName string
	Profile string
	DataDir string
	Logger  *slog.Logger
}

// Session is a cookie jar and profile that can outlive any window.
// owned is false when the session borrows an App's manager. Close is then
// a no-op so a caller cannot shut the database out from under live windows.
type Session struct {
	prof   *profile.Profile
	cm     *cookie.Manager
	logger *slog.Logger
	owned  bool
}

// OpenSession opens the profile cookie database without creating a window.
func OpenSession(opts SessionOptions) (*Session, error) {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	prof, err := profile.New(opts.AppName, opts.Profile, opts.DataDir)
	if err != nil {
		return nil, err
	}
	cm, err := cookie.NewManager(prof.CookieDB())
	if err != nil {
		return nil, err
	}
	return &Session{prof: prof, cm: cm, logger: opts.Logger, owned: true}, nil
}

// Jar returns the http.CookieJar backed by this session.
func (s *Session) Jar() http.CookieJar { return s.cm.AsJar() }

// CookieManager returns the session's cookie store.
func (s *Session) CookieManager() CookieManager { return s.cm }

// ProfileDir returns the directory that holds the cookie database.
func (s *Session) ProfileDir() string { return s.prof.Dir }

// Close releases the cookie database when this session opened it.
// A session borrowed from App.Session does not close the shared database.
func (s *Session) Close() error {
	if s == nil || s.cm == nil || !s.owned {
		return nil
	}
	return s.cm.Close()
}

// UntilCookie matches a non-empty cookie of the given name.
func UntilCookie(name string) LoginPredicate {
	return func(cookies []Cookie) bool {
		for _, c := range cookies {
			if c.Name == name && c.Value != "" {
				return true
			}
		}
		return false
	}
}

// Login opens a window on pageURL and closes it when until reports success
// or ctx is cancelled. The window shares this session's cookie database, so
// cookies observed from the page are visible through Jar afterwards.
func (s *Session) Login(ctx context.Context, pageURL string, until LoginPredicate) error {
	return s.LoginWith(ctx, pageURL, until, Options{})
}

// LoginWith is Login with extra window options. Headless is honored so tests
// can complete a sign-in without a display.
//
// LoginWith runs the platform event loop on the calling goroutine. Call it
// from the main goroutine, and do not call it while another window is already
// inside Run. The cookie predicate runs on a side goroutine, which terminates
// the window when it matches.
func (s *Session) LoginWith(ctx context.Context, pageURL string, until LoginPredicate, opts Options) error {
	if s == nil || s.cm == nil {
		return fmt.Errorf("webview: login: nil session")
	}
	if until == nil {
		return fmt.Errorf("webview: login: nil predicate")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if opts.Title == "" {
		opts.Title = "Sign in"
	}
	if opts.Width == 0 {
		opts.Width = 480
	}
	if opts.Height == 0 {
		opts.Height = 720
	}
	opts.DataDir = s.prof.Dir
	opts.AppName = s.prof.AppName
	opts.Profile = s.prof.Name
	opts.Logger = s.logger
	opts.SingleInstance = false

	wv, err := open(ctx, opts, s.prof, s.cm, true)
	if err != nil {
		return err
	}
	defer func() { _ = wv.Destroy() }()

	if err := wv.Navigate(pageURL); err != nil {
		return err
	}

	stop := make(chan struct{})
	var (
		mu      sync.Mutex
		outcome error
		decided bool
	)
	finish := func(err error) {
		mu.Lock()
		if !decided {
			decided = true
			outcome = err
		}
		mu.Unlock()
		wv.Terminate()
	}

	go func() {
		ticker := time.NewTicker(50 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ctx.Done():
				finish(ctx.Err())
				return
			case <-ticker.C:
				cookies, err := s.cm.GetCookies(pageURL, "")
				if err != nil {
					s.logger.Debug("login cookie poll failed", "err", err)
					continue
				}
				if until(cookies) {
					finish(nil)
					return
				}
			}
		}
	}()

	runErr := wv.Run()
	close(stop)
	mu.Lock()
	if !decided {
		decided = true
		if runErr != nil {
			outcome = runErr
		} else {
			outcome = fmt.Errorf("webview: login window closed")
		}
	}
	out := outcome
	mu.Unlock()
	return out
}

// ensure Session's manager satisfies the public interface.
var _ types.CookieManager = (*cookie.Manager)(nil)
