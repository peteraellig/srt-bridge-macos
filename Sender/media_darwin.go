package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// The C++ media process: inside the app next to this program (Contents/MacOS), else bin/ of the working copy.
func mediaExe() string {
	for _, p := range []string{filepath.Join(exeDir(), "sender-media"), filepath.Join(exeDir(), "bin", "sender-media")} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := filepath.Abs(filepath.Join("bin", "sender-media")); err == nil {
		if _, err := os.Stat(p); err == nil {
			return p // go test, run in the source folder
		}
	}
	return filepath.Join(exeDir(), "sender-media")
}

// initJob: macOS has no job objects. A media process ends when its stdin closes, which also happens when this
// program dies (the pipe goes with it), so nothing is left behind.
func initJob() {}

func command(args ...string) *exec.Cmd {
	cmd := exec.Command(mediaExe(), args...)
	cmd.Dir = filepath.Dir(mediaExe())
	return cmd
}

func attachJob(cmd *exec.Cmd) {}

// crashText names the signal that ended the media process ("signal: segmentation fault" with the media log line
// in front if it wrote one: crash_report.h).
func crashText(err error) error {
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return err
	}
	if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return fmt.Errorf("the media process crashed (%v)", ws.Signal())
	}
	return err
}

// hardwareOnly: encoding and decoding on the Apple Media Engine (VideoToolbox) only. "Auto" never falls back to
// software; a missing VideoToolbox is an error on the tile. Software only when the user chooses it.
const hardwareOnly = true
