//go:build linux

package core

/*
#cgo pkg-config: gtk+-3.0 webkit2gtk-4.0
#include <gtk/gtk.h>
#include <webkit2/webkit2.h>
#include <stdlib.h>

// Go callbacks
extern void goWebViewMessageReceived(uintptr_t handle, char *name, char *body);
extern void goWebViewWindowWillClose(uintptr_t handle);
extern void goRunOnMainCallback(uintptr_t token);

static void onScriptMessage(WebKitUserContentManager *manager,
                            WebKitJavascriptResult *result,
                            gpointer user_data) {
    JSCValue *value = webkit_javascript_result_get_js_value(result);
    char *json = jsc_value_to_json(value, 0);
    goWebViewMessageReceived((uintptr_t)user_data, "goBridge", json ? json : "");
    g_free(json);
}

static void onDestroy(GtkWidget *widget, gpointer user_data) {
    goWebViewWindowWillClose((uintptr_t)user_data);
}

static WebKitWebView *createWebView(uintptr_t handle, int enableDevTools, const char *userAgent) {
    WebKitUserContentManager *cm = webkit_user_content_manager_new();
    g_signal_connect(cm, "script-message-received::goBridge", G_CALLBACK(onScriptMessage), (gpointer)handle);
    webkit_user_content_manager_register_script_message_handler(cm, "goBridge");

    WebKitSettings *settings = webkit_settings_new();
    if (enableDevTools) {
        webkit_settings_set_enable_developer_extras(settings, TRUE);
    }
    webkit_settings_set_javascript_can_access_clipboard(settings, TRUE);
    if (userAgent && userAgent[0]) {
        webkit_settings_set_user_agent(settings, userAgent);
    }

    WebKitWebView *webView = WEBKIT_WEB_VIEW(g_object_new(WEBKIT_TYPE_WEB_VIEW,
        "settings", settings,
        "user-content-manager", cm,
        NULL));
    g_object_unref(settings);
    return webView;
}

static GtkWindow *createWindow(int width, int height, const char *title) {
    gtk_init(NULL, NULL);
    GtkWindow *window = GTK_WINDOW(gtk_window_new(GTK_WINDOW_TOPLEVEL));
    gtk_window_set_default_size(window, width, height);
    gtk_window_set_title(window, title);
    return window;
}

static void webViewNavigate(WebKitWebView *webView, const char *url) {
    webkit_web_view_load_uri(webView, url);
}

static void webViewLoadHTML(WebKitWebView *webView, const char *html, const char *baseURL) {
    webkit_web_view_load_html(webView, html, baseURL);
}

static void webViewEval(WebKitWebView *webView, const char *script) {
    webkit_web_view_run_javascript(webView, script, NULL, NULL, NULL);
}

static void webViewReload(WebKitWebView *webView) {
    webkit_web_view_reload(webView);
}

static void webViewGoBack(WebKitWebView *webView) {
    webkit_web_view_go_back(webView);
}

static void webViewGoForward(WebKitWebView *webView) {
    webkit_web_view_go_forward(webView);
}

static void windowSetTitle(GtkWindow *window, const char *title) {
    gtk_window_set_title(window, title);
}

static void windowSetSize(GtkWindow *window, int width, int height) {
    gtk_window_resize(window, width, height);
}

static void windowShow(GtkWindow *window) {
    gtk_widget_show_all(GTK_WIDGET(window));
}

static void windowHide(GtkWindow *window) {
    gtk_widget_hide(GTK_WIDGET(window));
}

static void windowSetMinMaxSize(GtkWindow *window, int minW, int minH, int maxW, int maxH) {
    GdkGeometry geometry = {0};
    GdkWindowHints hints = 0;
    if (minW > 0 && minH > 0) {
        geometry.min_width = minW;
        geometry.min_height = minH;
        hints |= GDK_HINT_MIN_SIZE;
    }
    if (maxW > 0 && maxH > 0) {
        geometry.max_width = maxW;
        geometry.max_height = maxH;
        hints |= GDK_HINT_MAX_SIZE;
    }
    if (hints) {
        gtk_window_set_geometry_hints(window, NULL, &geometry, hints);
    }
}

static void windowSetFullscreen(GtkWindow *window, int on) {
    if (on) {
        gtk_window_fullscreen(window);
    } else {
        gtk_window_unfullscreen(window);
    }
}

static void windowSetAlwaysOnTop(GtkWindow *window, int on) {
    gtk_window_set_keep_above(window, on ? TRUE : FALSE);
}

static void runGtk() {
    gtk_main();
}

static void stopGtk() {
    gtk_main_quit();
}

static char *clipboardReadText() {
    GtkClipboard *cb = gtk_clipboard_get(GDK_SELECTION_CLIPBOARD);
    return gtk_clipboard_wait_for_text(cb);
}

static void clipboardWriteText(const char *text) {
    GtkClipboard *cb = gtk_clipboard_get(GDK_SELECTION_CLIPBOARD);
    gtk_clipboard_set_text(cb, text, -1);
}

// evalOnMainThread queues a JavaScript evaluation on the GTK main thread.
// WebKitGTK functions must be called from the thread running gtk_main().
typedef struct {
    WebKitWebView *webView;
    char *script;
} JsEvalData;

static gboolean runJsIdle(gpointer user_data) {
    JsEvalData *data = (JsEvalData*)user_data;
    webkit_web_view_run_javascript(data->webView, data->script, NULL, NULL, NULL);
    g_free(data->script);
    g_free(data);
    return G_SOURCE_REMOVE;
}

static void evalOnMainThread(WebKitWebView *webView, const char *script) {
    JsEvalData *data = g_new(JsEvalData, 1);
    data->webView = webView;
    data->script = g_strdup(script);
    g_idle_add(runJsIdle, data);
}

// addUserScript installs a script that runs at document start on every page
// load (current and future navigations), so JS-to-Go bindings survive
// navigation instead of being defined once via a transient eval.
static void addUserScript(WebKitWebView *webView, const char *source) {
    WebKitUserContentManager *cm = webkit_web_view_get_user_content_manager(webView);
    WebKitUserScript *script = webkit_user_script_new(source,
        WEBKIT_USER_CONTENT_INJECT_ALL_FRAMES,
        WEBKIT_USER_SCRIPT_INJECT_AT_DOCUMENT_START, NULL, NULL);
    webkit_user_content_manager_add_script(cm, script);
    webkit_user_script_unref(script);
}

static void clearUserScripts(WebKitWebView *webView) {
    WebKitUserContentManager *cm = webkit_web_view_get_user_content_manager(webView);
    webkit_user_content_manager_remove_all_scripts(cm);
}

static gboolean wvMainIdle(gpointer data) {
    goRunOnMainCallback((uintptr_t)data);
    return G_SOURCE_REMOVE;
}

static void wvAsyncMain(uintptr_t token) {
    g_idle_add(wvMainIdle, (gpointer)token);
}
*/
import "C"
import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os/exec"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/tituscheng/webviewgo/internal/types"
)

