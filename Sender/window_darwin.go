package main

// Started as the app (Finder, Dock, Launchpad), the interface opens in its own window (appshell_darwin.m,
// WKWebView): closing it ends the sender, as on Windows, and asks first while tiles are sending. Started as the
// plain program in a terminal, the interface opens in the default browser and the sender runs until Ctrl+C.
// Both end on SIGTERM as well.

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework WebKit -framework UniformTypeIdentifiers
#include <stdlib.h>
void fvsAppRun(const char *url, const char *title);
void fvsAppStop(void);
void fvsNoAppNap(void);
*/
import "C"

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// Cocoa needs the main thread: main (and so runWindow) stays on it.
func init() { runtime.LockOSThread() }

// noPowerThrottling: the counterpart of the Windows EcoQoS switch. App Nap would slow the sender down while its window
// is hidden behind the production software; the media processes set their own thread priority (media/platform.h).
func noPowerThrottling() {
	C.fvsNoAppNap()
	log.Printf("App Nap off")
}

func fromTerminal() bool {
	st, err := os.Stderr.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

func inAppBundle() bool { return strings.HasSuffix(exeDir(), ".app/Contents/MacOS") }

func showError(msg string) {
	fmt.Fprintln(os.Stderr, "fastvideo SRT sender: "+msg)
	if fromTerminal() {
		return
	}
	esc := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(msg)
	exec.Command("osascript", "-e", `display alert "fastvideo SRT sender" message "`+esc+`" as critical`).Run()
}

var windowEngine atomic.Pointer[Engine]

//export fvsGoActiveCount
func fvsGoActiveCount() C.int {
	if e := windowEngine.Load(); e != nil {
		return C.int(e.activeCount())
	}
	return 0
}

// runWindow shows the interface and returns when the sender is to end (window closed, Quit, Ctrl+C, SIGTERM).
func runWindow(url string, e *Engine) {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	if inAppBundle() || os.Getenv("FVS_WINDOW") == "1" {
		windowEngine.Store(e)
		go func() {
			s := <-stop
			log.Printf("%v: ending", s)
			C.fvsAppStop()
		}()
		curl, ctitle := C.CString(url), C.CString("fastvideo SRT sender "+version)
		defer C.free(unsafe.Pointer(curl))
		defer C.free(unsafe.Pointer(ctitle))
		C.fvsAppRun(curl, ctitle) // returns when the window is closed or the app quits
		return
	}
	if err := exec.Command("open", url).Run(); err != nil {
		log.Printf("the browser could not be opened: %v", err)
	}
	if fromTerminal() {
		fmt.Fprintf(os.Stderr, "fastvideo SRT sender %s: interface on %s\nCtrl+C ends the sender.\n", version, url)
	}
	s := <-stop
	log.Printf("%v: ending with %d active connection(s)", s, e.activeCount())
}
