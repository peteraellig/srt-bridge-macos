package main

import (
	"os"
	"path/filepath"
)

// fileBrowser opens a folder (Productions) in the Finder.
const fileBrowser = "open"

const thisMachine = "this Mac"

// The Windows names (and "software" of earlier Mac builds) stay valid, so a configuration taken over from a PC
// loads; the encoder choice treats them as "auto" (VideoToolbox), see resolve.
func validBackend(b string) bool {
	switch b {
	case "auto", "apple", "software", "nvidia", "intel":
		return true
	}
	return false
}

func validDecoderSetting(d string) bool {
	switch d {
	case "auto", "apple", "software", "nvidia", "d3d11", "intel":
		return true
	}
	return false
}

// decoderCandidates: VideoToolbox (the media engine of the Mac) only, also for "auto": no silent fallback to the
// CPU. If it fails the tile shows the error. Software only when chosen as such.
func decoderCandidates(setting string, usable map[string]bool) string {
	if setting == "software" {
		return "software"
	}
	return "videotoolbox"
}

// userDataDirs: the settings in ~/Library/Application Support/FastVideoReceiver, the log in
// ~/Library/Logs/FastVideoReceiver (where Console.app finds it); "" = unknown.
func userDataDirs() (cfgDir, logDir string) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", ""
	}
	lib := filepath.Join(home, "Library")
	return filepath.Join(lib, "Application Support", "FastVideoReceiver"), filepath.Join(lib, "Logs", "FastVideoReceiver")
}

// tallyProgramFile: the settings of FastVideo Tally (appData in its window_darwin.go).
func tallyProgramFile() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Application Support", "FastVideoTally", "control.json")
}
