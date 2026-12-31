package main

import (
	"os"
	"path/filepath"
)

// userDataDirs: settings in ~/Library/Application Support/FastVideoSender, the log in ~/Library/Logs/FastVideoSender
// (where Console.app finds it); "" = unknown.
func userDataDirs() (cfgDir, logDir string) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", ""
	}
	lib := filepath.Join(home, "Library")
	return filepath.Join(lib, "Application Support", "FastVideoSender"), filepath.Join(lib, "Logs", "FastVideoSender")
}

// localDataDir holds what can be made again (speech files): ~/Library/Caches/FastVideoSender.
func localDataDir() string {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "FastVideoSender")
}
