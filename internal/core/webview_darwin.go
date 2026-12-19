//go:build darwin

package core

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework WebKit

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <ApplicationServices/ApplicationServices.h>
#import <stdlib.h>
#import <string.h>
#import "webview_darwin_delegate.h"
#import "darwin_compat.h"

static NSApplication *sharedApp(void) {
    return [NSApplication sharedApplication];
}

static void setActivationPolicyAccessory(void) {
    NSApplication *app = [NSApplication sharedApplication];
    [app setActivationPolicy:NSApplicationActivationPolicyAccessory];
    // A binary inside a regular app bundle ignores the policy until the
    // process type changes. Launch Services otherwise keeps the parent icon.
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
    ProcessSerialNumber psn = {0, kCurrentProcess};
    TransformProcessType(&psn, kProcessTransformToUIElementApplication);
#pragma clang diagnostic pop
    [app setActivationPolicy:NSApplicationActivationPolicyAccessory];
}

static void setActivationPolicyRegular(void) {
    [[NSApplication sharedApplication] setActivationPolicy:NSApplicationActivationPolicyRegular];
}

static void activateApp(void) {
    [[NSApplication sharedApplication] activateIgnoringOtherApps:YES];
}

// installEditMenu builds a standard Edit menu (Cut/Copy/Paste/Select All) wired
// to the default responder-chain selectors and assigns it as the application's
// main menu. Without a main menu the usual Cmd-X/C/V/A key equivalents never
// reach the focused WKWebView, so clipboard and Select All appear broken. The
// selectors resolve through the responder chain to the first responder (the web
// view). Idempotent: only the first call installs the menu.
static void installEditMenu(void) {
    static BOOL installed = NO;
    if (installed) {
        return;
    }
    installed = YES;

    NSApplication *app = [NSApplication sharedApplication];

    NSMenu *mainMenu = [[[NSMenu alloc] initWithTitle:@""] autorelease];

    NSMenuItem *editItem = [[[NSMenuItem alloc] initWithTitle:@"Edit"
                                                       action:NULL
                                                keyEquivalent:@""] autorelease];
    NSMenu *editMenu = [[[NSMenu alloc] initWithTitle:@"Edit"] autorelease];

    // Key equivalents default to the Command modifier.
    [editMenu addItemWithTitle:@"Cut" action:@selector(cut:) keyEquivalent:@"x"];
    [editMenu addItemWithTitle:@"Copy" action:@selector(copy:) keyEquivalent:@"c"];
    [editMenu addItemWithTitle:@"Paste" action:@selector(paste:) keyEquivalent:@"v"];
    [editMenu addItem:[NSMenuItem separatorItem]];
    [editMenu addItemWithTitle:@"Select All" action:@selector(selectAll:) keyEquivalent:@"a"];

    [editItem setSubmenu:editMenu];
    [mainMenu addItem:editItem];
    [app setMainMenu:mainMenu];
}

static void deactivateApp(void) {
    [[NSApplication sharedApplication] deactivate];
}

static void runApp(void) {
    [NSApp run];
}

static void stopApp(void) {
    [NSApp stop:nil];
    NSEvent *event = [NSEvent otherEventWithType:NSEventTypeApplicationDefined
                                        location:NSMakePoint(0, 0)
                                   modifierFlags:0
                                       timestamp:0
                                    windowNumber:0
                                         context:nil
                                         subtype:0
                                           data1:0
                                           data2:0];
    [NSApp postEvent:event atStart:YES];
}

// Window / WebView helpers use void* to avoid cgo struct/objc class mismatch.
static void *createWindow(int width, int height, int styleMask, const char *title, int center) {
    NSRect frame = NSMakeRect(0, 0, width, height);
    NSWindow *window = [[NSWindow alloc] initWithContentRect:frame
                                                   styleMask:styleMask
                                                     backing:NSBackingStoreBuffered
                                                       defer:NO];
    [window setReleasedWhenClosed:NO];
    [window setTitle:[NSString stringWithUTF8String:title]];
    if (center) {
        [window center];
    }
    return window;
}

#include "protocol_darwin_delegate.h"

// Defined in webview_quiet_darwin.m. Kept out of this preamble so cgo does not
// emit the class twice.
@interface WebViewGoWKWebView : WKWebView
@end

static void registerURLScheme(WKWebViewConfiguration *config, const char *scheme, uintptr_t handle) {
    SchemeHandlerDelegate *delegate = [[SchemeHandlerDelegate alloc] init];
    delegate.handle = handle;
    delegate.scheme = [NSString stringWithUTF8String:scheme];
    [config setURLSchemeHandler:delegate forURLScheme:[NSString stringWithUTF8String:scheme]];
}

