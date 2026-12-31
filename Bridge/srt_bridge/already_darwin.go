package main

// A second start while SRT Bridge already runs on this Mac: macOS starts the app
// only once, but the development copy, a copy in another folder or one started
// at login without a window are other programs to it. Before, the second one
// found the port of the interface taken and ended without a word (the Dock icon
// only bounced). Now it shows the running one, or ends it and starts in its place.

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// runningBridge: what answers on the address of the interface, if it is an SRT Bridge.
type runningBridge struct {
	Version string
	PID     int
	Path    string
}

func findRunningBridge(addr string) (*runningBridge, bool) {
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	resp, err := client.Get("http://" + addr + "/api/state")
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	var st struct {
		Version string            `json:"version"`
		Places  []json.RawMessage `json:"places"`
	}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != 200 || json.Unmarshal(data, &st) != nil || st.Version == "" || st.Places == nil {
		return nil, false
	}
	rb := &runningBridge{Version: st.Version}
	rb.PID, rb.Path = listenerOf(addr)
	return rb, true
}

// listenerOf: the process that listens on the TCP port of addr, and its program.
func listenerOf(addr string) (int, string) {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 0, ""
	}
	out, err := exec.Command("lsof", "-nP", "-t", "-iTCP:"+port, "-sTCP:LISTEN").Output()
	if err != nil {
		return 0, ""
	}
	pid, err := strconv.Atoi(strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0]))
	if err != nil || pid <= 0 {
		return 0, ""
	}
	// The program file itself (txt), with its full path; ps names it as it was started ("./srt-bridge").
	if out, err := exec.Command("lsof", "-a", "-p", strconv.Itoa(pid), "-d", "txt", "-Fn").Output(); err == nil {
		for _, l := range strings.Split(string(out), "\n") {
			if strings.HasPrefix(l, "n/") && !strings.Contains(l, ".dylib") && !strings.HasPrefix(l, "n/usr/lib/") && !strings.HasPrefix(l, "n/System/") {
				return pid, l[1:]
			}
		}
	}
	path, _ := exec.Command("ps", "-o", "comm=", "-p", strconv.Itoa(pid)).Output()
	return pid, strings.TrimSpace(string(path))
}

// webTaken handles a taken port of the interface. It returns the listener when
// the running bridge was ended and this one may start; otherwise it exits.
func webTaken(addr string, listenErr error) net.Listener {
	rb, isBridge := findRunningBridge(addr)
	if !isBridge {
		who := ""
		if pid, path := listenerOf(addr); pid > 0 {
			who = fmt.Sprintf("\nIt is used by %s (process %d).", path, pid)
		}
		fatal(fmt.Sprintf("The interface could not be opened on %s.\nAnother program uses this address.%s\nChange \"webAddr\" in %s, or end that program.\n\n%v", addr, who, configFile, listenErr))
	}
	url := "http://" + addr + "/"
	from := ""
	if rb.Path != "" {
		from = "\nStarted from: " + rb.Path
	}
	if fromTerminal() {
		fmt.Fprintf(os.Stderr, "SRT Bridge %s already runs on this Mac (interface %s).%s\nEnd it first (Quit bridge in its interface).\n", rb.Version, url, from)
		os.Exit(1)
	}
	log.Printf("second start: SRT Bridge %s already runs (pid %d, %s)", rb.Version, rb.PID, rb.Path)
	switch alert("SRT Bridge already runs on this Mac",
		fmt.Sprintf("Version %s, interface on %s.%s\n\nOnly one SRT Bridge can run at a time: they would share the same ports.", rb.Version, url, from),
		"Show it", "End it and start this one", "Cancel") {
	case 0:
		if rb.PID == 0 || !bringToFront(rb.PID) {
			exec.Command("open", url).Run() // it runs without a window: its interface in the browser
		}
		os.Exit(0)
	case 1:
		if err := askToQuit(addr); err != nil {
			fatal("The running SRT Bridge did not end:\n" + err.Error())
		}
		for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(250 * time.Millisecond) {
			if ln, err := listenWeb(addr); err == nil {
				log.Printf("the running SRT Bridge ended; this one starts")
				return ln
			}
		}
		fatal(fmt.Sprintf("The running SRT Bridge did not free %s within 15 seconds.", addr))
	}
	os.Exit(0)
	return nil
}

// askToQuit ends the running bridge as its button «Quit bridge» does.
func askToQuit(addr string) error {
	req, _ := http.NewRequest("POST", "http://"+addr+"/api/quit", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("it answered %s", resp.Status)
	}
	return nil
}
