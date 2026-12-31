//go:build windows

package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The C++ media process sits next to this program (bin\ in the development copy).
func mediaExe() string {
	for _, p := range []string{filepath.Join(exeDir(), "sender-media.exe"), filepath.Join(exeDir(), "bin", "sender-media.exe")} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := filepath.Abs(filepath.Join("bin", "sender-media.exe")); err == nil {
		if _, err := os.Stat(p); err == nil {
			return p // go test, run in the source folder
		}
	}
	return filepath.Join(exeDir(), "sender-media.exe")
}

// ---- job object: media processes end with this program, even after a crash ----

var job windows.Handle

func initJob() {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		log.Printf("job object: %v", err)
		return
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		log.Printf("job object limits: %v", err)
		windows.CloseHandle(h)
		return
	}
	job = h
}

func command(args ...string) *exec.Cmd {
	cmd := exec.Command(mediaExe(), args...)
	cmd.Dir = filepath.Dir(mediaExe())
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	return cmd
}

func attachJob(cmd *exec.Cmd) {
	if job == 0 || cmd.Process == nil {
		return
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err == nil {
		windows.AssignProcessToJobObject(job, h)
		windows.CloseHandle(h)
	}
}

// crashText names a crash exit code (NTSTATUS 0xC...): "exit status 3221225477" said nothing. The media process normally
// writes the details itself (crash_report.h, an ERROR line, which wins over this); this covers what it cannot catch.
func crashText(err error) error {
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return err
	}
	code := uint32(ee.ExitCode())
	if code&0xC0000000 != 0xC0000000 {
		return err
	}
	name := map[uint32]string{
		0xC0000005: "access violation", 0xC00000FD: "stack overflow", 0xC0000374: "heap corrupted",
		0xC0000409: "fast fail / stack buffer overrun", 0xC0000135: "a DLL is missing", 0xC0000142: "a DLL could not start",
	}[code]
	if name != "" {
		name = ", " + name
	}
	return fmt.Errorf("the media process crashed (0x%08X%s)", code, name)
}

// hardwareOnly: on Windows "auto" ends with the software encoder and decoder when no graphics card can do it.
const hardwareOnly = false
