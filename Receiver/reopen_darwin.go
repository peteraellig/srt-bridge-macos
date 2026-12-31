package main

// The program window, and starting its browser afresh while the program goes on (as reopen_windows.go: for weeks of
// operation, by hand or every day at a set time). Picture and sound do not run in the window, so nothing is interrupted.
// The time is kept in window.json next to config.json: it belongs to this Mac, not to a production.
// On the Mac the window itself stays, with its size, place and order; the browser in it is replaced and its processes
// end (pwReopen in appshell_darwin.m). This file is the same in the receiver, the sender and SRT Bridge.

/*
int pwState(void);
void pwReopen(void);
*/
import "C"

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var (
	errNoWindow         = errors.New("this program runs without a window")
	errWindowBusy       = errors.New("another window of the program is open: close it first")
	errReopenRunning    = errors.New("the window is being opened again already")
	errReopenTimeFormat = errors.New("the time must be HH:MM")
)

// bits of pwState
const (
	windowOpen    = 1
	windowBusy    = 2 // a file window or a question of the program is open
	windowWorking = 4 // in front, and mouse or keyboard were used in the last minute
	windowRunning = 8 // is being opened again
)

type reopenConfig struct {
	Daily bool   `json:"daily"`
	Time  string `json:"time"` // HH:MM, local time
}

type windowReopen struct {
	mu   sync.Mutex
	path string
	cfg  reopenConfig
	last time.Time // up to here the daily time is done
}

var reopen = &windowReopen{cfg: reopenConfig{Time: "00:00"}}

// start reads the setting and looks after the daily time.
func (w *windowReopen) start(dir string) {
	w.mu.Lock()
	w.path, w.last = filepath.Join(dir, "window.json"), time.Now()
	if b, err := os.ReadFile(w.path); err == nil {
		var c reopenConfig
		if err := json.Unmarshal(b, &c); err != nil {
			log.Printf("window.json cannot be read, the window is not opened again daily: %v", err)
		} else if _, err := time.Parse("15:04", c.Time); err == nil {
			w.cfg = c
		}
	}
	w.mu.Unlock()
	go func() {
		for range time.Tick(10 * time.Second) {
			w.check(time.Now())
		}
	}()
}

// reopenDue: is there a daily time in (last, now]?
func reopenDue(c reopenConfig, last, now time.Time) bool {
	t, err := time.Parse("15:04", c.Time)
	if !c.Daily || err != nil {
		return false
	}
	for _, day := range []int{0, -1} { // yesterday too: the time was just before midnight and somebody was working
		at := time.Date(now.Year(), now.Month(), now.Day()+day, t.Hour(), t.Minute(), 0, 0, now.Location())
		if at.After(last) && !at.After(now) {
			return true
		}
	}
	return false
}

func (w *windowReopen) check(now time.Time) {
	w.mu.Lock()
	due := reopenDue(w.cfg, w.last, now)
	w.mu.Unlock()
	if !due {
		return
	}
	if s := C.pwState(); s&windowOpen == 0 || s&windowWorking != 0 {
		return // somebody works in the window: it is tried again every 10 s
	}
	if err := w.request("daily time"); err == nil {
		w.done(now)
	}
}

func (w *windowReopen) done(now time.Time) { w.mu.Lock(); w.last = now; w.mu.Unlock() }

// request replaces the browser in the window.
func (w *windowReopen) request(why string) error {
	switch s := C.pwState(); {
	case s&windowRunning != 0:
		return errReopenRunning
	case s&windowOpen == 0:
		return errNoWindow
	case s&windowBusy != 0:
		return errWindowBusy
	}
	log.Printf("window closes and opens again (%s), the program goes on", why)
	C.pwReopen()
	return nil
}

//export pwGoReopened
func pwGoReopened(ms C.int) { log.Printf("window open again after %d ms", int(ms)) }

//export pwGoCrashed
func pwGoCrashed() {
	log.Print("the browser in the window has ended by itself: the interface is loaded again")
}

func (w *windowReopen) set(c reopenConfig) error {
	if _, err := time.Parse("15:04", c.Time); err != nil || len(c.Time) != 5 {
		return errReopenTimeFormat
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	w.mu.Lock()
	defer w.mu.Unlock()
	tmp := w.path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, w.path); err != nil {
		return err
	}
	w.cfg, w.last = c, time.Now() // a time that is over for today counts from tomorrow
	return nil
}

func (w *windowReopen) handlers(mux *http.ServeMux, answer func(http.ResponseWriter, *http.Request, error)) {
	mux.HandleFunc("GET /api/window", func(rw http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		c := w.cfg
		w.mu.Unlock()
		writeJSON(rw, map[string]any{"daily": c.Daily, "time": c.Time, "open": C.pwState()&windowOpen != 0})
	})
	mux.HandleFunc("PUT /api/window", sameOrigin(func(rw http.ResponseWriter, r *http.Request) {
		var c reopenConfig
		if readBody(rw, r, &c) {
			answer(rw, r, w.set(c))
		}
	}))
	mux.HandleFunc("POST /api/window/reopen", sameOrigin(func(rw http.ResponseWriter, r *http.Request) {
		answer(rw, r, w.request("by hand"))
	}))
}
