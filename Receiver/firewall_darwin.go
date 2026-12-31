package main

// The macOS firewall (Application Firewall) does not open ports: it allows or blocks incoming connections per
// program. When it is off, every port is reachable; when it is on, this program must be allowed in it. The button
// in General setup allows it (macOS asks for an administrator password). Same logic as in SRT Bridge.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const socketfilterfw = "/usr/libexec/ApplicationFirewall/socketfilterfw"

func selfPath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return exe
}

func (e *Engine) firewallScript() string {
	return filepath.Join(filepath.Dir(e.cfgPath), "firewall-srt-listener.command")
}

// macFirewall: whether incoming calls reach this program, and the state in one word.
func macFirewall() (open bool, how string) {
	ask := func(args ...string) (string, error) {
		out, err := exec.Command(socketfilterfw, args...).CombinedOutput()
		return strings.ToLower(string(out)), err
	}
	text, err := ask("--getglobalstate")
	if err != nil {
		return false, "ask"
	}
	if strings.Contains(text, "disabled") || strings.Contains(text, "state = 0") {
		return true, "off" // the firewall is off: nothing blocks the ports
	}
	if text, _ := ask("--getblockall"); strings.Contains(text, "enabled") || strings.Contains(text, "blocking all") {
		return false, "blockall" // allowed programs do not help here
	}
	text, err = ask("--getappblocked", selfPath())
	switch {
	case err == nil && strings.Contains(text, "permitted"):
		return true, "allowed"
	case strings.Contains(text, "blocked"):
		return false, "blocked"
	}
	return false, "ask"
}

func (e *Engine) firewallState() FirewallState {
	e.mu.Lock()
	ports := e.listenPortsLocked()
	e.mu.Unlock()
	open, how := macFirewall()
	st := FirewallState{Ports: ports, Rule: open || how == "blocked", MacFw: how, Script: e.firewallScript(), Checked: time.Now().Unix()}
	if open {
		st.Allowed = joinPorts(ports) // the program is allowed: every port it listens on
	}
	st.Missing = len(ports) > 0 && !open
	return st
}

// openFirewall allows this program in the macOS firewall. macOS asks for an administrator password in its own
// dialog; the call waits for it. The same commands go into a script next to config.json, to run by hand.
func (e *Engine) openFirewall() error {
	e.mu.Lock()
	ports := e.listenPortsLocked()
	e.mu.Unlock()
	if len(ports) == 0 {
		return errors.New("the receiver is a caller; choose listener in SRT setup first")
	}
	exe := selfPath()
	if exe == "" {
		return errors.New("the path of this program is not known")
	}
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	sh := fmt.Sprintf("%s --add %s; %s --unblockapp %s", socketfilterfw, q(exe), socketfilterfw, q(exe))
	script := "#!/bin/sh\n# fastvideo SRT receiver: allows incoming SRT (UDP) for this program in the macOS firewall.\n" +
		"# Written by the program; the button in General setup does the same. Needs an administrator password.\n" +
		"sudo sh -c " + q(sh) + "\n"
	os.WriteFile(e.firewallScript(), []byte(script), 0o755)
	as := `do shell script "` + strings.ReplaceAll(strings.ReplaceAll(sh, `\`, `\\`), `"`, `\"`) + `" with administrator privileges`
	if out, err := exec.Command("osascript", "-e", as).CombinedOutput(); err != nil {
		if strings.Contains(string(out), "-128") {
			return errors.New("the macOS confirmation was cancelled")
		}
		return errors.New("macOS refused: " + strings.TrimSpace(string(out)))
	}
	return nil
}
