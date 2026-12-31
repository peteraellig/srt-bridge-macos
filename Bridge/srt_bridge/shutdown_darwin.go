package main

// Shut down this Mac from the interface, with a 20-second countdown: the bridge waits, then asks macOS to shut down (System Events,
// as the Apple menu does). Cancelling during the countdown stops it.

import (
	"errors"
	"log"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const shutdownDelay = 20 * time.Second

// runShutdown asks macOS to shut down; tests replace it so nothing is switched off.
var runShutdown = func() error {
	out, err := exec.Command("osascript", "-e", `tell application "System Events" to shut down`).CombinedOutput()
	if err != nil && len(out) > 0 {
		return errors.New(strings.TrimSpace(string(out)))
	}
	return err
}

var shutdownState struct {
	mu    sync.Mutex
	at    time.Time // when the Mac shuts down; zero = nothing asked for
	timer *time.Timer
}

// shutdownAt is the moment of a pending shutdown in unix seconds, 0 = none.
func shutdownAt() int64 {
	shutdownState.mu.Lock()
	defer shutdownState.mu.Unlock()
	if shutdownState.at.IsZero() || time.Now().After(shutdownState.at.Add(time.Minute)) {
		return 0
	}
	return shutdownState.at.Unix()
}

func requestShutdown() error {
	shutdownState.mu.Lock()
	defer shutdownState.mu.Unlock()
	if shutdownState.timer != nil {
		shutdownState.timer.Stop()
	}
	shutdownState.at = time.Now().Add(shutdownDelay)
	shutdownState.timer = time.AfterFunc(shutdownDelay, func() {
		if err := runShutdown(); err != nil {
			log.Printf("macOS refused the shutdown: %v", err)
		}
	})
	return nil
}

func cancelShutdown() error {
	shutdownState.mu.Lock()
	defer shutdownState.mu.Unlock()
	pending := shutdownState.timer != nil && shutdownState.timer.Stop()
	shutdownState.timer, shutdownState.at = nil, time.Time{}
	if !pending {
		return errors.New("no shutdown to cancel")
	}
	return nil
}