static void *createWebView(void *windowPtr, uintptr_t handle, int enableDevTools,
                           const char **schemes, int schemeCount) {
    NSWindow *window = (NSWindow *)windowPtr;
    WKWebViewConfiguration *config = [[WKWebViewConfiguration alloc] init];
    if (enableDevTools) {
        [config.preferences setValue:@YES forKey:@"developerExtrasEnabled"];
    }
    [config.preferences setValue:@YES forKey:@"javaScriptCanAccessClipboard"];
    [config.preferences setValue:@YES forKey:@"DOMPasteAllowed"];

    for (int i = 0; i < schemeCount; i++) {
        if (schemes[i] && schemes[i][0]) {
            registerURLScheme(config, schemes[i], handle);
        }
    }

    WKUserContentController *controller = config.userContentController;
    WebViewDelegate *delegate = [[WebViewDelegate alloc] init];
    delegate.handle = handle;
    [controller addScriptMessageHandler:delegate name:@"goBridge"];

    NSRect bounds = [[window contentView] bounds];
    WKWebView *webView = [[WebViewGoWKWebView alloc] initWithFrame:bounds configuration:config];
    webView.navigationDelegate = delegate;
    webView.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    [[window contentView] addSubview:webView];

    [window setDelegate:delegate];
    return webView;
}

// onMain runs block on the AppKit thread. Bind callbacks arrive on a Go
// goroutine, and WKWebView throws if loadRequest runs there.
static void onMain(void (^block)(void)) {
    if ([NSThread isMainThread]) {
        block();
        return;
    }
    dispatch_async(dispatch_get_main_queue(), block);
}

static void webViewNavigate(void *webViewPtr, const char *url) {
    WKWebView *webView = (WKWebView *)webViewPtr;
    NSString *raw = [NSString stringWithUTF8String:url ? url : ""];
    onMain(^{
        NSURL *nsurl = [NSURL URLWithString:raw];
        if (!nsurl) return;
        [webView loadRequest:[NSURLRequest requestWithURL:nsurl]];
    });
}

static void webViewLoadHTML(void *webViewPtr, const char *html, const char *baseURL) {
    WKWebView *webView = (WKWebView *)webViewPtr;
    NSString *nshtml = [NSString stringWithUTF8String:html];
    NSURL *nsbase = [NSURL URLWithString:[NSString stringWithUTF8String:baseURL]];
    [webView loadHTMLString:nshtml baseURL:nsbase];
}

static void webViewEval(void *webViewPtr, const char *script, uintptr_t handle) {
    WKWebView *webView = (WKWebView *)webViewPtr;
    NSString *nsscript = [NSString stringWithUTF8String:script];
    [webView evaluateJavaScript:nsscript completionHandler:^(id result, NSError *error) {
        // Async; handled via promise wrapper on Go side.
    }];
}

// webViewEvalAsync evaluates JavaScript on the main thread. WKWebView methods
// must be called on the main thread, so callers running on a background
// goroutine (e.g. bind-callback completion) must route through this. The
// NSString is created on the calling thread and retained by the block, so the
// C string may be freed as soon as this function returns.
static void webViewEvalAsync(void *webViewPtr, const char *script) {
    WKWebView *webView = (WKWebView *)webViewPtr;
    NSString *nsscript = [NSString stringWithUTF8String:script];
    dispatch_async(dispatch_get_main_queue(), ^{
        [webView evaluateJavaScript:nsscript completionHandler:nil];
    });
}

// addUserScript installs a script that runs at document start on every page
// load (current and future navigations). Used so JS-to-Go bindings survive
// navigation instead of being defined once via a transient eval.
static void addUserScript(void *webViewPtr, const char *source) {
    WKWebView *webView = (WKWebView *)webViewPtr;
    NSString *src = [NSString stringWithUTF8String:source];
    WKUserScript *script = [[WKUserScript alloc] initWithSource:src
                                                 injectionTime:WKUserScriptInjectionTimeAtDocumentStart
                                              forMainFrameOnly:NO];
    [webView.configuration.userContentController addUserScript:script];
    [script release];
}

static void clearUserScripts(void *webViewPtr) {
    WKWebView *webView = (WKWebView *)webViewPtr;
    if (!webView) return;
    [webView.configuration.userContentController removeAllUserScripts];
}

