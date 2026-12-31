package main

// A newer version is announced by a small file on fastvideo.ch (srt-version.json, written when a setup is built and
// uploaded by hand after the setup is on GitHub). The program looks shortly after its start and then once a day, in the
// background; without internet nothing happens. It asks only at the start and can be told not to; the note on the main
// page stays until the update is installed. Nothing is loaded or installed without a click on the Mac itself (1.0.16).
// The setting is in update.json next to config.json. As update_windows.go; what differs: the program loads the disk
// image, checks its sum and Apple's signature of the author, asks, opens it in the Finder and ends. The user drags the
// app to Applications as always (update_darwin.m has the question and the end of the program).
// This file is the same in the receiver, the sender and SRT Bridge.

/*
#include <stdlib.h>
int pwState(void);
int pwAskInstall(const char *title, const char *info);
void pwLeave(void);
*/
import "C"

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"
)

// Variables only so that a test copy can be built with other addresses (-ldflags -X).
var (
	updateFile      = "https://fastvideo.ch/srt-version.json"
	updateDownloads = "https://github.com/peteraellig/" // a disk image from anywhere else is not taken
	updateTeam      = "3L82Q6C887"                      // Apple's Team ID of the author: only what this team signed
)

var (
	errUpdateRunning    = errors.New("the update is running already")
	errUpdateNone       = errors.New("there is no newer version")
	errUpdateHere       = errors.New("an update can only be installed in the window of the program on that Mac")
	errUpdateRefused    = errors.New("not installed: the program goes on as before")
	errUpdateDamaged    = errors.New("the downloaded file is not the published one, it was deleted")
	errUpdateUnsigned   = errors.New("the downloaded file does not have the signature of the author, it was deleted")
	updateVersionFormat = regexp.MustCompile(`^\d{1,5}(\.\d{1,5}){1,4}$`)
)

// updateRelease is one entry of srt-version.json: programs -> bridge/sender/receiver -> windows/macos.
type updateRelease struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
	Notes   string `json:"notes"` // page with the changes
}

type updateConfig struct {
	Ask bool `json:"ask"` // ask at the program start
}

type updateStatus struct {
	Mac       bool   `json:"mac"` // the page words it for macOS
	Current   string `json:"current"`
	Checked   bool   `json:"checked"` // the file was read in this run
	Available bool   `json:"available"`
	Version   string `json:"version,omitempty"`
	Size      int64  `json:"size,omitempty"`
	Notes     string `json:"notes,omitempty"`
	Ask       bool   `json:"ask"`
	Show      bool   `json:"show"`    // put the question now: at the start, once
	Install   bool   `json:"install"` // this page may install: the Mac itself, program with a window
	Active    int    `json:"active"`  // running connections an update would stop
	Phase     string `json:"phase"`   // "", "download", "confirm" (the program asks), "leaving"
	Percent   int    `json:"percent"`
	Error     string `json:"error,omitempty"`
}

type updater struct {
	mu      sync.Mutex
	program string
	path    string
	active  func() int
	client  *http.Client
	cfg     updateConfig
	checked bool
	release *updateRelease // newer than this program
	show    bool
	phase   string
	loaded  int64
	err     string
	cancel  context.CancelFunc
}

var updates = &updater{cfg: updateConfig{Ask: true}}

// newer: is version a higher than b? Numbers are compared, not letters: 1.0.10 is newer than 1.0.9.
func newerVersion(a, b string) bool {
	if !updateVersionFormat.MatchString(a) || !updateVersionFormat.MatchString(b) {
		return false
	}
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < max(len(x), len(y)); i++ {
		var n, m int
		if i < len(x) {
			n, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			m, _ = strconv.Atoi(y[i])
		}
		if n != m {
			return n > m
		}
	}
	return false
}

