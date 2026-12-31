// The Mac window of SRT Bridge Output (window_darwin.go), as the bridge has it (srt_bridge/appshell_darwin.m):
// the interface in a WKWebView, a Dock icon and a menu. Closing the window ends the program and all its
// outputs, as on Windows; it asks first while outputs are running. Quit (menu, Dock, Cmd-Q) does the same.

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#include "_cgo_export.h"

static NSString *bridgeURL;
static NSString *bridgeTitle;
static NSWindow *window;
static WKWebView *webView;

static void stopRunLoop(void) {
	[NSApp stop:nil];
	// stop takes effect after the next event: send one.
	NSEvent *e = [NSEvent otherEventWithType:NSEventTypeApplicationDefined location:NSZeroPoint modifierFlags:0
		timestamp:0 windowNumber:0 context:nil subtype:0 data1:0 data2:0];
	[NSApp postEvent:e atStart:YES];
}

static void openInBrowser(NSURL *url) {
	[[NSWorkspace sharedWorkspace] openURL:url];
}

static BOOL isInterface(NSURL *url) {
	NSURL *base = [NSURL URLWithString:bridgeURL];
	return [url.host isEqualToString:base.host] && [url.port isEqual:base.port];
}

@interface BridgeDelegate : NSObject <NSApplicationDelegate, NSWindowDelegate, WKUIDelegate, WKNavigationDelegate,
	WKScriptMessageHandler>
@end

@implementation BridgeDelegate

- (void)makeWindow {
	NSRect screen = [NSScreen mainScreen].visibleFrame;
	CGFloat w = MIN(1200, screen.size.width), h = MIN(640, screen.size.height);
	NSRect frame = NSMakeRect(NSMidX(screen) - w / 2, NSMidY(screen) - h / 2, w, h);
	window = [[NSWindow alloc] initWithContentRect:frame
		styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable |
			NSWindowStyleMaskResizable
		backing:NSBackingStoreBuffered defer:NO];
	window.title = bridgeTitle;
	window.minSize = NSMakeSize(800, 400);
	window.releasedWhenClosed = NO;
	window.delegate = self;
	window.backgroundColor = [NSColor colorWithSRGBRed:0.04 green:0.07 blue:0.15 alpha:1];
	[window setFrameAutosaveName:@"SRTBridgeOutputMain"]; // size and place are kept for the next start

	WKWebViewConfiguration *cfg = [[WKWebViewConfiguration alloc] init];
	[cfg.userContentController addScriptMessageHandler:self name:@"srtCopy"];
	webView = [[WKWebView alloc] initWithFrame:window.contentView.bounds configuration:cfg];
	webView.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
	webView.UIDelegate = self;
	webView.navigationDelegate = self;
	[webView setValue:@NO forKey:@"drawsBackground"]; // no white flash before the page draws
	if (@available(macOS 13.3, *)) {
		webView.inspectable = YES; // Safari > Develop, for debugging the interface
	}
	window.contentView = webView;
	[webView loadRequest:[NSURLRequest requestWithURL:[NSURL URLWithString:bridgeURL]]];
	[window makeKeyAndOrderFront:nil];
	[NSApp activateIgnoringOtherApps:YES];
}

- (void)showWindow:(id)sender {
	[window makeKeyAndOrderFront:nil];
	[NSApp activateIgnoringOtherApps:YES];
}
- (void)openInBrowser:(id)sender {
	openInBrowser([NSURL URLWithString:bridgeURL]);
}
- (void)reload:(id)sender {
	[webView reload];
}

