package main

import (
	"fmt"
	"sort"
	"strings"
)

// listenPortsLocked: the UDP ports the listening tiles use, switched on or not.
func (e *Engine) listenPortsLocked() []int {
	seen := map[int]bool{}
	var l []int
	if e.cfg.SrtMode != "listener" {
		return nil
	}
	if e.cfg.ListenPorts == "mux" {
		return []int{e.cfg.ListenPort}
	}
	add := func(port int) {
		if !seen[port] {
			seen[port] = true
			l = append(l, port)
		}
	}
	for _, r := range e.cfg.Receivers {
		add(r.Port)
	}
	for _, t := range e.cfg.Tiles {
		add(t.Port)
	}
	sort.Ints(l)
	return l
}

func joinPorts(l []int) string {
	s := make([]string, len(l))
	for i, p := range l {
		s[i] = fmt.Sprint(p)
	}
	return strings.Join(s, ",")
}

// FirewallState is what General setup shows.
type FirewallState struct {
	Ports   []int  `json:"ports"`   // listener ports in the configuration
	Rule    bool   `json:"rule"`    // the rule of this program exists
	Allowed string `json:"allowed"` // its ports, as Windows has them
	Missing bool   `json:"missing"` // listener ports the rule does not cover
	Script  string `json:"script"`  // where the button's script is
	Checked int64  `json:"checked"`
	MacFw   string `json:"mac_fw,omitempty"` // macOS: "off", "allowed", "blocked", "blockall", "ask"
}

// covered: every listener port is in the rule's list (numbers and ranges a-b).
func covered(ports []int, allowed string) bool {
	for _, p := range ports {
		ok := false
		for _, part := range strings.Split(allowed, ",") {
			var a, b int
			if n, _ := fmt.Sscanf(part, "%d-%d", &a, &b); n == 2 && p >= a && p <= b {
				ok = true
			} else if n == 1 && p == a {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	return true
}
