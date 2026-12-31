package main

// Started as SRT Bridge.app (Finder, Dock, Launchpad), the interface opens in
// its own window (appshell_darwin.m, WKWebView): closing it ends the bridge.
// Started as the plain program in a terminal, the interface opens
// in the default browser and the bridge runs until Ctrl+C. Both end on SIGTERM
// (kill, launchd) and on «Quit bridge» in the interface as well.

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#include <stdlib.h>
void srtAppRun(const char *url, const char *title);
void srtAppStop(void);
int srtAlert(const char *msg, const char *info, const char *b1, const char *b2, const char *b3);
int srtActivate(int pid);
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

// fromTerminal: started in a terminal (messages go there) rather than from Finder.
func fromTerminal() bool {
	st, err := os.Stderr.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// inAppBundle: this program is SRT Bridge.app/Contents/MacOS/srt-bridge.
func inAppBundle() bool {
	return strings.HasSuffix(exeDir(), ".app/Contents/MacOS")
}

// showError tells why the bridge cannot start: in the terminal, or in a dialog of
// its own (an osascript alert could stay hidden: the Dock icon only bounced).
func showError(msg string) {
	fmt.Fprintln(os.Stderr, "SRT Bridge: "+msg)
	if fromTerminal() {
		return
	}
	head, info, _ := strings.Cut(msg, "\n")
	alert("SRT Bridge: "+head, strings.TrimSpace(info), "OK")
}

// alert asks with up to three buttons; the answer is the number of the button, from 0.
func alert(msg, info string, buttons ...string) int {
	cs := func(s string) *C.char {
		if s == "" {
			return nil
		}
		return C.CString(s)
	}
	b := append(buttons, "", "")
	m, i, b1, b2, b3 := cs(msg), cs(info), cs(b[0]), cs(b[1]), cs(b[2])
	if i == nil {
		i = C.CString("")
	}
	for _, p := range []*C.char{m, i, b1, b2, b3} {
		if p != nil {
			defer C.free(unsafe.Pointer(p))
		}
	}
	return int(C.srtAlert(m, i, b1, b2, b3))
}

// bringToFront shows the window of another running program; false when it has none.
func bringToFront(pid int) bool { return C.srtActivate(C.int(pid)) == 1 }

var windowHub atomic.Pointer[Hub]

//export srtGoConnCount
func srtGoConnCount() C.int {
	if h := windowHub.Load(); h != nil {
		return C.int(h.connCount())
	}
	return 0
}

//export srtGoEndBridge
func srtGoEndBridge() {
	log.Printf("quit: ending with %d active connection(s)", srtGoConnCount())
	endBridge()
}

// runWindow opens the interface in the browser and returns when the bridge is
// asked to end (Quit in the app, Ctrl+C, SIGTERM).
func runWindow(url string, hub *Hub) {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	if inAppBundle() {
		windowHub.Store(hub)
		quitHook = func() { log.Print("quit in the interface: ending"); C.srtAppStop() }
		go func() {
			s := <-stop
			log.Printf("%v: ending", s)
			C.srtAppStop()
		}()
		curl, ctitle := C.CString(url), C.CString("SRT Bridge "+version)
		defer C.free(unsafe.Pointer(curl))
		defer C.free(unsafe.Pointer(ctitle))
		C.srtAppRun(curl, ctitle) // returns after a signal; Quit exits from srtGoEndBridge
		return
	}
	quitHook = func() { stop <- os.Interrupt }
	if err := exec.Command("open", url).Run(); err != nil {
		log.Printf("the browser could not be opened: %v", err)
	}
	if fromTerminal() {
		fmt.Fprintf(os.Stderr, "SRT Bridge %s: interface on %s\nCtrl+C ends SRT Bridge.\n", version, url)
	}
	s := <-stop
	if n := hub.connCount(); n > 0 {
		log.Printf("%v: ending with %d active connection(s)", s, n)
	} else {
		log.Printf("%v: ending", s)
	}
}