// finishNavigationDecision invokes a copied WKNavigationActionPolicy block on
// the main queue. The delegate returns before this runs so the policy can
// touch the webview without deadlocking the UI thread.
static void finishNavigationDecision(void *handler, int cancel) {
    if (!handler) return;
    void (^decisionHandler)(WKNavigationActionPolicy) = (void (^)(WKNavigationActionPolicy))handler;
    dispatch_async(dispatch_get_main_queue(), ^{
        if (cancel) {
            decisionHandler(WKNavigationActionPolicyCancel);
        } else {
            decisionHandler(WKNavigationActionPolicyAllow);
        }
        Block_release(decisionHandler);
    });
}

extern void goRunOnMainCallback(uintptr_t token);

static int wvIsMainThread(void) {
    return [NSThread isMainThread] ? 1 : 0;
}

static void wvAsyncMain(uintptr_t token) {
    dispatch_async(dispatch_get_main_queue(), ^{
        goRunOnMainCallback(token);
    });
}

static void windowSetTitle(void *windowPtr, const char *title) {
    NSWindow *window = (NSWindow *)windowPtr;
    // Build the NSString before dispatching, mirroring webViewNavigate:
    // the block retains it, so the caller may free the C string as soon
    // as this function returns. AppKit requires setTitle on the main
    // thread; bind callbacks arrive on Go goroutines.
    NSString *raw = [NSString stringWithUTF8String:title ? title : ""];
    onMain(^{
        [window setTitle:raw];
    });
}

static void windowSetSize(void *windowPtr, int width, int height) {
    NSWindow *window = (NSWindow *)windowPtr;
    NSRect frame = [window frame];
    frame.size.width = width;
    frame.size.height = height;
    [window setFrame:frame display:YES];
}

static void windowShow(void *windowPtr) {
    NSWindow *window = (NSWindow *)windowPtr;
    [window makeKeyAndOrderFront:nil];
}

static void windowHide(void *windowPtr) {
    NSWindow *window = (NSWindow *)windowPtr;
    [window orderOut:nil];
}

static void windowSetFullscreen(void *windowPtr, int fullscreen) {
    NSWindow *window = (NSWindow *)windowPtr;
    if (fullscreen) {
        if (([window styleMask] & NSWindowStyleMaskFullScreen) == 0) {
            [window toggleFullScreen:nil];
        }
    } else {
        if (([window styleMask] & NSWindowStyleMaskFullScreen) != 0) {
            [window toggleFullScreen:nil];
        }
    }
}

static void windowSetAlwaysOnTop(void *windowPtr, int onTop) {
    NSWindow *window = (NSWindow *)windowPtr;
    if (onTop) {
        [window setLevel:NSFloatingWindowLevel];
    } else {
        [window setLevel:NSNormalWindowLevel];
    }
}

static void windowSetMinSize(void *windowPtr, int width, int height) {
    NSWindow *window = (NSWindow *)windowPtr;
    [window setMinSize:NSMakeSize(width, height)];
}

static void windowSetMaxSize(void *windowPtr, int width, int height) {
    NSWindow *window = (NSWindow *)windowPtr;
    [window setMaxSize:NSMakeSize(width, height)];
}

static void webViewReload(void *webViewPtr) {
    WKWebView *webView = (WKWebView *)webViewPtr;
    onMain(^{ [webView reload]; });
}

static void webViewGoBack(void *webViewPtr) {
    WKWebView *webView = (WKWebView *)webViewPtr;
    onMain(^{
        if ([webView canGoBack]) [webView goBack];
    });
}

static void webViewGoForward(void *webViewPtr) {
    WKWebView *webView = (WKWebView *)webViewPtr;
    onMain(^{
        if ([webView canGoForward]) [webView goForward];
    });
}

static void setUserAgent(void *webViewPtr, const char *ua) {
    WKWebView *webView = (WKWebView *)webViewPtr;
    webView.customUserAgent = [NSString stringWithUTF8String:ua];
}

static void makeTransparent(void *windowPtr, void *webViewPtr) {
    (void)webViewPtr;
    NSWindow *window = (NSWindow *)windowPtr;
    [window setOpaque:NO];
    [window setBackgroundColor:[NSColor clearColor]];
}

static char *clipboardReadText(void) {
    NSPasteboard *pb = [NSPasteboard generalPasteboard];
    NSString *text = [pb stringForType:NSPasteboardTypeString];
    if (!text) return NULL;
    return strdup([text UTF8String]);
}

static void clipboardWriteText(const char *text) {
    NSPasteboard *pb = [NSPasteboard generalPasteboard];
    [pb clearContents];
    [pb setString:[NSString stringWithUTF8String:text] forType:NSPasteboardTypeString];
}

