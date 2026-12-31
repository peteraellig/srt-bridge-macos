package main

import (
	"os"
	"os/exec"
	"path/filepath"
)

// The C++ media process: Contents/MacOS of the app, next to this program, or bin/ in the development copy.
func mediaExe() string {
	for _, p := range []string{filepath.Join(exeDir(), "streamer-media"), filepath.Join(exeDir(), "bin", "streamer-media")} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := filepath.Abs(filepath.Join("bin", "streamer-media")); err == nil {
		if _, err := os.Stat(p); err == nil {
			return p // go test, run in the source folder
		}
	}
	return filepath.Join(exeDir(), "streamer-media")
}

// Encoders per codec: only VideoToolbox (the media engine of the Mac). There is no software encoder: the LGPL FFmpeg
// has none, and a silent fallback to the CPU is not wanted. Without VideoToolbox the tile shows an error.
var encoderNames = map[string]map[string]string{
	"h264": {"apple": "h264_videotoolbox"},
	"hevc": {"apple": "hevc_videotoolbox"},
}

var encoderAuto = []string{"apple"}

func noEncoderText(codec string) string {
	return "VideoToolbox (the Apple hardware encoder) is not available for " + codec + " on this Mac"
}

// There is no job object on macOS: a media process ends when its stdin closes, which also happens when this
// program dies (the pipe closes with it).
func initJob() {}

func attachJob(cmd *exec.Cmd) {}

func command(args ...string) *exec.Cmd {
	cmd := exec.Command(mediaExe(), args...)
	cmd.Dir = filepath.Dir(mediaExe())
	return cmd
}
