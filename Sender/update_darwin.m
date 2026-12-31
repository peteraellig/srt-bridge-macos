// The question before an update and the end of the program for it (update_darwin.go).
// This file is the same in the receiver, the sender and SRT Bridge.

#import <Cocoa/Cocoa.h>

int pwLeaving; // the user has agreed already: applicationShouldTerminate does not ask again

@interface PWUpdateAsk : NSObject
@property NSString *title, *info;
@property int answer;
- (void)ask;
@end

@implementation PWUpdateAsk
- (void)ask {
	[NSApp activateIgnoringOtherApps:YES];
	NSAlert *a = [[NSAlert alloc] init];
	a.messageText = self.title;
	a.informativeText = self.info;
	[a addButtonWithTitle:@"Later"];
	[a addButtonWithTitle:@"Quit and install"];
	self.answer = [a runModal] == NSAlertSecondButtonReturn;
}
@end

// Called on a thread of Go. Not as a block of the main queue: that would stand still while the question is open.
int pwAskInstall(const char *title, const char *info) {
	@autoreleasepool {
		PWUpdateAsk *q = [[PWUpdateAsk alloc] init];
		q.title = [NSString stringWithUTF8String:title];
		q.info = [NSString stringWithUTF8String:info];
		[q performSelectorOnMainThread:@selector(ask) withObject:nil waitUntilDone:YES];
		return q.answer;
	}
}

void pwLeave(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		pwLeaving = 1;
		[NSApp terminate:nil];
	});
}