static void showNotification(const char *title, const char *body) {
    SUPPRESS_DEPRECATED_DECLARATIONS
    NSUserNotification *note = [[NSUserNotification alloc] init];
    note.title = [NSString stringWithUTF8String:title];
    note.informativeText = [NSString stringWithUTF8String:body];
    [[NSUserNotificationCenter defaultUserNotificationCenter] deliverNotification:note];
    RESTORE_DEPRECATED_DECLARATIONS
}

// Local copies of the cookie-sync run-loop helpers. cgo compiles each file's
// preamble separately, so the static functions in cookie_sync_darwin.go are
// not visible here.
static void waitForUI(dispatch_semaphore_t sem) {
    if ([NSThread isMainThread]) {
        while (dispatch_semaphore_wait(sem, DISPATCH_TIME_NOW) != 0) {
            [[NSRunLoop currentRunLoop] runMode:NSDefaultRunLoopMode
                                     beforeDate:[NSDate dateWithTimeIntervalSinceNow:0.01]];
        }
    } else {
        dispatch_semaphore_wait(sem, DISPATCH_TIME_FOREVER);
    }
}

static void runOnMain(void (^block)(void)) {
    if ([NSThread isMainThread]) {
        block();
    } else {
        dispatch_sync(dispatch_get_main_queue(), block);
    }
}

static void windowSetFrame(void *windowPtr, int x, int y, int width, int height) {
    runOnMain(^{
        if (!windowPtr) return;
        [(NSWindow *)windowPtr setFrame:NSMakeRect(x, y, width, height) display:YES];
    });
}

static void windowGetFrame(void *windowPtr, int *x, int *y, int *width, int *height) {
    __block int bx = 0, by = 0, bw = 0, bh = 0;
    runOnMain(^{
        if (!windowPtr) return;
        NSRect frame = [(NSWindow *)windowPtr frame];
        bx = (int)frame.origin.x;
        by = (int)frame.origin.y;
        bw = (int)frame.size.width;
        bh = (int)frame.size.height;
    });
    if (x) *x = bx;
    if (y) *y = by;
    if (width) *width = bw;
    if (height) *height = bh;
}

static int windowIsFullscreen(void *windowPtr) {
    __block int full = 0;
    runOnMain(^{
        if (!windowPtr) return;
        full = [(NSWindow *)windowPtr styleMask] & NSWindowStyleMaskFullScreen ? 1 : 0;
    });
    return full;
}

static void webViewSetZoom(void *webViewPtr, double zoom) {
    if (@available(macOS 11.0, *)) {
        runOnMain(^{
            if (!webViewPtr) return;
            ((WKWebView *)webViewPtr).pageZoom = zoom;
        });
    }
}

static double webViewGetZoom(void *webViewPtr) {
    __block double zoom = 1;
    if (@available(macOS 11.0, *)) {
        runOnMain(^{
            if (!webViewPtr) return;
            zoom = ((WKWebView *)webViewPtr).pageZoom;
        });
    }
    return zoom;
}

static int appearanceDark(void) {
    __block int dark = 0;
    runOnMain(^{
        if (!NSApp) return;
        NSAppearanceName match = [NSApp.effectiveAppearance bestMatchFromAppearancesWithNames:@[
            NSAppearanceNameAqua, NSAppearanceNameDarkAqua]];
        dark = [match isEqualToString:NSAppearanceNameDarkAqua] ? 1 : 0;
    });
    return dark;
}

static int reducedMotion(void) {
    __block int reduce = 0;
    runOnMain(^{
        reduce = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion ? 1 : 0;
    });
    return reduce;
}

static char *accentHex(void) {
    __block char *out = NULL;
    runOnMain(^{
        NSColor *c = [[NSColor controlAccentColor] colorUsingColorSpace:[NSColorSpace sRGBColorSpace]];
        if (!c) return;
        int r = (int)(c.redComponent * 255.0);
        int g = (int)(c.greenComponent * 255.0);
        int b = (int)(c.blueComponent * 255.0);
        out = strdup([[NSString stringWithFormat:@"#%02x%02x%02x", r, g, b] UTF8String]);
    });
    return out;
}

static char *localeIdentifier(void) {
    __block char *out = NULL;
    runOnMain(^{
        NSString *ident = [[NSLocale currentLocale] localeIdentifier];
        if (ident) out = strdup([ident UTF8String]);
    });
    return out;
}

static void *copyBytes(NSData *data, int *outLen) {
    if (!data || data.length == 0 || data.length > 64 * 1024 * 1024) {
        if (outLen) *outLen = 0;
        return NULL;
    }
    void *buf = malloc(data.length);
    if (!buf) {
        if (outLen) *outLen = 0;
        return NULL;
    }
    memcpy(buf, data.bytes, data.length);
    if (outLen) *outLen = (int)data.length;
    return buf;
}

