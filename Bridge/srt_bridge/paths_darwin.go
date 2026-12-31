package main

import (
	"os"
	"path/filepath"
)

// userDataDirs: the settings in ~/Library/Application Support/SRTBridge, the
// log in ~/Library/Logs/SRTBridge (where Console.app finds it); "" = unknown.
func userDataDirs() (cfgDir, logDir string) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", ""
	}
	lib := filepath.Join(home, "Library")
	return filepath.Join(lib, "Application Support", "SRTBridge"), filepath.Join(lib, "Logs", "SRTBridge")
}
