package main

import (
	"os"
	"path/filepath"
	"strings"
)

// fileBrowser opens a folder (Productions).
const fileBrowser = "explorer.exe"

const thisMachine = "this PC"

func validBackend(b string) bool {
	switch b {
	case "auto", "nvidia", "intel", "software":
		return true
	}
	return false
}

func validDecoderSetting(d string) bool {
	switch d {
	case "auto", "nvidia", "d3d11", "intel", "software":
		return true
	}
	return false
}

// decoderCandidates turns the decoder setting into the candidates the media process tries in order.
func decoderCandidates(setting string, usable map[string]bool) string {
	switch setting {
	case "nvidia":
		return "cuda,software"
	case "d3d11":
		return "d3d11va,software"
	case "intel":
		return "qsv,software"
	case "software":
		return "software"
	}
	// qsv before d3d11va (0.2.5): on Intel Arc the d3d11va picture took 11-13 ms to download from the GPU, the qsv one 5 ms.
	var l []string
	for _, n := range []string{"cuda", "qsv", "d3d11va"} {
		if usable[n] {
			l = append(l, n)
		}
	}
	return strings.Join(append(l, "software"), ",")
}

// userDataDirs: %APPDATA%\FastVideoReceiver for the settings, %LOCALAPPDATA%\FastVideoReceiver for the log;
// "" = unknown.
func userDataDirs() (cfgDir, logDir string) {
	roam, local := os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA")
	if roam == "" || local == "" {
		return "", ""
	}
	return filepath.Join(roam, "FastVideoReceiver"), filepath.Join(local, "FastVideoReceiver")
}

// tallyProgramFile: the settings of FastVideo Tally.
func tallyProgramFile() string {
	return filepath.Join(os.Getenv("APPDATA"), "FastVideoTally", "control.json")
}
