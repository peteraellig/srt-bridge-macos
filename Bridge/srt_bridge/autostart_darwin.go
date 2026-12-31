package main

// Start at login on macOS: a LaunchAgent in ~/Library/LaunchAgents for the
// user the bridge runs as. No administrator rights are needed. It starts the
// bridge without opening the browser (-headless); the interface stays
// reachable at its usual address.

import (
	"encoding/xml"
	"html"
	"os"
	"path/filepath"
	"regexp"
)

const launchAgentLabel = "ch.fastvideo.srt-bridge"

func launchAgentPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "LaunchAgents", launchAgentLabel+".plist")
}

// AutostartState: on = an entry exists; Other = it starts another copy of the bridge.
type AutostartState struct {
	On    bool   `json:"on"`
	Other string `json:"other"` // the program the entry starts, when it is not this one
}

var plistFirstArg = regexp.MustCompile(`(?s)<key>ProgramArguments</key>\s*<array>\s*<string>(.*?)</string>`)

func autostartState() AutostartState {
	b, err := os.ReadFile(launchAgentPath())
	if err != nil {
		return AutostartState{}
	}
	st := AutostartState{On: true}
	if m := plistFirstArg.FindSubmatch(b); m != nil {
		if prog := html.UnescapeString(string(m[1])); prog != selfPath() {
			st.Other = prog
		}
	}
	return st
}

func setAutostart(on bool) error {
	path := launchAgentPath()
	if !on {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	esc := func(s string) string {
		var b []byte
		w := &byteWriter{&b}
		xml.EscapeText(w, []byte(s))
		return string(b)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + launchAgentLabel + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + esc(selfPath()) + `</string>
		<string>-headless</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>ProcessType</key>
	<string>Interactive</string>
</dict>
</plist>
`
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(plist), 0o644)
}

type byteWriter struct{ b *[]byte }

func (w *byteWriter) Write(p []byte) (int, error) { *w.b = append(*w.b, p...); return len(p), nil }
