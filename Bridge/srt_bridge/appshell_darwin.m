// The Mac side of SRT Bridge.app (window_darwin.go): the interface in its own window (WKWebView, the
// counterpart of WebView2 on Windows), a Dock icon and a menu. Closing the window ends the bridge, as on
// Windows; it asks first while devices are connected. Quit (menu, Dock, Cmd-Q) does the same.

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#include <signal.h>
#include <unistd.h>
#include "_cgo_export.h"

static NSString *bridgeURL;
static NSString *bridgeTitle;
static NSWindow *window;
static WKWebView *webView;
static volatile int pwOpen, pwRunning; // read from other threads
extern int pwLeaving; // update_darwin.m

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

- (void)makeWebView {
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
}

- (void)makeWindow {
	NSRect screen = [NSScreen mainScreen].visibleFrame;
	CGFloat w = MIN(1500, screen.size.width), h = MIN(950, screen.size.height);
	NSRect frame = NSMakeRect(NSMidX(screen) - w / 2, NSMidY(screen) - h / 2, w, h);
	window = [[NSWindow alloc] initWithContentRect:frame
		styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable |
			NSWindowStyleMaskResizable
		backing:NSBackingStoreBuffered defer:NO];
	window.title = [@"fastvideo " stringByAppendingString:bridgeTitle];
	window.minSize = NSMakeSize(900, 600);
	window.releasedWhenClosed = NO;
	window.delegate = self;
	window.backgroundColor = [NSColor colorWithSRGBRed:0.04 green:0.07 blue:0.15 alpha:1];
	[window setFrameAutosaveName:@"SRTBridgeMain"]; // size and place are kept for the next start

	[self makeWebView];
	pwOpen = 1;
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
	int n = srtGoConnCount();
	if (n > 0 && !pwLeaving) {
		[self showWindow:nil];
		NSAlert *a = [[NSAlert alloc] init];
		a.messageText = @"End SRT Bridge?";
		a.informativeText = [NSString stringWithFormat:
			@"%d connection(s) are active.\n\nClosing this window ends SRT Bridge and stops all streams.", n];
		[a addButtonWithTitle:@"Cancel"];
		[a addButtonWithTitle:@"End SRT Bridge"];
		if ([a runModal] != NSAlertSecondButtonReturn) {
			return NSTerminateCancel;
		}
	}
	// End the bridge cleanly here, then let macOS quit the app (also at logout and shutdown).
	srtGoEndBridge();
	return NSTerminateNow;
}

// ---- window: closing it ends the bridge, as on Windows ----
- (BOOL)windowShouldClose:(NSWindow *)sender {
	[NSApp terminate:self];
	return NO; // still here: quitting was cancelled
}

- (void)webViewWebContentProcessDidTerminate:(WKWebView *)wv { // it would stay white
	pwGoCrashed();
	dispatch_after(dispatch_time(DISPATCH_TIME_NOW, NSEC_PER_SEC), dispatch_get_main_queue(), ^{ if (wv == webView) [wv reload]; });
}

// ---- web view: the browser's dialogs, links out of the interface, copying ----
- (void)webView:(WKWebView *)wv runJavaScriptAlertPanelWithMessage:(NSString *)message
	initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(void))done {
	NSAlert *a = [[NSAlert alloc] init];
	a.messageText = @"SRT Bridge";
	a.informativeText = message;
	[a beginSheetModalForWindow:window completionHandler:^(NSModalResponse r) { done(); }];
}
- (void)webView:(WKWebView *)wv runJavaScriptConfirmPanelWithMessage:(NSString *)message
	initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(BOOL))done {
	NSAlert *a = [[NSAlert alloc] init];
	a.messageText = @"SRT Bridge";
	a.informativeText = message;
	[a addButtonWithTitle:@"OK"];
	[a addButtonWithTitle:@"Cancel"];
	[a beginSheetModalForWindow:window completionHandler:^(NSModalResponse r) { done(r == NSAlertFirstButtonReturn); }];
}
- (void)webView:(WKWebView *)wv runJavaScriptTextInputPanelWithPrompt:(NSString *)prompt
	defaultText:(NSString *)text initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(NSString *))done {
	NSAlert *a = [[NSAlert alloc] init];
	a.messageText = @"SRT Bridge";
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
	NSMenu *app = submenu(bar, @"SRT Bridge").submenu;
	[app addItemWithTitle:[@"About " stringByAppendingString:bridgeTitle]
		action:@selector(orderFrontStandardAboutPanel:) keyEquivalent:@""];
	[app addItem:[NSMenuItem separatorItem]];
	[app addItemWithTitle:@"Hide SRT Bridge" action:@selector(hide:) keyEquivalent:@"h"];
	[app addItem:[NSMenuItem separatorItem]];
	[app addItemWithTitle:@"Quit SRT Bridge" action:@selector(terminate:) keyEquivalent:@"q"];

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
	[win addItemWithTitle:@"SRT Bridge" action:@selector(showWindow:) keyEquivalent:@"0"].target = target;
	NSApp.windowsMenu = win;
	return bar;
}