static void *copyWebViewPNG(void *webViewPtr, int *outLen) {
    __block NSData *png = nil;
    runOnMain(^{
        WKWebView *wv = (WKWebView *)webViewPtr;
        if (!wv) return;
        dispatch_semaphore_t sem = dispatch_semaphore_create(0);
        WKSnapshotConfiguration *cfg = [[WKSnapshotConfiguration alloc] init];
        [wv takeSnapshotWithConfiguration:cfg completionHandler:^(NSImage *image, NSError *error) {
            if (image) {
                NSData *tiff = [image TIFFRepresentation];
                NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithData:tiff];
                if (rep) {
                    png = [[rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}] retain];
                    [rep release];
                }
            }
            dispatch_semaphore_signal(sem);
        }];
        waitForUI(sem);
        dispatch_release(sem);
        [cfg release];
    });
    void *buf = copyBytes(png, outLen);
    [png release];
    return buf;
}

static void *copyWebViewPDF(void *webViewPtr, int *outLen) {
    __block NSData *pdf = nil;
    if (@available(macOS 11.0, *)) {
        runOnMain(^{
            WKWebView *wv = (WKWebView *)webViewPtr;
            if (!wv) return;
            dispatch_semaphore_t sem = dispatch_semaphore_create(0);
            WKPDFConfiguration *cfg = [[WKPDFConfiguration alloc] init];
            [wv createPDFWithConfiguration:cfg completionHandler:^(NSData *data, NSError *error) {
                if (data) pdf = [data retain];
                dispatch_semaphore_signal(sem);
            }];
            waitForUI(sem);
            dispatch_release(sem);
            [cfg release];
        });
    }
    void *buf = copyBytes(pdf, outLen);
    [pdf release];
    return buf;
}

*/
import "C"
import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/tituscheng/webviewgo/internal/types"
)

// darwinWebView is the macOS WKWebView backend.
type darwinWebView struct {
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
	pending      sync.WaitGroup // for scheme tasks
	pump         *responsePump  // batches Bind/BindRaw responses onto the main thread
	bootstrapped bool
	onEvent      func(string, json.RawMessage)
	policy       func(string) types.Decision
	onDownload   func(types.Download) error
	userScripts  []string
	scriptMu     sync.Mutex
}

// init pins the main goroutine to the main OS thread. On macOS, AppKit
// requires that NSApplication's run loop and all NSWindow/WKWebView calls
// happen on the process's main thread (thread 0). Package init functions run
// on the main goroutine before main(), while it is still on the main thread,
// so this is the only reliable place to lock it. Callers must invoke New and
// Run from the main goroutine.
func init() {
	runtime.LockOSThread()
}

func cBool(b bool) C.int { return C.int(boolInt(b)) }

func newNative(opts types.Options) (Platform, error) {
	if opts.HideDock {
		C.setActivationPolicyAccessory()
	} else {
		C.setActivationPolicyRegular()
	}
	C.installEditMenu()
	C.activateApp()
	// Activation can promote an accessory process back onto the Dock.
	if opts.HideDock {
		C.setActivationPolicyAccessory()
	}

	title := C.CString(opts.Title)
	defer C.free(unsafe.Pointer(title))

	styleMask := C.int(C.NSWindowStyleMaskTitled | C.NSWindowStyleMaskClosable |
		C.NSWindowStyleMaskMiniaturizable)
	if opts.Resizable {
		styleMask |= C.NSWindowStyleMaskResizable
	}
	if opts.Frameless {
		styleMask = C.NSWindowStyleMaskBorderless
		if opts.Resizable {
			styleMask |= C.NSWindowStyleMaskResizable
		}
	}

	window := C.createWindow(C.int(opts.Width), C.int(opts.Height), styleMask, title, cBool(opts.Center))
	if window == nil {
		return nil, fmt.Errorf("core: failed to create window")
	}

	if opts.Transparent {
		C.makeTransparent(window, nil)
	}

	wv := &darwinWebView{
		logger:      logOpts(opts),
		bindings:    make(map[string]func([]any) (any, error)),
		rawBindings: make(map[string]func(json.RawMessage) (json.RawMessage, error)),
		schemes:     make(map[string]types.SchemeHandler),
		done:        make(chan struct{}),
	}
	wv.ctx, wv.cancel = context.WithCancel(context.Background())
	wv.handle = nextHandle(wv)
	wv.window = unsafe.Pointer(window)
	wv.pump = newResponsePump(wv.evalAsync)

	for scheme, handler := range opts.Schemes {
		wv.schemes[scheme] = handler
	}
	schemeNames, freeSchemes := schemeNamesToC(wv.schemes)
	defer freeSchemes()
	var schemeArr **C.char
	if len(schemeNames) > 0 {
		schemeArr = &schemeNames[0]
	}

	webView := C.createWebView(window, C.uintptr_t(wv.handle), cBool(opts.Devtools),
		schemeArr, C.int(len(schemeNames)))
	if webView == nil {
		return nil, fmt.Errorf("core: failed to create webview")
	}
	wv.webView = unsafe.Pointer(webView)

	if opts.Transparent {
		C.makeTransparent(window, webView)
	}

	if opts.UserAgent != "" {
		ua := C.CString(opts.UserAgent)
		C.setUserAgent(wv.webView, ua)
		C.free(unsafe.Pointer(ua))
	}

	C.windowShow(window)
	if opts.HideDock {
		C.setActivationPolicyAccessory()
	}

	return wv, nil
}

