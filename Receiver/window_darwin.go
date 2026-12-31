package main

// Started as "fastvideo SRT receiver.app" (Finder, Dock, Launchpad), the interface opens in its own window
// (appshell_darwin.m, WKWebView, the counterpart of WebView2): closing it ends the receiver and asks first while
// tiles are active, as on Windows. Started as the plain program in a terminal, the interface opens in the default
// browser and the receiver runs until Ctrl+C. Both end on SIGTERM as well. Pattern taken from SRT Bridge.

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework WebKit -framework UniformTypeIdentifiers
#include <stdlib.h>
void fvAppRun(const char *url, const char *title);
void fvAppStop(void);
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

// fromTerminal: started in a terminal (messages go there) rather than from the Finder.
func fromTerminal() bool {
	st, err := os.Stderr.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// inAppBundle: this program is <name>.app/Contents/MacOS/fastvideo-receiver.
func inAppBundle() bool { return strings.HasSuffix(exeDir(), ".app/Contents/MacOS") }

func showError(msg string) {
	fmt.Fprintln(os.Stderr, "fastvideo SRT receiver: "+msg)
	if fromTerminal() {
		return
	}
	esc := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(msg)
	exec.Command("osascript", "-e", `display alert "fastvideo SRT receiver" message "`+esc+`" as critical`).Run()
}

var windowEngine atomic.Pointer[Engine]

//export fvGoActiveCount
func fvGoActiveCount() C.int {
	if e := windowEngine.Load(); e != nil {
		return C.int(e.activeCount())
	}
	return 0
}

//export fvGoEndReceiver
func fvGoEndReceiver() {
	if e := windowEngine.Load(); e != nil {
		log.Printf("quit: ending with %d active tile(s)", e.activeCount())
		endReceiver(e)
	}
}

// runWindow shows the interface and returns when the receiver is asked to end (window closed, Quit, Ctrl+C,
// SIGTERM); main then stops every tile.
func runWindow(url string, e *Engine) {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	if inAppBundle() {
		windowEngine.Store(e)
		go func() {
			s := <-stop
			log.Printf("%v: ending", s)
			C.fvAppStop()
		}()
		curl, ctitle := C.CString(url), C.CString("fastvideo SRT receiver "+version)
		defer C.free(unsafe.Pointer(curl))
		defer C.free(unsafe.Pointer(ctitle))
		C.fvAppRun(curl, ctitle) // returns once the window closed or a signal came
		return
	}
	if err := exec.Command("open", url).Run(); err != nil {
		log.Printf("the browser could not be opened: %v", err)
	}
	if fromTerminal() {
		fmt.Fprintf(os.Stderr, "fastvideo SRT receiver %s: interface on %s\nCtrl+C ends the receiver.\n", version, url)
	}
	s := <-stop
	log.Printf("%v: ending with %d active tile(s)", s, e.activeCount())
}
