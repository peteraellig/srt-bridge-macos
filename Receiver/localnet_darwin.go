package main

import (
	"errors"
	"syscall"
)

// blockedHint: without the permission for the local network macOS refuses every connection to a device in it at once,
// with "no route to host". A device that is only switched off mostly runs into the time limit instead.
func blockedHint(err error) string {
	if errors.Is(err, syscall.EHOSTUNREACH) {
		return " - macOS may be blocking it: System Settings, Privacy & Security, Local Network, switch this program on, then start it anew"
	}
	return ""
}