func (w *darwinWebView) Run() error {
	noteMainLoop(true)
	defer noteMainLoop(false)
	defer close(w.done)
	C.runApp()
	return nil
}

// RunOnMain runs fn on the main queue while the AppKit loop is running.
// Before Run, and from the main thread, fn runs on the caller so unit tests
// that have no run loop still observe the callback.
func RunOnMain(fn func()) {
	if fn == nil {
		return
	}
	if !mainLoopRunning.Load() || C.wvIsMainThread() != 0 {
		fn()
		return
	}
	C.wvAsyncMain(C.uintptr_t(parkMain(fn)))
}

//export goRunOnMainCallback
func goRunOnMainCallback(token C.uintptr_t) {
	callMainToken(uintptr(token))
}

func (w *darwinWebView) Terminate() {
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
	C.stopApp()
}

func (w *darwinWebView) Destroy() error {
	w.Terminate()
	select {
	case <-w.done:
	case <-w.ctx.Done():
	}
	// Drain any in-flight scheme tasks with a timeout to avoid hanging.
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
	C.deactivateApp()
	return nil
}

func (w *darwinWebView) SetUserAgent(ua string) {
	cs := C.CString(ua)
	defer C.free(unsafe.Pointer(cs))
	C.setUserAgent(w.webView, cs)
}

func (w *darwinWebView) SetTitle(title string) {
	cs := C.CString(title)
	defer C.free(unsafe.Pointer(cs))
	C.windowSetTitle(w.window, cs)
}

func (w *darwinWebView) SetSize(width, height int, hint types.Hint) {
	switch hint {
	case types.HintMin:
		C.windowSetMinSize(w.window, C.int(width), C.int(height))
	case types.HintMax:
		C.windowSetMaxSize(w.window, C.int(width), C.int(height))
	default:
		C.windowSetSize(w.window, C.int(width), C.int(height))
	}
}

func (w *darwinWebView) SetMinSize(width, height int) {
	C.windowSetMinSize(w.window, C.int(width), C.int(height))
}

func (w *darwinWebView) SetMaxSize(width, height int) {
	C.windowSetMaxSize(w.window, C.int(width), C.int(height))
}

func (w *darwinWebView) SetFullscreen(fullscreen bool) {
	C.windowSetFullscreen(w.window, cBool(fullscreen))
}

func (w *darwinWebView) SetAlwaysOnTop(alwaysOnTop bool) {
	C.windowSetAlwaysOnTop(w.window, cBool(alwaysOnTop))
}

func (w *darwinWebView) Show() {
	C.windowShow(w.window)
}

func (w *darwinWebView) Hide() {
	C.windowHide(w.window)
}

func (w *darwinWebView) Navigate(url string) error {
	cs := C.CString(url)
	defer C.free(unsafe.Pointer(cs))
	C.webViewNavigate(w.webView, cs)
	return nil
}

func (w *darwinWebView) LoadHTML(html, baseURL string) error {
	chs := C.CString(html)
	defer C.free(unsafe.Pointer(chs))
	cbase := C.CString(baseURL)
	defer C.free(unsafe.Pointer(cbase))
	C.webViewLoadHTML(w.webView, chs, cbase)
	return nil
}

func (w *darwinWebView) Reload() {
	C.webViewReload(w.webView)
}

func (w *darwinWebView) Back() {
	C.webViewGoBack(w.webView)
}

func (w *darwinWebView) Forward() {
	C.webViewGoForward(w.webView)
}

func (w *darwinWebView) Eval(script string) error {
	cs := C.CString(script)
	defer C.free(unsafe.Pointer(cs))
	C.webViewEval(w.webView, cs, C.uintptr_t(w.handle))
	return nil
}