// linuxWebView is the Linux WebKitGTK backend.
type linuxWebView struct {
	handle       uintptr
	window       unsafe.Pointer
	webView      unsafe.Pointer
	logger       *slog.Logger
	bindings     map[string]func([]any) (any, error)
	rawBindings  map[string]func(json.RawMessage) (json.RawMessage, error)
	schemes      map[string]types.SchemeHandler
	mu           sync.RWMutex
	done         chan struct{}
	ctx          context.Context
	cancel       context.CancelFunc
	terminated   bool
	pending      sync.WaitGroup
	pump         *responsePump // batches Bind/BindRaw responses onto the GTK main thread
	minW, minH   int
	maxW, maxH   int
	bootstrapped bool
	onEvent      func(string, json.RawMessage)
	userScripts  []string
	scriptMu     sync.Mutex
}

// init pins the main goroutine to the main OS thread. WebKitGTK/GTK requires
// that its main loop and widget calls happen on the thread that initialized
// GTK. Package init functions run on the main goroutine before main(), while
// it is still on the main thread, so this is the only reliable place to lock
// it. Callers must invoke New and Run from the main goroutine.
func init() {
	runtime.LockOSThread()
}

func cBool(b bool) C.int { return C.int(boolInt(b)) }

func newNative(opts types.Options) (Platform, error) {
	title := C.CString(opts.Title)
	defer C.free(unsafe.Pointer(title))

	window := C.createWindow(C.int(opts.Width), C.int(opts.Height), title)
	if window == nil {
		return nil, fmt.Errorf("core: failed to create window")
	}

	wv := &linuxWebView{
		logger:      logOpts(opts),
		bindings:    make(map[string]func([]any) (any, error)),
		rawBindings: make(map[string]func(json.RawMessage) (json.RawMessage, error)),
		schemes:     make(map[string]types.SchemeHandler),
		done:        make(chan struct{}),
	}
	for scheme, handler := range opts.Schemes {
		wv.schemes[scheme] = handler
	}
	wv.ctx, wv.cancel = context.WithCancel(context.Background())
	wv.handle = nextHandle(wv)
	wv.window = unsafe.Pointer(window)
	wv.pump = newResponsePump(wv.evalAsync)

	ua := C.CString(opts.UserAgent)
	defer C.free(unsafe.Pointer(ua))
	webView := C.createWebView(C.uintptr_t(wv.handle), cBool(opts.Devtools), ua)
	if webView == nil {
		return nil, fmt.Errorf("core: failed to create webview")
	}
	wv.webView = unsafe.Pointer(webView)
	linuxRegisterSchemes(wv)

	gtkWindow := (*C.GtkWindow)(window)
	C.gtk_container_add((*C.GtkContainer)(unsafe.Pointer(gtkWindow)), (*C.GtkWidget)(webView))
	C.windowShow(gtkWindow)

	destroySignal := C.CString("destroy")
	C.g_signal_connect((*C.GObject)(unsafe.Pointer(gtkWindow)), destroySignal,
		C.GCallback(C.onDestroy), C.gpointer(wv.handle))
	C.free(unsafe.Pointer(destroySignal))

	return wv, nil
}

