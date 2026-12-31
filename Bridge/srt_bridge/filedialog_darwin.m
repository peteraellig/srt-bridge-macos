// File windows for filedialog_darwin.go, as sheets of the program's window: they do not stop its run loop, so the
// interface stays alive behind them. Called from any thread but the main one. The same in sender, receiver and SRT Bridge.

#import <Cocoa/Cocoa.h>
#import <UniformTypeIdentifiers/UniformTypeIdentifiers.h>

// ownWindow: the window of appshell_darwin.m, NULL when the interface runs in a browser. Main thread only.
static NSWindow *ownWindow(void) {
	if (!NSApp || !NSApp.running || !NSApp.delegate) return nil;
	for (NSWindow *w in NSApp.windows)
		if ((id)w.delegate == (id)NSApp.delegate) return w;
	return nil;
}

// sheet shows what begin opens on the main thread and waits for its answer; -1 = there is no window.
static int sheet(void (^begin)(NSWindow *w, void (^done)(int))) {
	if (!NSApp || !NSApp.running) return -1; // nobody would run the main queue
	__block int result = -1;
	dispatch_semaphore_t over = dispatch_semaphore_create(0);
	dispatch_async(dispatch_get_main_queue(), ^{
		NSWindow *w = ownWindow();
		if (!w) {
			dispatch_semaphore_signal(over);
			return;
		}
		[w makeKeyAndOrderFront:nil];
		[NSApp activateIgnoringOtherApps:YES];
		begin(w, ^(int r) {
			result = r;
			dispatch_semaphore_signal(over);
		});
	});
	dispatch_semaphore_wait(over, DISPATCH_TIME_FOREVER);
	return result;
}

int fvAskPath(int save, const char *title, const char *start, char *out, int size) {
	@autoreleasepool {
		NSString *t = @(title), *s = @(start);
		return sheet(^(NSWindow *w, void (^done)(int)) {
			NSSavePanel *p = save ? [NSSavePanel savePanel] : [NSOpenPanel openPanel];
			p.message = t;
			p.allowedContentTypes = @[UTTypeJSON];
			p.canCreateDirectories = YES;
			if (s.length) {
				NSString *dir = s.stringByDeletingLastPathComponent; // none: where the last file was
				if (dir.length) p.directoryURL = [NSURL fileURLWithPath:dir isDirectory:YES];
				if (save) p.nameFieldStringValue = s.lastPathComponent;
			}
			[p beginSheetModalForWindow:w completionHandler:^(NSModalResponse r) {
				[p orderOut:nil]; // a question may follow
				BOOL ok = r == NSModalResponseOK && p.URL && [p.URL.path getFileSystemRepresentation:out maxLength:size];
				done(ok ? 1 : 0);
			}];
		});
	}
}

int fvAskReplace(const char *title, const char *text) {
	@autoreleasepool {
		NSString *t = @(title), *s = @(text);
		return sheet(^(NSWindow *w, void (^done)(int)) {
			NSAlert *a = [[NSAlert alloc] init];
			a.messageText = t;
			a.informativeText = s;
			[a addButtonWithTitle:@"Cancel"];
			[a addButtonWithTitle:@"Replace"];
			[a beginSheetModalForWindow:w completionHandler:^(NSModalResponse r) { done(r == NSAlertSecondButtonReturn); }];
		});
	}
}
