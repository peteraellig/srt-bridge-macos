package main

import (
	"errors"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"
)

func TestBlockedHint(t *testing.T) {
	refused := func(e syscall.Errno) error {
		return &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", e)}
	}
	if !strings.Contains(blockedHint(refused(syscall.EHOSTUNREACH)), "Local Network") {
		t.Error("no hint for a blocked connection")
	}
	for _, err := range []error{refused(syscall.ECONNREFUSED), os.ErrDeadlineExceeded, errors.New("x")} {
		if blockedHint(err) != "" {
			t.Errorf("hint for %v", err)
		}
	}
}
