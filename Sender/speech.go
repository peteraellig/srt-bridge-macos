package main

// Announcement of the test chart (macOS: speech_darwin.go): Piper (piper.exe with the English voice en_US-lessac-high, folder "piper" next to
// the program) turns the tile's text into a WAV file once; the file is kept in the local data folder (speech),
// named after the voice and the text, so the same text is never rendered twice. The media process plays the file
// before the tone. Piper needs about 4 s (mostly loading the voice), so only one runs at a time.

import (
	"crypto/sha256"
	"encoding/hex"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const speechVoice = "en_US-lessac-high"

var (
	speechRender sync.Mutex // one piper.exe at a time
	speechMu     sync.Mutex // guards speechBusy
	speechBusy   = map[string]bool{}
)

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func speechDir() string {
	return filepath.Join(localDataDir(), "speech")
}

func speechPath(text string) string {
	sum := sha256.Sum256([]byte(speechVoice + "\x00" + text))
	return filepath.Join(speechDir(), hex.EncodeToString(sum[:12])+".wav")
}

// cachedSpeech is the WAV file of this text, or "" if it was not rendered yet.
func cachedSpeech(text string) string {
	if p := speechPath(text); fileExists(p) {
		return p
	}
	return ""
}

// renderSpeech makes the WAV file of this text (if it is not there yet) and returns its path.
func renderSpeech(text string) (string, error) {
	speechRender.Lock()
	defer speechRender.Unlock()
	out := speechPath(text)
	if fileExists(out) {
		return out, nil
	}
	if err := os.MkdirAll(speechDir(), 0o700); err != nil {
		return "", err
	}
	tmp := out + ".part"
	os.Remove(tmp)
	t0 := time.Now()
	if err := synthesize(text, tmp); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, out); err != nil {
		return "", err
	}
	log.Printf("announcement rendered in %s: %q", time.Since(t0).Round(100*time.Millisecond), text)
	return out, nil
}

// speakLater renders the announcement in the background and then brings the tiles in line again (called with e.mu held).
func (e *Engine) speakLater(text string) {
	speechMu.Lock()
	if speechBusy[text] || e.speechErr != "" { // after a failure: again only when the text or the switch is changed

		speechMu.Unlock()
		return
	}
	speechBusy[text] = true
	speechMu.Unlock()
	go func() {
		_, err := renderSpeech(text)
		speechMu.Lock()
		delete(speechBusy, text)
		speechMu.Unlock()
		e.setSpeechErr(err)
		if err == nil {
			e.mu.Lock()
			e.applyLocked()
			e.mu.Unlock()
		}
	}()
}

func (e *Engine) setSpeechErr(err error) {
	speechMu.Lock()
	defer speechMu.Unlock()
	if err != nil {
		log.Printf("announcement: %v", err)
		e.speechErr = err.Error()
	} else {
		e.speechErr = ""
	}
}

func (e *Engine) speechError() string {
	speechMu.Lock()
	defer speechMu.Unlock()
	return e.speechErr
}

func (e *Engine) speechOff() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg.ChartNoSpeech
}
