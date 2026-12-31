package main

// macOS puts programs whose window is hidden or in the background to sleep (App Nap) and lowers their timers:
// the same harm as Windows power throttling (powerthrottle_windows.go). An activity of the kind "user initiated,
// latency critical" keeps the receiver awake for its whole run. The media processes raise their picture threads
// themselves (media/platform.h).

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation
#import <Foundation/Foundation.h>
static id activity;
static void appNapOff(void) {
	activity = [[NSProcessInfo processInfo] beginActivityWithOptions:
		NSActivityUserInitiated | NSActivityLatencyCritical | NSActivityIdleSystemSleepDisabled
		reason:@"receiving and playing out live video"];
}
*/
import "C"

import "log"

func noPowerThrottling() {
	C.appNapOff()
	log.Printf("App Nap off")
}