// Init installs script at document start on every navigation, including
// subframes, and evaluates it once for the current document.
func (w *darwinWebView) Init(script string) error {
	w.mu.Lock()
	w.userScripts = append(w.userScripts, script)
	w.mu.Unlock()
	w.scriptMu.Lock()
	cs := C.CString(script)
	C.addUserScript(w.webView, cs)
	C.free(unsafe.Pointer(cs))
	w.scriptMu.Unlock()
	return w.Eval(script)
}

// ReplaceDocumentScript swaps one document-start script and reinstalls the
// full set. Removing only the theme script is not available, so every script
// this webview installed is added again.
func (w *darwinWebView) ReplaceDocumentScript(prev, next string) error {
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
	w.reinstallUserScripts(scripts)
	return nil
}

func (w *darwinWebView) reinstallUserScripts(scripts []string) {
	w.scriptMu.Lock()
	defer w.scriptMu.Unlock()
	C.clearUserScripts(w.webView)
	for _, script := range scripts {
		cs := C.CString(script)
		C.addUserScript(w.webView, cs)
		C.free(unsafe.Pointer(cs))
	}
}

func (w *darwinWebView) Bind(name string, fn func(args []any) (any, error)) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.rawBindings[name]; ok {
		return fmt.Errorf("webview: Bind %q: already bound as raw binding", name)
	}
	w.bindings[name] = fn
	w.installBindingLocked(name)
	return nil
}

func (w *darwinWebView) BindRaw(name string, fn func(json.RawMessage) (json.RawMessage, error)) error {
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
func (w *darwinWebView) installBindingLocked(name string) {
	bootstrap, binding := prepareBindingScripts(&w.bootstrapped, name, WebKitBridgePost)
	if bootstrap != "" {
		w.addAndEvalLocked(bootstrap)
	}
	w.addAndEvalLocked(binding)
}

func (w *darwinWebView) addAndEvalLocked(script string) {
	w.userScripts = append(w.userScripts, script)
	w.scriptMu.Lock()
	cs := C.CString(script)
	C.addUserScript(w.webView, cs)
	C.free(unsafe.Pointer(cs))
	w.scriptMu.Unlock()
	_ = w.Eval(script)
}

// SetEventHandler receives events posted by page script.
func (w *darwinWebView) SetEventHandler(fn func(string, json.RawMessage)) {
	w.mu.Lock()
	w.onEvent = fn
	w.mu.Unlock()
}

// SetPolicy installs the navigation classifier used by the WKNavigationDelegate.
func (w *darwinWebView) SetPolicy(fn func(string) types.Decision) {
	w.mu.Lock()
	w.policy = fn
	w.mu.Unlock()
}

// SetDownloadHandler receives downloads reported by the navigation delegate.
func (w *darwinWebView) SetDownloadHandler(fn func(types.Download) error) {
	w.mu.Lock()
	w.onDownload = fn
	w.mu.Unlock()
}

// evalAsync runs script on the main thread; safe to call from a goroutine.
func (w *darwinWebView) evalAsync(script string) {
	if w.isTerminated() || w.webView == nil {
		return
	}
	cs := C.CString(script)
	defer C.free(unsafe.Pointer(cs))
	C.webViewEvalAsync(w.webView, cs)
}

// isTerminated reports whether the webview has been terminated.
func (w *darwinWebView) isTerminated() bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.terminated
}

func (w *darwinWebView) ClipboardReadText() (string, error) {
	cs := C.clipboardReadText()
	if cs == nil {
		return "", nil
	}
	defer C.free(unsafe.Pointer(cs))
	return C.GoString(cs), nil
}

func (w *darwinWebView) ClipboardWriteText(text string) error {
	cs := C.CString(text)
	defer C.free(unsafe.Pointer(cs))
	C.clipboardWriteText(cs)
	return nil
}

func (w *darwinWebView) Notify(title, body string) error {
	ct := C.CString(title)
	defer C.free(unsafe.Pointer(ct))
	cb := C.CString(body)
	defer C.free(unsafe.Pointer(cb))
	C.showNotification(ct, cb)
	return nil
}

func (w *darwinWebView) SetFrame(x, y, width, height int) {
	C.windowSetFrame(w.window, C.int(x), C.int(y), C.int(width), C.int(height))
}

func (w *darwinWebView) SetZoom(z float64) {
	C.webViewSetZoom(w.webView, C.double(z))
}

