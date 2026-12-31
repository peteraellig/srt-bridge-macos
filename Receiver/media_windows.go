package main

import (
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
	for _, p := range []string{filepath.Join(exeDir(), "streamer-media.exe"), filepath.Join(exeDir(), "bin", "streamer-media.exe")} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := filepath.Abs(filepath.Join("bin", "streamer-media.exe")); err == nil {
		if _, err := os.Stat(p); err == nil {
			return p // go test, run in the source folder
		}
	}
	return filepath.Join(exeDir(), "streamer-media.exe")
}

// Encoders per codec and backend; "auto" tries the backends in encoderAuto's order.
var encoderNames = map[string]map[string]string{
	"h264": {"nvidia": "h264_nvenc", "intel": "h264_qsv", "software": "libopenh264"},
	"hevc": {"nvidia": "hevc_nvenc", "intel": "hevc_qsv", "software": "libkvazaar"},
}

var encoderAuto = []string{"nvidia", "intel", "software"}

func noEncoderText(codec string) string { return "no encoder on this PC keeps CBR for " + codec }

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
