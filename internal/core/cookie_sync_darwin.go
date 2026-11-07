//go:build darwin

package core

/*
#import <WebKit/WebKit.h>
#import <dispatch/dispatch.h>

// waitForCookieStore blocks until sem is signaled. WKHTTPCookieStore delivers
// its completion handlers on the main thread, so if we are called on the main
// thread (e.g. SetCookie before Run starts the app run loop) we must pump the
// run loop while waiting — otherwise the handler can never run and we
// deadlock. Off the main thread, a plain wait is correct: the main run loop
// (driven by [NSApp run]) delivers the handler.
static void waitForCookieStore(dispatch_semaphore_t sem) {
    if ([NSThread isMainThread]) {
        while (dispatch_semaphore_wait(sem, DISPATCH_TIME_NOW) != 0) {
            [[NSRunLoop currentRunLoop] runMode:NSDefaultRunLoopMode
                                     beforeDate:[NSDate dateWithTimeIntervalSinceNow:0.01]];
        }
    } else {
        dispatch_semaphore_wait(sem, DISPATCH_TIME_FOREVER);
    }
}

// runOnMain executes block on the main thread. WKWebView and its cookie store
// must be touched only on the main thread; cookie sync is frequently triggered
// from a background goroutine (the cookie manager's flush), so the WebKit work
// is hopped onto the main queue. When already on the main thread the block runs
// inline so the existing run-loop-pumping wait still applies.
static void runOnMain(void (^block)(void)) {
    if ([NSThread isMainThread]) {
        block();
    } else {
        dispatch_sync(dispatch_get_main_queue(), block);
    }
}

static void syncCookie(void *webViewPtr, const char *name, const char *value,
                       const char *domain, const char *path, double expires,
                       int secure, int httpOnly, int hostOnly, int sameSite) {
    NSMutableDictionary *props = [NSMutableDictionary dictionary];
    props[NSHTTPCookieName] = [NSString stringWithUTF8String:name];
    props[NSHTTPCookieValue] = [NSString stringWithUTF8String:value];
    // The store keeps domains in canonical (no leading dot) form. NSHTTPCookie
    // uses the leading dot to distinguish scope: "example.com" is host-only
    // (exact host) while ".example.com" also matches subdomains. Re-apply the
    // dot for domain-wide cookies so native scoping matches the Go-side jar.
    NSString *cookieDomain = [NSString stringWithUTF8String:domain];
    if (!hostOnly && cookieDomain.length > 0 && ![cookieDomain hasPrefix:@"."]) {
        cookieDomain = [@"." stringByAppendingString:cookieDomain];
    }
    props[NSHTTPCookieDomain] = cookieDomain;
    props[NSHTTPCookiePath] = [NSString stringWithUTF8String:path];
    if (expires > 0) {
        props[NSHTTPCookieExpires] = [NSDate dateWithTimeIntervalSince1970:expires];
    }
    if (secure) {
        props[NSHTTPCookieSecure] = @"TRUE";
    }
    if (httpOnly) {
        props[@"HttpOnly"] = @"TRUE";
    }
    if (sameSite == 1) {
        props[NSHTTPCookieSameSitePolicy] = @"Lax";
    } else if (sameSite == 2) {
        props[NSHTTPCookieSameSitePolicy] = @"Strict";
    } else if (sameSite == 3) {
        props[NSHTTPCookieSameSitePolicy] = @"None";
    }

    NSHTTPCookie *cookie = [NSHTTPCookie cookieWithProperties:props];
    if (!cookie) return;

    runOnMain(^{
        WKWebView *wv = (WKWebView *)webViewPtr;
        if (!wv) return;
        WKHTTPCookieStore *mainStore = wv.configuration.websiteDataStore.httpCookieStore;
        dispatch_semaphore_t sem = dispatch_semaphore_create(0);
        [mainStore setCookie:cookie completionHandler:^{
            dispatch_semaphore_signal(sem);
        }];
        waitForCookieStore(sem);
        dispatch_release(sem);
    });
}

static void clearAllCookies(void *webViewPtr) {
    runOnMain(^{
        WKWebView *webView = (WKWebView *)webViewPtr;
        if (!webView) return;
        WKHTTPCookieStore *store = webView.configuration.websiteDataStore.httpCookieStore;
        // Fetch first, then delete at the top level. Deleting inside the
        // getAllCookies handler would require re-entrant run-loop pumping (see
        // waitForCookieStore), so we hoist the snapshot out instead.
        __block NSArray<NSHTTPCookie *> *snapshot = nil;
        dispatch_semaphore_t sem = dispatch_semaphore_create(0);
        [store getAllCookies:^(NSArray<NSHTTPCookie *> *cookies) {
            snapshot = [cookies copy];
            dispatch_semaphore_signal(sem);
        }];
        waitForCookieStore(sem);
        dispatch_release(sem);

        for (NSHTTPCookie *c in snapshot) {
            dispatch_semaphore_t inner = dispatch_semaphore_create(0);
            [store deleteCookie:c completionHandler:^{
                dispatch_semaphore_signal(inner);
            }];
            waitForCookieStore(inner);
            dispatch_release(inner);
        }
        [snapshot release];
    });
}

static char *copyCookiesJSON(void *webViewPtr) {
    __block char *out = NULL;
    runOnMain(^{
        WKWebView *wv = (WKWebView *)webViewPtr;
        if (!wv) return;
        WKHTTPCookieStore *store = wv.configuration.websiteDataStore.httpCookieStore;
        __block NSArray<NSHTTPCookie *> *snapshot = nil;
        dispatch_semaphore_t sem = dispatch_semaphore_create(0);
        [store getAllCookies:^(NSArray<NSHTTPCookie *> *cookies) {
            snapshot = [cookies copy];
            dispatch_semaphore_signal(sem);
        }];
        waitForCookieStore(sem);
        dispatch_release(sem);

        NSMutableArray *arr = [NSMutableArray array];
        for (NSHTTPCookie *c in snapshot) {
            NSString *dom = c.properties[NSHTTPCookieDomain] ?: c.domain ?: @"";
            BOOL hostOnly = ![dom hasPrefix:@"."];
            NSString *canon = [dom hasPrefix:@"."] ? [dom substringFromIndex:1] : dom;
            NSString *ss = c.properties[NSHTTPCookieSameSitePolicy];
            int same = 0;
            if ([ss isEqualToString:@"Lax"]) same = 1;
            else if ([ss isEqualToString:@"Strict"]) same = 2;
            else if ([ss isEqualToString:@"None"]) same = 3;
            double exp = 0;
            if (c.expiresDate) exp = [c.expiresDate timeIntervalSince1970];
            [arr addObject:@{
                @"name": c.name ?: @"",
                @"value": c.value ?: @"",
                @"domain": canon ?: @"",
                @"path": c.path ?: @"/",
                @"expires": @(exp),
                @"secure": @(c.isSecure),
                @"httpOnly": @(c.isHTTPOnly),
                @"hostOnly": @(hostOnly),
                @"sameSite": @(same),
            }];
        }
        NSData *data = [NSJSONSerialization dataWithJSONObject:arr options:0 error:nil];
        NSString *text = @"[]";
        if (data) {
            NSString *parsed = [[[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding] autorelease];
            if (parsed) text = parsed;
        }
        // Copy before the block returns. The poll calls this from a background
        // goroutine via dispatch_sync, and the main-thread pool can drain the
        // autoreleased NSString as soon as the block ends.
        const char *utf = [text UTF8String];
        if (utf) out = strdup(utf);
        [snapshot release];
    });
    if (!out) return strdup("[]");
    return out;
}
*/
import "C"
import (
	"fmt"
	"unsafe"

	"github.com/tituscheng/webviewgo/internal/types"
)