// ---- application ----
- (void)applicationDidFinishLaunching:(NSNotification *)n {
	[self makeWindow];
}
- (BOOL)applicationShouldHandleReopen:(NSApplication *)app hasVisibleWindows:(BOOL)flag {
	[self showWindow:nil];
	return NO;
}
- (NSMenu *)applicationDockMenu:(NSApplication *)app {
	NSMenu *m = [[NSMenu alloc] init];
	[m addItemWithTitle:@"Show Window" action:@selector(showWindow:) keyEquivalent:@""].target = self;
	[m addItemWithTitle:@"Open in Browser" action:@selector(openInBrowser:) keyEquivalent:@""].target = self;
	return m;
}
- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)app {
	int n = outGoRunning();
	if (n > 0) {
		[self showWindow:nil];
		NSAlert *a = [[NSAlert alloc] init];
		a.messageText = @"End SRT Bridge Output?";
		a.informativeText = [NSString stringWithFormat:@"%d output(s) are running.\n\nClosing this window stops them.", n];
		[a addButtonWithTitle:@"Cancel"];
		[a addButtonWithTitle:@"End SRT Bridge Output"];
		if ([a runModal] != NSAlertSecondButtonReturn) {
			return NSTerminateCancel;
		}
	}
	// Stop the decoders cleanly here (an SDI port is released), then let macOS quit (also at logout).
	outGoEnd();
	return NSTerminateNow;
}

// ---- window: closing it ends the program, as on Windows ----
- (BOOL)windowShouldClose:(NSWindow *)sender {
	[NSApp terminate:self];
	return NO; // still here: quitting was cancelled
}

// ---- web view: the browser's dialogs, links out of the interface, copying ----
- (void)webView:(WKWebView *)wv runJavaScriptAlertPanelWithMessage:(NSString *)message
	initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(void))done {
	NSAlert *a = [[NSAlert alloc] init];
	a.messageText = @"SRT Bridge Output";
	a.informativeText = message;
	[a beginSheetModalForWindow:window completionHandler:^(NSModalResponse r) { done(); }];
}
- (void)webView:(WKWebView *)wv runJavaScriptConfirmPanelWithMessage:(NSString *)message
	initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(BOOL))done {
	NSAlert *a = [[NSAlert alloc] init];
	a.messageText = @"SRT Bridge Output";
	a.informativeText = message;
	[a addButtonWithTitle:@"OK"];
	[a addButtonWithTitle:@"Cancel"];
	[a beginSheetModalForWindow:window completionHandler:^(NSModalResponse r) { done(r == NSAlertFirstButtonReturn); }];
}
- (void)webView:(WKWebView *)wv runJavaScriptTextInputPanelWithPrompt:(NSString *)prompt
	defaultText:(NSString *)text initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(NSString *))done {
	NSAlert *a = [[NSAlert alloc] init];
	a.messageText = @"SRT Bridge Output";
	a.informativeText = prompt;
	NSTextField *field = [[NSTextField alloc] initWithFrame:NSMakeRect(0, 0, 300, 24)];
	field.stringValue = text ?: @"";
	a.accessoryView = field;
	[a addButtonWithTitle:@"OK"];
	[a addButtonWithTitle:@"Cancel"];
	[a beginSheetModalForWindow:window completionHandler:^(NSModalResponse r) {
		done(r == NSAlertFirstButtonReturn ? field.stringValue : nil);
	}];
}
// target=_blank and window.open: in the default browser
- (WKWebView *)webView:(WKWebView *)wv createWebViewWithConfiguration:(WKWebViewConfiguration *)cfg
	forNavigationAction:(WKNavigationAction *)action windowFeatures:(WKWindowFeatures *)features {
	if (action.request.URL) openInBrowser(action.request.URL);
	return nil;
}
// a link to another site: in the default browser; the interface itself stays here
- (void)webView:(WKWebView *)wv decidePolicyForNavigationAction:(WKNavigationAction *)action
	decisionHandler:(void (^)(WKNavigationActionPolicy))decide {
	NSURL *url = action.request.URL;
	if (action.targetFrame.isMainFrame && url && !isInterface(url) && ![url.scheme isEqualToString:@"about"]) {
		openInBrowser(url);
		decide(WKNavigationActionPolicyCancel);
		return;
	}
	decide(WKNavigationActionPolicyAllow);
}
// copy() in app.js: the clipboard of the Mac, also where the web clipboard API is not allowed
- (void)userContentController:(WKUserContentController *)ucc didReceiveScriptMessage:(WKScriptMessage *)msg {
	if ([msg.name isEqualToString:@"srtCopy"] && [msg.body isKindOfClass:[NSString class]]) {
		[[NSPasteboard generalPasteboard] clearContents];
		[[NSPasteboard generalPasteboard] setString:msg.body forType:NSPasteboardTypeString];
	}
}
@end