func (w *linuxWebView) Run() error {
	noteMainLoop(true)
	defer noteMainLoop(false)
	defer close(w.done)
	C.runGtk()
	return nil
}

// RunOnMain queues fn onto the GTK main loop while it is running.
func RunOnMain(fn func()) {
	if fn == nil {
		return
	}
	if !mainLoopRunning.Load() {
		fn()
		return
	}
	C.wvAsyncMain(C.uintptr_t(parkMain(fn)))
}

//export goRunOnMainCallback
func goRunOnMainCallback(token C.uintptr_t) {
	callMainToken(uintptr(token))
}

func (w *linuxWebView) Terminate() {
	w.mu.Lock()
	if w.terminated {
		w.mu.Unlock()
		return
	}
	w.terminated = true
	w.mu.Unlock()
	w.cancel()
	if w.pump != nil {
		w.pump.shutdown()
	}
	C.stopGtk()
}

// isTerminated reports whether the webview has been terminated.
func (w *linuxWebView) isTerminated() bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.terminated
}

// evalAsync runs script on the GTK main thread; safe to call from a goroutine.
func (w *linuxWebView) evalAsync(script string) {
	if w.isTerminated() || w.webView == nil {
		return
	}
	cs := C.CString(script)
	defer C.free(unsafe.Pointer(cs))
	C.evalOnMainThread((*C.WebKitWebView)(w.webView), cs)
}

func (w *linuxWebView) Destroy() error {
	w.Terminate()
	select {
	case <-w.done:
	case <-w.ctx.Done():
	}
	done := make(chan struct{})
	go func() {
		w.pending.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		w.logger.Warn("destroy timed out waiting for pending scheme tasks")
	}
	releaseHandle(w.handle)
	return nil
}