func (w *darwinWebView) SyncCookiesToNative(cookies []types.Cookie) error {
	// Replace the native jar with this set. setCookie alone leaves deleted
	// rows in WKHTTPCookieStore, and the next pull writes them back.
	C.clearAllCookies(w.webView)
	for _, c := range cookies {
		name := C.CString(c.Name)
		value := C.CString(c.Value)
		domain := C.CString(c.Domain)
		path := C.CString(c.Path)
		var expires C.double
		if !c.Expires.IsZero() {
			expires = C.double(c.Expires.Unix())
		}
		C.syncCookie(w.webView, name, value, domain, path, expires, cBool(c.Secure), cBool(c.HTTPOnly), cBool(c.HostOnly), C.int(c.SameSite))
		C.free(unsafe.Pointer(name))
		C.free(unsafe.Pointer(value))
		C.free(unsafe.Pointer(domain))
		C.free(unsafe.Pointer(path))
	}
	return nil
}

// PullCookies reads the cookies currently stored by WKHTTPCookieStore.
func (w *darwinWebView) PullCookies() ([]types.Cookie, error) {
	if w.webView == nil {
		return []types.Cookie{}, nil
	}
	cstr := C.copyCookiesJSON(w.webView)
	if cstr == nil {
		return []types.Cookie{}, nil
	}
	defer C.free(unsafe.Pointer(cstr))
	cookies, err := decodeNativeCookies(C.GoString(cstr))
	if err != nil {
		return nil, fmt.Errorf("webview: pull cookies: %w", err)
	}
	return cookies, nil
}