func (w *darwinWebView) WindowState() (types.WindowState, bool) {
	if w.window == nil {
		return types.WindowState{}, false
	}
	var x, y, width, height C.int
	C.windowGetFrame(w.window, &x, &y, &width, &height)
	return types.WindowState{
		X:          int(x),
		Y:          int(y),
		Width:      int(width),
		Height:     int(height),
		Fullscreen: C.windowIsFullscreen(w.window) != 0,
		Zoom:       float64(C.webViewGetZoom(w.webView)),
	}, true
}

func (w *darwinWebView) Theme() types.Theme {
	theme := types.Theme{Appearance: types.AppearanceLight}
	if C.appearanceDark() != 0 {
		theme.Appearance = types.AppearanceDark
	}
	theme.ReducedMotion = C.reducedMotion() != 0
	if accent := C.accentHex(); accent != nil {
		theme.Accent = C.GoString(accent)
		C.free(unsafe.Pointer(accent))
	}
	if loc := C.localeIdentifier(); loc != nil {
		theme.Locale = C.GoString(loc)
		C.free(unsafe.Pointer(loc))
	}
	return theme
}

func (w *darwinWebView) CapturePNG(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if w.webView == nil {
		return nil, fmt.Errorf("webview: capture png: webview is not open")
	}
	var n C.int
	ptr := C.copyWebViewPNG(w.webView, &n)
	if ptr == nil || n <= 0 {
		return nil, fmt.Errorf("webview: capture png failed")
	}
	defer C.free(ptr)
	return C.GoBytes(unsafe.Pointer(ptr), n), nil
}

func (w *darwinWebView) PrintPDF(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if w.webView == nil {
		return nil, fmt.Errorf("webview: print pdf: webview is not open")
	}
	var n C.int
	ptr := C.copyWebViewPDF(w.webView, &n)
	if ptr == nil || n <= 0 {
		return nil, fmt.Errorf("webview: print pdf failed")
	}
	defer C.free(ptr)
	return C.GoBytes(unsafe.Pointer(ptr), n), nil
}

//export goWebViewDecideNavigation
func goWebViewDecideNavigation(handle C.uintptr_t, url *C.char, handler C.uintptr_t) {
	raw := ""
	if url != nil {
		raw = C.GoString(url)
	}
	go func() {
		cancel := C.int(0)
		defer func() {
			if recover() != nil {
				cancel = 1
			}
			C.finishNavigationDecision(unsafe.Pointer(uintptr(handler)), cancel)
		}()
		wv, ok := getPlatform(uintptr(handle))
		if !ok || raw == "" {
			return
		}
		dw := wv.(*darwinWebView)
		dw.mu.RLock()
		policy := dw.policy
		download := dw.onDownload
		dw.mu.RUnlock()
		if policy == nil {
			return
		}
		switch policy(raw) {
		case types.DecisionAllow:
		case types.DecisionOpenExternal:
			go func() {
				if err := OpenExternal(raw); err != nil {
					dw.logger.Warn("open external failed", "err", err)
				}
			}()
			cancel = 1
		case types.DecisionDownload:
			if download != nil {
				go func() {
					if err := download(types.Download{URL: raw}); err != nil {
						dw.logger.Warn("download handler failed", "err", err)
					}
				}()
			}
			cancel = 1
		default:
			cancel = 1
		}
	}()
}

//export goWebViewDownload
func goWebViewDownload(handle C.uintptr_t, url, mime, name *C.char) {
	wv, ok := getPlatform(uintptr(handle))
	if !ok {
		return
	}
	dw := wv.(*darwinWebView)
	dw.mu.RLock()
	download := dw.onDownload
	dw.mu.RUnlock()
	if download == nil {
		return
	}
	d := types.Download{
		URL:           C.GoString(url),
		MIME:          C.GoString(mime),
		SuggestedName: C.GoString(name),
	}
	go func() { _ = download(d) }()
}

//export goWebViewMessageReceived
func goWebViewMessageReceived(handle C.uintptr_t, name *C.char, body *C.char) {
	wv, ok := getPlatform(uintptr(handle))
	if !ok {
		return
	}
	dw := wv.(*darwinWebView)
	n := C.GoString(name)
	b := C.GoString(body)

	if n == "goBridge" {
		dw.mu.RLock()
		ev := dw.onEvent
		dw.mu.RUnlock()
		host := newPlatformBridgeHost(
			dw.lookupBinding,
			dw.isTerminated,
			dw.pump.enqueue,
			dw.logger,
		)
		host.event = ev
		parseBridgeMessage(host, b)
	}
}

func (w *darwinWebView) lookupBinding(name string) bridgeBindings {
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

//export goWebViewNavigationFinished
func goWebViewNavigationFinished(handle C.uintptr_t, url *C.char) {
	// Hook for future use (e.g., protocol injection)
}
