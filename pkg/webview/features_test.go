package webview

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func testOpts(dir string) Options {
	return Options{
		Title:    "features",
		Width:    640,
		Height:   480,
		Headless: true,
		DataDir:  dir,
		AppName:  "webviewgo-features",
	}
}

func TestCallAndEvents(t *testing.T) {
	wv, err := New(testOpts(t.TempDir()))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer wv.Destroy()

	if err := wv.Bind("add", func(a, b int) (int, error) { return a + b, nil }); err != nil {
		t.Fatalf("Bind: %v", err)
	}
	raw, err := wv.Call("add", 2, 3)
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if string(raw) != "5" {
		t.Fatalf("Call = %s", raw)
	}

	var got json.RawMessage
	wv.Events().On("tick", func(p json.RawMessage) { got = append(json.RawMessage{}, p...) })
	wv.Events().Dispatch("tick", json.RawMessage(`{"n":1}`))
	if string(got) != `{"n":1}` {
		t.Fatalf("dispatch = %s", got)
	}

	if err := wv.Events().Publish("tick", 7); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	evals := wv.(*webview).platform.(interface{ DebugEvals() []string }).DebugEvals()
	joined := strings.Join(evals, "\n")
	if !strings.Contains(joined, `dispatch("tick",7)`) {
		t.Fatalf("publish script missing: %s", joined)
	}
}

func TestEventUnsubscribeSameLiteral(t *testing.T) {
	wv, err := New(testOpts(t.TempDir()))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer wv.Destroy()

	var hits []int
	var offs []func()
	for i := 0; i < 2; i++ {
		id := i
		offs = append(offs, wv.Events().On("tick", func(json.RawMessage) {
			hits = append(hits, id)
		}))
	}
	offs[0]()
	wv.Events().Dispatch("tick", nil)
	if len(hits) != 1 || hits[0] != 1 {
		t.Fatalf("hits = %v", hits)
	}
}

