package main

// While the bridge runs, the Mac does not fall asleep on its own (the display may): a sleeping bridge
// drops every signal. This holds in every mode, also when the bridge starts without a window at login.

/*
#cgo LDFLAGS: -framework IOKit -framework CoreFoundation
#include <IOKit/pwr_mgt/IOPMLib.h>

static IOPMAssertionID awakeID;

static int keepAwake(void) {
	return IOPMAssertionCreateWithName(kIOPMAssertionTypePreventUserIdleSystemSleep, kIOPMAssertionLevelOn,
		CFSTR("SRT Bridge forwards live video"), &awakeID) == kIOReturnSuccess;
}
*/
import "C"

import "log"

func keepAwake() {
	if C.keepAwake() == 0 {
		log.Print("could not keep the Mac awake: it may sleep when idle")
	}
}
