package main

// The interface is written for Windows, the main version; this Mac gets the same files with its own wording. Every text
// in macWords must be in its file (webtext_darwin_test.go), so a changed page is noticed.

import (
	"bytes"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

// Everywhere in the pages and scripts, after macWords.
var macEverywhere = strings.NewReplacer("this PC", "this Mac", "This PC", "This Mac", "the PC", "the Mac", "The PC", "The Mac",
	"whole PC", "whole Mac", "same PC", "same Mac", "one PC", "one Mac", "a PC", "a Mac")

func macText(name, s string) string {
	for _, w := range macWords[name] {
		s = strings.Replace(s, w[0], w[1], 1)
	}
	return macEverywhere.Replace(s)
}

func webFileServer(static fs.FS) http.Handler {
	files := map[string][]byte{}
	fs.WalkDir(static, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && (strings.HasSuffix(p, ".html") || strings.HasSuffix(p, ".js")) {
			if b, err := fs.ReadFile(static, p); err == nil {
				files[p] = []byte(macText(p, string(b)))
			}
		}
		return nil
	})
	rest := http.FileServerFS(static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if b, ok := files[p]; ok {
			http.ServeContent(w, r, p, time.Time{}, bytes.NewReader(b))
			return
		}
		rest.ServeHTTP(w, r)
	})
}

var macWords = map[string][][2]string{
	"index.html": {
		{`Windows asks for permission. The addresses the PC has stay.`,
			`macOS asks for the administrator password. The addresses the Mac has stay; a small service of macOS puts the new one back after a restart.`},
	},
	"cameras.js": {
		{`checking, Windows asks for permission`,
			`checking, macOS asks for permission`},
		{`'Windows asks for permission`,
			`'macOS asks for permission`},
	},
	"help.html": {
		{`loads the setup from GitHub, checks it and starts it; Windows asks for administrator rights. Running streams go on until you agree there, then the program ends for the setup.`,
			`loads the disk image from GitHub, checks it and asks once more. Running streams go on until you agree there; then the program ends and a Finder window opens: drag the program onto Applications, choose Replace, and start it again.`},
		{`Encoders: NVIDIA (NVENC), Intel Quick Sync, software.`,
			`Encoder: the media engine of the Mac (Apple VideoToolbox).`},
		{`NVIDIA cards also show temperature and power; other cards are read from the Windows counters. Intel counts Quick Sync mostly as video decode.`,
			`macOS does not count the media engine (VideoToolbox).`},
		{`Auto takes NVIDIA, then Intel, then software.`,
			`Auto is Apple VideoToolbox.`},
		{`(Windows asks for permission)`,
			`(macOS asks for the administrator password)`},
		{`<li><b>Encoding:</b> an NVIDIA graphics card or Intel graphics, with a current driver.</li>`,
			`<li><b>Encoding:</b> the media engine of the Mac, nothing to install.</li>`},
		{`<li><b>NVIDIA, set once:</b> NVIDIA Control Panel → Manage 3D settings → Global settings → Power management mode → <b>Prefer maximum performance</b>. Without it the card clocks down and encoding takes longer.</li>`,
			`<li><b>Microphone</b> for the talkback: macOS asks once. Later: System Settings → Privacy &amp; Security → Microphone.</li>`},
		{`All tiles share the video encoder of the graphics card`,
			`All tiles share the media engine`},
		{`<code>%APPDATA%\FastVideoSender</code> · log: <code>%LOCALAPPDATA%\FastVideoSender</code>`,
			`<code>~/Library/Application Support/FastVideoSender</code> · log: <code>~/Library/Logs/FastVideoSender</code>`},
	},
}
