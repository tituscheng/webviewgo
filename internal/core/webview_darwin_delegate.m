#import "webview_darwin_delegate.h"

@implementation WebViewDelegate

- (void)userContentController:(WKUserContentController *)userContentController
      didReceiveScriptMessage:(WKScriptMessage *)message {
    NSString *name = message.name;
    NSString *body = @"";
    if ([message.body isKindOfClass:[NSString class]]) {
        body = message.body;
    } else if (message.body) {
        NSError *err = nil;
        NSData *data = [NSJSONSerialization dataWithJSONObject:message.body options:0 error:&err];
        if (!err && data) {
            body = [[[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding] autorelease];
        }
    }
    char *cname = strdup([name UTF8String]);
    char *cbody = strdup([body UTF8String]);
    goWebViewMessageReceived(self.handle, cname, cbody);
    free(cname);
    free(cbody);
}

- (void)webView:(WKWebView *)webView didFinishNavigation:(WKNavigation *)navigation {
    NSString *url = webView.URL.absoluteString ?: @"";
    char *curl = strdup([url UTF8String] ?: "");
    goWebViewNavigationFinished(self.handle, curl);
    free(curl);
}

- (void)webView:(WKWebView *)webView
    decidePolicyForNavigationAction:(WKNavigationAction *)navigationAction
                    decisionHandler:(void (^)(WKNavigationActionPolicy))decisionHandler {
    NSString *url = navigationAction.request.URL.absoluteString ?: @"";
    char *curl = strdup([url UTF8String] ?: "");
    // The policy runs off the UI thread. Calling decisionHandler here would
    // keep this thread inside the callback while Go waits on the main queue.
    void (^copied)(WKNavigationActionPolicy) = Block_copy(decisionHandler);
    goWebViewDecideNavigation(self.handle, curl, (uintptr_t)copied);
    free(curl);
}

- (void)webView:(WKWebView *)webView
    decidePolicyForNavigationResponse:(WKNavigationResponse *)navigationResponse
                      decisionHandler:(void (^)(WKNavigationResponsePolicy))decisionHandler {
    if (!navigationResponse.canShowMIMEType) {
        NSString *url = navigationResponse.response.URL.absoluteString ?: @"";
        NSString *mime = navigationResponse.response.MIMEType ?: @"";
        NSString *name = navigationResponse.response.suggestedFilename ?: @"";
        char *cu = strdup([url UTF8String] ?: "");
        char *cm = strdup([mime UTF8String] ?: "");
        char *cn = strdup([name UTF8String] ?: "");
        goWebViewDownload(self.handle, cu, cm, cn);
        free(cu);
        free(cm);
        free(cn);
        decisionHandler(WKNavigationResponsePolicyCancel);
        return;
    }
    decisionHandler(WKNavigationResponsePolicyAllow);
}

- (void)windowWillClose:(NSNotification *)notification {
    goWebViewWindowWillClose(self.handle);
}

@end