func (w *linuxWebView) SetUserAgent(ua string) {
	settings := C.webkit_web_view_get_settings((*C.WebKitWebView)(w.webView))
	if settings != nil {
		cs := C.CString(ua)
		defer C.free(unsafe.Pointer(cs))
		C.webkit_settings_set_user_agent(settings, cs)
	}
}

func (w *linuxWebView) SetTitle(title string) {
	cs := C.CString(title)
	defer C.free(unsafe.Pointer(cs))
	C.windowSetTitle((*C.GtkWindow)(w.window), cs)
}

func (w *linuxWebView) SetSize(width, height int, hint types.Hint) {
	C.windowSetSize((*C.GtkWindow)(w.window), C.int(width), C.int(height))
}

func (w *linuxWebView) applyGeometry() {
	C.windowSetMinMaxSize((*C.GtkWindow)(w.window),
		C.int(w.minW), C.int(w.minH), C.int(w.maxW), C.int(w.maxH))
}

func (w *linuxWebView) SetMinSize(width, height int) {
	w.minW, w.minH = width, height
	w.applyGeometry()
}

func (w *linuxWebView) SetMaxSize(width, height int) {
	w.maxW, w.maxH = width, height
	w.applyGeometry()
}
func (w *linuxWebView) SetFullscreen(fullscreen bool) {
	C.windowSetFullscreen((*C.GtkWindow)(w.window), cBool(fullscreen))
}
func (w *linuxWebView) SetAlwaysOnTop(alwaysOnTop bool) {
	C.windowSetAlwaysOnTop((*C.GtkWindow)(w.window), cBool(alwaysOnTop))
}
func (w *linuxWebView) Show() { C.windowShow((*C.GtkWindow)(w.window)) }
func (w *linuxWebView) Hide() { C.windowHide((*C.GtkWindow)(w.window)) }

func (w *linuxWebView) Navigate(url string) error {
	cs := C.CString(url)
	defer C.free(unsafe.Pointer(cs))
	C.webViewNavigate((*C.WebKitWebView)(w.webView), cs)
	return nil
}

func (w *linuxWebView) LoadHTML(html, baseURL string) error {
	chs := C.CString(html)
	defer C.free(unsafe.Pointer(chs))
	cbase := C.CString(baseURL)
	defer C.free(unsafe.Pointer(cbase))
	C.webViewLoadHTML((*C.WebKitWebView)(w.webView), chs, cbase)
	return nil
}

func (w *linuxWebView) Reload()  { C.webViewReload((*C.WebKitWebView)(w.webView)) }
func (w *linuxWebView) Back()    { C.webViewGoBack((*C.WebKitWebView)(w.webView)) }
func (w *linuxWebView) Forward() { C.webViewGoForward((*C.WebKitWebView)(w.webView)) }

func (w *linuxWebView) Eval(script string) error {
	cs := C.CString(script)
	defer C.free(unsafe.Pointer(cs))
	C.webViewEval((*C.WebKitWebView)(w.webView), cs)
	return nil
}

func (w *linuxWebView) Init(script string) error {
	w.mu.Lock()
	w.userScripts = append(w.userScripts, script)
	w.mu.Unlock()
	w.addUserScript(script)
	return w.Eval(script)
}

// ReplaceDocumentScript swaps one document-start script and reinstalls the
// full set so the next navigation does not replay a stale theme.
func (w *linuxWebView) ReplaceDocumentScript(prev, next string) error {
	if prev == next {
		return nil
	}
	w.mu.Lock()
	replaced := false
	for i, s := range w.userScripts {
		if s == prev {
			w.userScripts[i] = next
			replaced = true
			break
		}
	}
	if !replaced {
		w.userScripts = append(w.userScripts, next)
	}
	scripts := append([]string(nil), w.userScripts...)
	w.mu.Unlock()
	w.scriptMu.Lock()
	defer w.scriptMu.Unlock()
	C.clearUserScripts((*C.WebKitWebView)(w.webView))
	for _, script := range scripts {
		cs := C.CString(script)
		C.addUserScript((*C.WebKitWebView)(w.webView), cs)
		C.free(unsafe.Pointer(cs))
	}
	return nil
}

