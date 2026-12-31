package main

import (
	"os"
	"path/filepath"
)

// userDataDirs: settings in %APPDATA%\FastVideoSender, the log in %LOCALAPPDATA%\FastVideoSender; "" = unknown.
func userDataDirs() (cfgDir, logDir string) {
	roam, local := os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA")
	if roam == "" || local == "" {
		return "", ""
	}
	return filepath.Join(roam, "FastVideoSender"), filepath.Join(local, "FastVideoSender")
}

// localDataDir holds what can be made again (speech files, WebView2 data).
func localDataDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "FastVideoSender")
}