// parseUpdate takes the entry of this program out of the file. An entry that is not complete counts as an error.
func parseUpdate(b []byte, program string) (*updateRelease, error) {
	var f struct {
		Programs map[string]map[string]updateRelease `json:"programs"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	r, ok := f.Programs[program]["macos"]
	if !ok {
		return nil, nil
	}
	sum, err := hex.DecodeString(r.SHA256)
	if !updateVersionFormat.MatchString(r.Version) || err != nil || len(sum) != sha256.Size || r.Size < 1 || r.Size > 1<<30 ||
		!strings.HasPrefix(r.URL, updateDownloads) || (r.Notes != "" && !strings.HasPrefix(r.Notes, updateDownloads)) {
		return nil, errors.New("the entry of this program is not valid")
	}
	r.SHA256 = strings.ToLower(r.SHA256)
	return &r, nil
}

func (u *updater) start(dir, program string, active func() int) {
	u.mu.Lock()
	u.program, u.path, u.active = program, filepath.Join(dir, "update.json"), active
	u.client = &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 5 || (r.URL.Scheme != "https" && via[0].URL.Scheme == "https") {
			return errors.New("redirect not followed")
		}
		return nil
	}}
	if b, err := os.ReadFile(u.path); err == nil {
		var c updateConfig
		if err := json.Unmarshal(b, &c); err != nil {
			log.Printf("update.json cannot be read: %v", err)
		} else {
			u.cfg = c
		}
	}
	u.mu.Unlock()
	go func() {
		os.RemoveAll(u.folder()) // the disk image of the last update (one still open in the Finder stays usable)
		time.Sleep(5 * time.Second)
		for first := true; ; first = false {
			wait := 24 * time.Hour
			if err := u.check(first); err != nil {
				if first {
					log.Printf("no answer about new versions: %v", err)
				}
				wait = time.Hour
			}
			time.Sleep(wait)
		}
	}()
}

func (u *updater) folder() string {
	dir, err := os.UserCacheDir() // ~/Library/Caches
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "fastvideo-update", u.program)
}

func (u *updater) get(ctx context.Context, method, url string) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", "fastvideo-update")
	r.Header.Set("Cache-Control", "no-cache")
	res, err := u.client.Do(r)
	if err == nil && res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("%s: %s", r.URL.Host, res.Status)
	}
	return res, err
}

// check reads the file. atStart: only then the question may come.
func (u *updater) check(atStart bool) error {
	ctx, stop := context.WithTimeout(context.Background(), 15*time.Second)
	defer stop()
	res, err := u.get(ctx, "GET", updateFile)
	if err != nil {
		return err
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	res.Body.Close()
	if err != nil {
		return err
	}
	r, err := parseUpdate(b, u.program)
	if err != nil {
		return err
	}
	if r != nil && !newerVersion(r.Version, version) {
		r = nil
	}
	if r != nil { // the file may be online before the disk image is: then it is no update yet
		if res, err = u.get(ctx, "HEAD", r.URL); err != nil {
			return fmt.Errorf("version %s is announced but cannot be loaded: %w", r.Version, err)
		}
		res.Body.Close()
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.checked = true
	if u.phase != "" {
		return nil // an update is running with the entry read before
	}
	if r != nil && (u.release == nil || u.release.Version != r.Version) {
		log.Printf("version %s is available", r.Version)
	}
	u.release = r
	u.show = atStart && r != nil && u.cfg.Ask
	return nil
}

func (u *updater) set(c updateConfig) error {
	b, _ := json.MarshalIndent(c, "", "  ")
	u.mu.Lock()
	defer u.mu.Unlock()
	tmp := u.path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, u.path); err != nil {
		return err
	}
	u.cfg = c
	return nil
}

// atThisPC: the page runs on the Mac of the program, not over the remote access of the bridge (HTTPS) or the network.
func atThisPC(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	return err == nil && ip != nil && ip.IsLoopback() && r.TLS == nil
}

func (u *updater) status(here bool) updateStatus {
	u.mu.Lock()
	defer u.mu.Unlock()
	s := updateStatus{Mac: true, Current: version, Checked: u.checked, Ask: u.cfg.Ask, Phase: u.phase, Error: u.err}
	if r := u.release; r != nil {
		s.Available, s.Version, s.Size, s.Notes = true, r.Version, r.Size, r.Notes
		s.Install = here && C.pwState()&windowOpen != 0
		s.Show = here && u.show
		s.Percent = int(u.loaded * 100 / r.Size)
	}
	if u.active != nil {
		s.Active = u.active()
	}
	return s
}

// install loads the disk image, asks, opens it and ends the program. Until the user has agreed, everything goes on running.
func (u *updater) install() error {
	switch s := C.pwState(); {
	case s&windowRunning != 0:
		return errReopenRunning
	case s&windowOpen == 0:
		return errUpdateHere
	case s&windowBusy != 0:
		return errWindowBusy
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.phase != "" {
		return errUpdateRunning
	}
	if u.release == nil {
		return errUpdateNone
	}
	ctx, cancel := context.WithCancel(context.Background())
	u.phase, u.loaded, u.err, u.show, u.cancel = "download", 0, "", false, cancel
	go func() {
		defer cancel()
		err := u.run(ctx, *u.release)
		if err == nil {
			return
		}
		u.mu.Lock()
		u.phase, u.loaded, u.err = "", 0, err.Error()
		if ctx.Err() != nil {
			u.err = "" // stopped by hand
		}
		u.mu.Unlock()
		log.Printf("update not installed: %v", err)
		os.RemoveAll(u.folder())
	}()
	return nil
}

func (u *updater) run(ctx context.Context, r updateRelease) error {
	log.Printf("update to %s: loading %s", r.Version, r.URL)
	path, err := u.load(ctx, r)
	if err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	sum := sha256.New()
	_, err = io.Copy(sum, f)
	f.Close()
	if err != nil {
		return err
	}
	if hex.EncodeToString(sum.Sum(nil)) != r.SHA256 {
		return errUpdateDamaged
	}
	if err := signedByAuthor(path); err != nil {
		log.Printf("update: %v", err)
		return errUpdateUnsigned
	}
	markDownloaded(path)
	u.mu.Lock()
	if ctx.Err() != nil {
		u.mu.Unlock()
		return ctx.Err()
	}
	u.phase = "confirm"
	u.mu.Unlock()
	if !u.agreed(r) {
		return errUpdateRefused
	}
	// Mounted first, so a failure is known while the program still runs; then its window opens in the Finder.
	out, err := exec.Command("/usr/bin/hdiutil", "attach", "-noautoopen", path).Output()
	volume := volumeOf(string(out))
	if err != nil || volume == "" {
		return fmt.Errorf("the disk image could not be opened: %v", err)
	}
	if err := exec.Command("/usr/bin/open", volume).Run(); err != nil {
		return fmt.Errorf("the disk image could not be shown: %w", err)
	}
	log.Printf("version %s is open in the Finder (%s), the program ends for it", r.Version, volume)
	u.mu.Lock()
	u.phase = "leaving"
	u.mu.Unlock()
	time.Sleep(time.Second) // the page shows it
	C.pwLeave()
	return nil
}

// agreed puts the last question, in a dialog of macOS.
func (u *updater) agreed(r updateRelease) bool {
	info := "The program ends now and a Finder window opens. Drag the new version onto Applications there, choose Replace, and start it again. Your settings stay."
	if n := u.active(); n > 0 {
		info = fmt.Sprintf("%d connection(s) are active: all streams stop.\n\n", n) + info
	}
	title, text := C.CString("Install version "+r.Version+" now?"), C.CString(info)
	defer C.free(unsafe.Pointer(title))
	defer C.free(unsafe.Pointer(text))
	return C.pwAskInstall(title, text) == 1
}

// signedByAuthor: Apple's certificate chain, and the Team ID of the author.
func signedByAuthor(path string) error {
	want := `=anchor apple generic and certificate leaf[subject.OU] = "` + updateTeam + `"`
	if out, err := exec.Command("/usr/bin/codesign", "--verify", "--strict", "-R", want, path).CombinedOutput(); err != nil {
		return fmt.Errorf("signature: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// markDownloaded gives the file the mark a browser gives its downloads, so Gatekeeper treats the app the same way.
func markDownloaded(path string) {
	mark := fmt.Sprintf("0081;%x;fastvideo;", time.Now().Unix())
	if err := exec.Command("/usr/bin/xattr", "-w", "com.apple.quarantine", mark, path).Run(); err != nil {
		log.Printf("update: the download could not be marked: %v", err)
	}
}

// volumeOf finds the folder in the output of hdiutil attach (device, type, folder; separated by tabs).
func volumeOf(out string) string {
	for _, line := range strings.Split(out, "\n") {
		if i := strings.Index(line, "/Volumes/"); i >= 0 {
			return strings.TrimSpace(line[i:])
		}
	}
	return ""
}

func (u *updater) load(ctx context.Context, r updateRelease) (string, error) {
	dir := u.folder()
	os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "fastvideo-SRT-"+u.program+"-"+r.Version+"-macOS.dmg")
	res, err := u.get(ctx, "GET", r.URL)
	if err != nil {
		return "", fmt.Errorf("the new version could not be loaded: %w", err)
	}
	defer res.Body.Close()
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	// A download that stands still for a minute is given up.
	still := time.AfterFunc(time.Minute, func() { res.Body.Close() })
	defer still.Stop()
	n, err := io.Copy(f, io.LimitReader(readerFunc(func(b []byte) (int, error) {
		n, err := res.Body.Read(b)
		if n > 0 {
			still.Reset(time.Minute)
			u.mu.Lock()
			u.loaded = min(u.loaded+int64(n), r.Size)
			u.mu.Unlock()
		}
		return n, err
	}), r.Size+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", fmt.Errorf("the new version could not be loaded: %w", err)
	}
	if n != r.Size {
		return "", errUpdateDamaged
	}
	return path, nil
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(b []byte) (int, error) { return f(b) }

func (u *updater) handlers(mux *http.ServeMux) {
	reply := func(w http.ResponseWriter, r *http.Request, err error) {
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, u.status(atThisPC(r)))
	}
	mux.HandleFunc("GET /api/update", func(w http.ResponseWriter, r *http.Request) { reply(w, r, nil) })
	mux.HandleFunc("PUT /api/update", sameOrigin(func(w http.ResponseWriter, r *http.Request) {
		var c updateConfig
		if readBody(w, r, &c) {
			reply(w, r, u.set(c))
		}
	}))
	mux.HandleFunc("POST /api/update/{action}", sameOrigin(func(w http.ResponseWriter, r *http.Request) {
		if !atThisPC(r) {
			reply(w, r, errUpdateHere)
			return
		}
		switch r.PathValue("action") {
		case "asked": // the question is on the screen; a window opened again does not repeat it
			u.mu.Lock()
			u.show = false
			u.mu.Unlock()
			reply(w, r, nil)
		case "install":
			reply(w, r, u.install())
		case "cancel":
			u.mu.Lock()
			if u.phase == "download" {
				u.cancel()
			}
			u.mu.Unlock()
			reply(w, r, nil)
		default:
			http.NotFound(w, r)
		}
	}))
}