func (w *linuxWebView) addUserScript(script string) {
	w.scriptMu.Lock()
	defer w.scriptMu.Unlock()
	cs := C.CString(script)
	C.addUserScript((*C.WebKitWebView)(w.webView), cs)
	C.free(unsafe.Pointer(cs))
}

func (w *linuxWebView) Bind(name string, fn func(args []any) (any, error)) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.rawBindings[name]; ok {
		return fmt.Errorf("webview: Bind %q: already bound as raw binding", name)
	}
	w.bindings[name] = fn
	w.installBindingLocked(name)
	return nil
}

func (w *linuxWebView) BindRaw(name string, fn func(json.RawMessage) (json.RawMessage, error)) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.bindings[name]; ok {
		return fmt.Errorf("webview: BindRaw %q: already bound as normal binding", name)
	}
	if _, ok := w.rawBindings[name]; ok {
		return fmt.Errorf("webview: BindRaw %q: already bound", name)
	}
	w.rawBindings[name] = fn
	w.installBindingLocked(name)
	return nil
}

// installBindingLocked injects the JS shim for a binding as a document-start
// user script (so it survives navigation) and evaluates it once for the current
// document. The caller must hold w.mu.
func (w *linuxWebView) installBindingLocked(name string) {
	bootstrap, binding := prepareBindingScripts(&w.bootstrapped, name, WebKitBridgePost)
	if bootstrap != "" {
		w.addAndEvalLocked(bootstrap)
	}
	w.addAndEvalLocked(binding)
}

func (w *linuxWebView) addAndEvalLocked(script string) {
	w.userScripts = append(w.userScripts, script)
	w.addUserScript(script)
	_ = w.Eval(script)
}

// SetEventHandler receives events posted by page script.
func (w *linuxWebView) SetEventHandler(fn func(string, json.RawMessage)) {
	w.mu.Lock()
	w.onEvent = fn
	w.mu.Unlock()
}

func (w *linuxWebView) ClipboardReadText() (string, error) {
	cs := C.clipboardReadText()
	if cs == nil {
		return "", nil
	}
	defer C.g_free(C.gpointer(cs))
	return C.GoString(cs), nil
}

func (w *linuxWebView) ClipboardWriteText(text string) error {
	cs := C.CString(text)
	defer C.free(unsafe.Pointer(cs))
	C.clipboardWriteText(cs)
	return nil
}

// Notify sends a desktop notification via notify-send (libnotify).
// Returns an error if notify-send is not available or fails.
func (w *linuxWebView) Notify(title, body string) error {
	cmd := exec.Command("notify-send", title, body)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("notify-send failed (is libnotify installed?): %w", err)
	}
	return nil
}

//export goWebViewMessageReceived
func goWebViewMessageReceived(handle C.uintptr_t, name *C.char, body *C.char) {
	wv, ok := getPlatform(uintptr(handle))
	if !ok {
		return
	}
	lw := wv.(*linuxWebView)
	n := C.GoString(name)
	b := C.GoString(body)

	if n == "goBridge" {
		lw.mu.RLock()
		ev := lw.onEvent
		lw.mu.RUnlock()
		host := newPlatformBridgeHost(
			lw.lookupBinding,
			lw.isTerminated,
			lw.pump.enqueue,
			lw.logger,
		)
		host.event = ev
		parseBridgeMessage(host, b)
	}
}

func (w *linuxWebView) lookupBinding(name string) bridgeBindings {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return bridgeBindings{w.rawBindings[name], w.bindings[name]}
}

//export goWebViewWindowWillClose
func goWebViewWindowWillClose(handle C.uintptr_t) {
	wv, ok := getPlatform(uintptr(handle))
	if !ok {
		return
	}
	wv.Terminate()
}
