package main

// Quit from the interface: the button «Quit bridge» ends SRT Bridge the same
// way as closing its window or Quit (macOS app): every connection is
// closed and the ports are free again.

import (
	"os"
	"time"
)

// quitHook ends the bridge as the platform's window does (set by runWindow);
// nil = end here and exit (headless, or no window that could do it).
var quitHook func()

// requestQuit ends the bridge shortly after the answer has gone out.
func requestQuit() {
	go func() {
		time.Sleep(300 * time.Millisecond)
		if quitHook != nil {
			quitHook()
			return
		}
		endBridge()
		os.Exit(0)
	}()
}