static BridgeDelegate *delegate;

// ---- the browser in the window starts afresh (reopen_darwin.go) ----
static pid_t webPID(WKWebView *v, NSString *key) { // not in the public interface: 0 when WebKit does not tell
	if (![v respondsToSelector:NSSelectorFromString(key)]) return 0;
	return (pid_t)[[v valueForKey:key] intValue];
}

int pwState(void) {
	if (pwRunning) return 8;
	if (!pwOpen) return 0;
	__block int s = 1;
	void (^look)(void) = ^{
		if (window.attachedSheet || NSApp.modalWindow) s |= 2;
		if ([NSEvent pressedMouseButtons] != 0 ||
			CGEventSourceSecondsSinceLastEventType(kCGEventSourceStateHIDSystemState, kCGAnyInputEventType) < 60) {
			if (NSApp.active && window.keyWindow) s |= 4;
		}
	};
	if ([NSThread isMainThread]) look(); else dispatch_sync(dispatch_get_main_queue(), look);
	return s;
}

// The old browser is taken out of the window and its processes end, WebKit would otherwise keep them for the next page;
// then a new one comes in.
void pwReopen(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		if (pwRunning || !webView) return;
		pwRunning = 1;
		NSDate *began = [NSDate date];
		pid_t page = webPID(webView, @"_webProcessIdentifier"), gpu = webPID(webView, @"_gpuProcessIdentifier");
		webView.UIDelegate = nil;
		webView.navigationDelegate = nil;
		[webView.configuration.userContentController removeAllScriptMessageHandlers];
		window.contentView = [[NSView alloc] initWithFrame:window.contentView.bounds];
		webView = nil;
		dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
			pid_t old[2] = { page, gpu };
			for (int i = 0; i < 2; i++) {
				if (old[i] <= 0) continue;
				for (int n = 0; n < 30 && kill(old[i], 0) == 0; n++) {
					if (n == 5) kill(old[i], SIGTERM);
					if (n == 15) kill(old[i], SIGKILL);
					usleep(100000);
				}
			}
			dispatch_async(dispatch_get_main_queue(), ^{
				[delegate makeWebView];
				pwRunning = 0;
				pwGoReopened((int)(-began.timeIntervalSinceNow * 1000));
			});
		});
	});
}
// Live video must not wait: App Nap would slow the timers and network of a window in the background. (That the
// Mac does not fall asleep is the bridge's own task, awake_darwin.go, also without a window.)
static id<NSObject> liveActivity;

void srtAppRun(const char *url, const char *title) {
	@autoreleasepool {
		bridgeURL = [[NSString alloc] initWithUTF8String:url];
		bridgeTitle = [[NSString alloc] initWithUTF8String:title];
		[NSApplication sharedApplication];
		[NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
		liveActivity = [[NSProcessInfo processInfo]
			beginActivityWithOptions:NSActivityUserInitiatedAllowingIdleSystemSleep | NSActivityLatencyCritical
			                  reason:@"the SRT Bridge forwards live video"];
		delegate = [[BridgeDelegate alloc] init];
		NSApp.delegate = delegate;
		NSApp.mainMenu = mainMenu(delegate);
		[NSApp run];
	}
}

void srtAppStop(void) {
	dispatch_async(dispatch_get_main_queue(), ^{ stopRunLoop(); });
}

// srtAlert asks in a dialog of its own, also before the window exists (a second start, an error at the start).
// b2 and b3 may be NULL. The answer: 0 for b1, 1 for b2, 2 for b3.
int srtAlert(const char *msg, const char *info, const char *b1, const char *b2, const char *b3) {
	@autoreleasepool {
		[NSApplication sharedApplication];
		[NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
		[NSApp activateIgnoringOtherApps:YES];
		NSAlert *a = [[NSAlert alloc] init];
		a.messageText = [NSString stringWithUTF8String:msg];
		a.informativeText = [NSString stringWithUTF8String:info];
		[a addButtonWithTitle:[NSString stringWithUTF8String:b1]];
		if (b2) [a addButtonWithTitle:[NSString stringWithUTF8String:b2]];
		if (b3) [a addButtonWithTitle:[NSString stringWithUTF8String:b3]];
		NSModalResponse r = [a runModal];
		return (int)(r - NSAlertFirstButtonReturn);
	}
}

// srtActivate brings another running program to the front; 0 when it has no window of its own (headless, terminal).
int srtActivate(int pid) {
	@autoreleasepool {
		NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:pid];
		if (app == nil || app.activationPolicy != NSApplicationActivationPolicyRegular) return 0;
		return [app activateWithOptions:NSApplicationActivateAllWindows] ? 1 : 0;
	}
}
