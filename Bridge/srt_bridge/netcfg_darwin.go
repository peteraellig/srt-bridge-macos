package main

// The macOS firewall (Application Firewall) does not open ports: it allows or
// blocks incoming connections per program. When it is off, every port is
// reachable; when it is on, this program must be allowed in it, and with the
// WHIP input on, srt-bridge-whip as well (it listens on its own port).

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

// firewallPrograms: the programs that take incoming connections: the bridge, and the WHIP input when it is on.
func firewallPrograms(whipExe string) []string {
	list := []string{selfPath()}
	if whipExe != "" {
		if real, err := filepath.EvalSymlinks(whipExe); err == nil {
			whipExe = real
		}
		list = append(list, whipExe)
	}
	return list
}

func firewallState(ports string, webPort, whipPort int, whipExe string) FirewallState {
	st := FirewallState{Ports: ports, WebPort: webPort, WhipPort: whipPort}
	open := func(how string) FirewallState {
		st.Rule, st.Match, st.UDPMatch, st.WebMatch, st.WhipMatch, st.MacFw = true, true, true, true, true, how
		return st
	}
	ask := func(args ...string) (string, error) {
		out, err := exec.Command(socketfilterfw, args...).CombinedOutput()
		return strings.ToLower(string(out)), err
	}
	text, err := ask("--getglobalstate")
	if err != nil {
		st.Detail = "macOS firewall: " + strings.TrimSpace(text+" "+err.Error())
		return st
	}
	if strings.Contains(text, "disabled") {
		return open("off") // the firewall is off: nothing blocks the ports
	}
	if text, _ := ask("--getblockall"); strings.Contains(text, "enabled") || strings.Contains(text, "blocking all") {
		st.MacFw = "blockall" // allowed programs do not help here
		return st
	}
	// Every program must be allowed; one that is blocked outweighs one that is not in the list yet.
	allowed, blocked := true, false
	for i, exe := range firewallPrograms(whipExe) {
		text, err := ask("--getappblocked", exe)
		ok := err == nil && strings.Contains(text, "permitted")
		if i == 1 {
			st.WhipMatch = ok
		}
		allowed = allowed && ok
		blocked = blocked || (!ok && strings.Contains(text, "blocked"))
	}
	switch {
	case allowed:
		return open("allowed")
	case blocked:
		st.Rule, st.MacFw = true, "blocked" // in the list, but blocked
	default:
		st.MacFw = "ask"
	}
	return st
}

// requestFirewallRule allows this program in the macOS firewall. macOS asks
// for an administrator password in its own dialog; the call waits for it.
func requestFirewallRule(ports string, webPort, whipPort int, whipExe string) error {
	if selfPath() == "" {
		return errors.New("the path of this program is not known")
	}
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	var parts []string
	for _, exe := range firewallPrograms(whipExe) {
		parts = append(parts, fmt.Sprintf("%s --add %s; %s --unblockapp %s", socketfilterfw, q(exe), socketfilterfw, q(exe)))
	}
	sh := strings.Join(parts, "; ")
	script := `do shell script "` + strings.ReplaceAll(strings.ReplaceAll(sh, `\`, `\\`), `"`, `\"`) + `" with administrator privileges`
	if out, err := exec.Command("osascript", "-e", script).CombinedOutput(); err != nil {
		if strings.Contains(string(out), "-128") {
			return errors.New("the macOS confirmation was cancelled")
		}
		return errors.New("macOS refused: " + strings.TrimSpace(string(out)))
	}
	return nil
}