static NSMenuItem *submenu(NSMenu *bar, NSString *title) {
	NSMenuItem *item = [[NSMenuItem alloc] init];
	item.submenu = [[NSMenu alloc] initWithTitle:title];
	[bar addItem:item];
	return item;
}

static NSMenu *mainMenu(id target) {
	NSMenu *bar = [[NSMenu alloc] init];
	NSMenu *app = submenu(bar, @"SRT Bridge Output").submenu;
	[app addItemWithTitle:[@"About " stringByAppendingString:bridgeTitle]
		action:@selector(orderFrontStandardAboutPanel:) keyEquivalent:@""];
	[app addItem:[NSMenuItem separatorItem]];
	[app addItemWithTitle:@"Hide SRT Bridge Output" action:@selector(hide:) keyEquivalent:@"h"];
	[app addItem:[NSMenuItem separatorItem]];
	[app addItemWithTitle:@"Quit SRT Bridge Output" action:@selector(terminate:) keyEquivalent:@"q"];

	// Without an Edit menu, Cmd-C/V/X/A do nothing in the fields of the interface.
	NSMenu *edit = submenu(bar, @"Edit").submenu;
	[edit addItemWithTitle:@"Undo" action:@selector(undo:) keyEquivalent:@"z"];
	[edit addItemWithTitle:@"Redo" action:@selector(redo:) keyEquivalent:@"Z"];
	[edit addItem:[NSMenuItem separatorItem]];
	[edit addItemWithTitle:@"Cut" action:@selector(cut:) keyEquivalent:@"x"];
	[edit addItemWithTitle:@"Copy" action:@selector(copy:) keyEquivalent:@"c"];
	[edit addItemWithTitle:@"Paste" action:@selector(paste:) keyEquivalent:@"v"];
	[edit addItemWithTitle:@"Select All" action:@selector(selectAll:) keyEquivalent:@"a"];

	NSMenu *view = submenu(bar, @"View").submenu;
	[view addItemWithTitle:@"Reload" action:@selector(reload:) keyEquivalent:@"r"].target = target;
	[view addItemWithTitle:@"Open in Browser" action:@selector(openInBrowser:) keyEquivalent:@"b"].target = target;

	NSMenu *win = submenu(bar, @"Window").submenu;
	[win addItemWithTitle:@"Minimize" action:@selector(performMiniaturize:) keyEquivalent:@"m"];
	[win addItemWithTitle:@"Zoom" action:@selector(performZoom:) keyEquivalent:@""];
	[win addItem:[NSMenuItem separatorItem]];
	[win addItemWithTitle:@"SRT Bridge Output" action:@selector(showWindow:) keyEquivalent:@"0"].target = target;
	NSApp.windowsMenu = win;
	return bar;
}

static BridgeDelegate *delegate;
// Live video must not wait: App Nap would slow the timers and network of a window in the background. (That the
// Mac does not fall asleep is the bridge's own task, awake_darwin.go, also without a window.)
static id<NSObject> liveActivity;

void outAppRun(const char *url, const char *title) {
	@autoreleasepool {
		bridgeURL = [[NSString alloc] initWithUTF8String:url];
		bridgeTitle = [[NSString alloc] initWithUTF8String:title];
		[NSApplication sharedApplication];
		[NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
		liveActivity = [[NSProcessInfo processInfo]
			beginActivityWithOptions:NSActivityUserInitiatedAllowingIdleSystemSleep | NSActivityLatencyCritical
			                  reason:@"SRT Bridge Output plays out live video"];
		delegate = [[BridgeDelegate alloc] init];
		NSApp.delegate = delegate;
		NSApp.mainMenu = mainMenu(delegate);
		[NSApp run];
	}
}

void outAppStop(void) {
	dispatch_async(dispatch_get_main_queue(), ^{ stopRunLoop(); });
}
