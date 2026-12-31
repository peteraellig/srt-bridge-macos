package main

// The window on macOS (appshell_darwin.m, WKWebView), as the bridge has it:
// closing it stops all outputs and ends the program. Started by
// the bridge (-headless), the program has no window. SIGTERM, SIGINT and
// SIGHUP stop the outputs cleanly as well.

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#include <stdlib.h>
void outAppRun(const char *url, const char *title);
void outAppStop(void);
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

func fromTerminal() bool {
	st, err := os.Stderr.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

func showError(msg string) {
	fmt.Fprintln(os.Stderr, "SRT Bridge Output: "+msg)
	if fromTerminal() {
		return
	}
	esc := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(msg)
	exec.Command("osascript", "-e", `display alert "SRT Bridge Output" message "`+esc+`" as critical`).Run()
}

var windowApp atomic.Pointer[App]

//export outGoRunning
func outGoRunning() C.int {
	if a := windowApp.Load(); a != nil {
		return C.int(a.running())
	}
	return 0
}

//export outGoEnd
func outGoEnd() {
	if a := windowApp.Load(); a != nil {
		a.stopOutputs()
		log.Print("window closed: ended")
	}
}

// runWindow shows the interface and returns when the program is to end.
func runWindow(url string, app *App) {
	windowApp.Store(app)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		s := <-stop
		log.Printf("%v: ending", s)
		app.stopOutputs()
		C.outAppStop()
	}()
	curl, ctitle := C.CString(url), C.CString("SRT Bridge Output "+version)
	defer C.free(unsafe.Pointer(curl))
	defer C.free(unsafe.Pointer(ctitle))
	C.outAppRun(curl, ctitle)
}