func TestPolicyDenyAndDownload(t *testing.T) {
	dir := t.TempDir()
	var downloaded string
	wv, err := New(Options{
		Headless: true,
		DataDir:  dir,
		AppName:  "webviewgo-policy",
		Width:    100,
		Height:   100,
		Policy: func(r *http.Request) Decision {
			switch r.URL.Host {
			case "deny.test":
				return DecisionDeny
			case "file.test":
				return DecisionDownload
			case "ext.test":
				return DecisionOpenExternal
			default:
				return DecisionAllow
			}
		},
		OnDownload: func(d Download) error {
			downloaded = d.URL
			return nil
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer wv.Destroy()

	if err := wv.Navigate("https://ok.test/"); err != nil {
		t.Fatalf("allow: %v", err)
	}
	if err := wv.Navigate("https://deny.test/"); err != ErrNavigationDenied {
		t.Fatalf("deny = %v", err)
	}
	if err := wv.Navigate("https://file.test/a.bin"); err != nil {
		t.Fatalf("download: %v", err)
	}
	if downloaded != "https://file.test/a.bin" {
		t.Fatalf("download url = %s", downloaded)
	}

	opened := ""
	prev := openExternalFn
	openExternalFn = func(raw string) error {
		opened = raw
		return nil
	}
	t.Cleanup(func() { openExternalFn = prev })
	if err := wv.Navigate("https://ext.test/x"); err != nil {
		t.Fatalf("external: %v", err)
	}
	if opened != "https://ext.test/x" {
		t.Fatalf("opened = %s", opened)
	}
}

func TestVirtualHost(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("hello-vhost"), 0o644); err != nil {
		t.Fatal(err)
	}
	wv, err := New(Options{
		Headless:    true,
		DataDir:     t.TempDir(),
		AppName:     "webviewgo-vhost",
		Width:       100,
		Height:      100,
		VirtualHost: "app.localhost",
		Root:        os.DirFS(dir),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer wv.Destroy()

	if !strings.HasPrefix(wv.VirtualURL(), "http://app.localhost:") {
		t.Fatalf("url = %s", wv.VirtualURL())
	}
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(wv.VirtualURL())
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer resp.Body.Close()
	buf := make([]byte, 32)
	n, _ := resp.Body.Read(buf)
	if !strings.Contains(string(buf[:n]), "hello-vhost") {
		t.Fatalf("body = %q", buf[:n])
	}
	for _, host := range []string{"127.0.0.1#.localhost", "user@app.localhost", "app.localhost/x", "evil.com"} {
		if _, ok := canonicalVirtualHost(host); ok {
			t.Fatalf("accepted %q", host)
		}
	}
}

func TestSingleInstance(t *testing.T) {
	dir := t.TempDir()
	got := make(chan string, 1)
	primary, err := AcquireInstance(dir, "app://first", func(raw string) {
		got <- raw
	})
	if err != nil {
		t.Fatalf("primary: %v", err)
	}
	defer primary.Close()

	select {
	case raw := <-got:
		if raw != "app://first" {
			t.Fatalf("launch = %s", raw)
		}
	case <-time.After(time.Second):
		t.Fatal("primary did not receive its launch url")
	}

	_, err = AcquireInstance(dir, "app://second", nil)
	if err != ErrAlreadyRunning {
		t.Fatalf("secondary = %v", err)
	}
	select {
	case raw := <-got:
		if raw != "app://second" {
			t.Fatalf("forwarded = %s", raw)
		}
	case <-time.After(time.Second):
		t.Fatal("primary did not receive forwarded url")
	}
}

func TestInstanceRejectsUntokenedDial(t *testing.T) {
	dir := t.TempDir()
	got := make(chan string, 1)
	primary, err := AcquireInstance(dir, "", func(raw string) { got <- raw })
	if err != nil {
		t.Fatal(err)
	}
	defer primary.Close()

	data, err := os.ReadFile(filepath.Join(dir, "instance.lock"))
	if err != nil {
		t.Fatal(err)
	}
	port, _, ok := parseLock(data)
	if !ok {
		t.Fatalf("lock = %q", data)
	}
	conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := io.WriteString(conn, "not-the-token\nhttp://evil.example/\n"); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 3)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatal(err)
	}
	if string(buf) != "no\n" {
		t.Fatalf("ack = %q", buf)
	}
	select {
	case raw := <-got:
		t.Fatalf("delivered %s", raw)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestRestoreWindow(t *testing.T) {
	dir := t.TempDir()
	wv, err := New(Options{
		Headless:      true,
		DataDir:       dir,
		AppName:       "webviewgo-state",
		Width:         640,
		Height:        480,
		RestoreWindow: true,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	wv.SetSize(800, 600, HintNone)
	wv.SetZoom(1.5)
	if err := wv.Destroy(); err != nil {
		t.Fatalf("destroy: %v", err)
	}

	wv2, err := New(Options{
		Headless:      true,
		DataDir:       dir,
		AppName:       "webviewgo-state",
		Width:         100,
		Height:        100,
		RestoreWindow: true,
	})
	if err != nil {
		t.Fatalf("New2: %v", err)
	}
	defer wv2.Destroy()
	st := wv2.(*webview).snapshotState()
	if st.Width != 800 || st.Height != 600 {
		t.Fatalf("size = %d x %d", st.Width, st.Height)
	}
	if st.Zoom != 1.5 {
		t.Fatalf("zoom = %v", st.Zoom)
	}
}

func TestRestoreSurvivesTerminate(t *testing.T) {
	dir := t.TempDir()
	wv, err := New(Options{
		Headless:      true,
		DataDir:       dir,
		AppName:       "webviewgo-state-term",
		Width:         640,
		Height:        480,
		RestoreWindow: true,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	wv.SetSize(810, 610, HintNone)
	wv.Terminate()
	if err := wv.Destroy(); err != nil {
		t.Fatal(err)
	}
	wv2, err := New(Options{
		Headless:      true,
		DataDir:       dir,
		AppName:       "webviewgo-state-term",
		Width:         100,
		Height:        100,
		RestoreWindow: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer wv2.Destroy()
	st := wv2.(*webview).snapshotState()
	if st.Width != 810 || st.Height != 610 {
		t.Fatalf("size = %d x %d", st.Width, st.Height)
	}
}

func TestSessionLoginHeadless(t *testing.T) {
	sess, err := OpenSession(SessionOptions{AppName: "webviewgo-session", DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	defer sess.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	errCh := make(chan error, 1)
	go func() {
		errCh <- sess.LoginWith(ctx, "https://example.com/login", UntilCookie("sid"), Options{Headless: true})
	}()

	deadline := time.Now().Add(2 * time.Second)
	var setErr error
	for time.Now().Before(deadline) {
		setErr = sess.CookieManager().SetCookie(Cookie{
			Name:   "sid",
			Value:  "token",
			Domain: "example.com",
			Path:   "/",
		})
		if setErr == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if setErr != nil {
		t.Fatalf("set cookie: %v", setErr)
	}

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("login: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("login did not finish")
	}

	req, _ := http.NewRequest(http.MethodGet, "https://example.com/login", nil)
	cookies := sess.Jar().Cookies(req.URL)
	if len(cookies) != 1 || cookies[0].Name != "sid" {
		t.Fatalf("jar = %#v", cookies)
	}
}

func TestAppSharesCookies(t *testing.T) {
	app, err := NewApp(Options{
		Headless: true,
		DataDir:  t.TempDir(),
		AppName:  "webviewgo-app",
		Width:    200,
		Height:   200,
	})
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}
	defer app.Close()

	w1, err := app.NewWindow(context.Background(), Options{Title: "one"})
	if err != nil {
		t.Fatalf("window 1: %v", err)
	}
	w2, err := app.NewWindow(context.Background(), Options{Title: "two"})
	if err != nil {
		t.Fatalf("window 2: %v", err)
	}
	if w1.CookieManager() != w2.CookieManager() {
		t.Fatal("windows do not share a cookie manager")
	}
	if err := w1.Destroy(); err != nil {
		t.Fatal(err)
	}
	if err := w2.CookieManager().SetCookie(Cookie{Name: "a", Value: "b", Domain: "example.com", Path: "/"}); err != nil {
		t.Fatalf("cookie after window close: %v", err)
	}
	_ = w2.Destroy()

	if err := app.Session().Close(); err != nil {
		t.Fatal(err)
	}
	w3, err := app.NewWindow(context.Background(), Options{Title: "three"})
	if err != nil {
		t.Fatalf("window after borrowed close: %v", err)
	}
	_ = w3.Destroy()
}

func TestHeadlessDialogsAndCapture(t *testing.T) {
	wv, err := New(Options{
		Headless: true,
		DataDir:  t.TempDir(),
		AppName:  "webviewgo-dialogs",
		Width:    100,
		Height:   100,
		Dialogs:  scriptedDialogs{},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer wv.Destroy()

	files, err := wv.OpenDialog(OpenDialogOptions{})
	if err != nil || len(files) != 1 || files[0] != "notes.txt" {
		t.Fatalf("open = %v %v", files, err)
	}
	if _, err := wv.CapturePNG(context.Background()); err != ErrCaptureUnavailable {
		t.Fatalf("capture = %v", err)
	}
	if _, err := wv.Call("missing"); err == nil {
		t.Fatal("expected unknown binding error")
	}
}

func TestRefreshThemeReplacesDocumentScript(t *testing.T) {
	wv, err := New(Options{
		Headless:    true,
		DataDir:     t.TempDir(),
		AppName:     "webviewgo-theme",
		Width:       100,
		Height:      100,
		InjectTheme: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer wv.Destroy()
	if err := wv.RefreshTheme(); err != nil {
		t.Fatal(err)
	}
	docs := wv.(*webview).platform.(interface{ DocumentScripts() []string }).DocumentScripts()
	prev := ""
	for _, script := range docs {
		if strings.Contains(script, "__wv_theme") {
			prev = script
		}
	}
	if prev == "" {
		t.Fatal("theme script was not installed")
	}
	next := themeScript(Theme{Appearance: AppearanceDark, Accent: "#112233"})
	if err := wv.(*webview).platform.(interface {
		ReplaceDocumentScript(prev, next string) error
	}).ReplaceDocumentScript(prev, next); err != nil {
		t.Fatal(err)
	}
	docs = wv.(*webview).platform.(interface{ DocumentScripts() []string }).DocumentScripts()
	foundPrev, foundNext := false, false
	for _, script := range docs {
		if script == prev {
			foundPrev = true
		}
		if script == next {
			foundNext = true
		}
	}
	if foundPrev || !foundNext {
		t.Fatalf("scripts = %v", docs)
	}
}

func TestNativeWindowSlot(t *testing.T) {
	prev := singleNativeWindow
	singleNativeWindow = true
	nativeWindows.Store(0)
	t.Cleanup(func() {
		singleNativeWindow = prev
		nativeWindows.Store(0)
	})
	release, err := acquireNativeWindow(false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := acquireNativeWindow(false); err == nil {
		t.Fatal("second native window was accepted")
	}
	if _, err := acquireNativeWindow(true); err != nil {
		t.Fatalf("headless: %v", err)
	}
	release()
	if _, err := acquireNativeWindow(false); err != nil {
		t.Fatal(err)
	}
	nativeWindows.Store(0)
}

func TestThemeScript(t *testing.T) {
	script := themeScript(Theme{
		Appearance:    AppearanceDark,
		Accent:        "#336699",
		ReducedMotion: true,
		Locale:        "en-US",
	})
	if !strings.Contains(script, `"appearance":"dark"`) || !strings.Contains(script, `"accent":"#336699"`) {
		t.Fatalf("script = %s", script)
	}
}

type scriptedDialogs struct{}

func (scriptedDialogs) OpenDialog(OpenDialogOptions) ([]string, error) {
	return []string{"notes.txt"}, nil
}
func (scriptedDialogs) SaveDialog(SaveDialogOptions) (string, error) { return "out.txt", nil }
func (scriptedDialogs) MessageDialog(MessageDialogOptions) (DialogResult, error) {
	return DialogOK, nil
}
