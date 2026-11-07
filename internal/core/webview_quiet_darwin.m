#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>

// Arrow and scroll selectors. WKWebView resends an unhandled keydown through
// NSView, and NSResponder beeps when the scroll command has no implementation.
// The page already received the original keydown (YouTube seek, local player
// seek). These methods only run on that resend.
@interface WebViewGoWKWebView : WKWebView
@end

@implementation WebViewGoWKWebView
- (void)moveLeft:(id)sender {}
- (void)moveRight:(id)sender {}
- (void)moveUp:(id)sender {}
- (void)moveDown:(id)sender {}
- (void)moveLeftAndModifySelection:(id)sender {}
- (void)moveRightAndModifySelection:(id)sender {}
- (void)moveUpAndModifySelection:(id)sender {}
- (void)moveDownAndModifySelection:(id)sender {}
- (void)scrollLineUp:(id)sender {}
- (void)scrollLineDown:(id)sender {}
- (void)scrollPageUp:(id)sender {}
- (void)scrollPageDown:(id)sender {}
- (void)pageUp:(id)sender {}
- (void)pageDown:(id)sender {}
@end
