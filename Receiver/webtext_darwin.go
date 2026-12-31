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
		{`Windows Firewall for this port`,
			`macOS firewall for this port`},
		{`1 · Windows Firewall on this PC`,
			`1 · macOS firewall on this Mac`},
		{`Other firewall programs (for example GlassWire) must let <code>fastvideo-receiver.exe</code> out.`,
			`Other firewall programs (for example Little Snitch) must let the receiver out.`},
		{`<b>Windows Firewall</b>: the same rule as for IPv4 (SRT setup &rarr; Set firewall rule). It opens the UDP port for IPv4 and IPv6.`,
			`<b>macOS firewall</b>: the same step as for IPv4 (SRT setup &rarr; Allow in macOS firewall). It covers IPv4 and IPv6.`},
		{`"localhost" often means ::1 on Windows.`,
			`"localhost" can mean ::1.`},
		{`<p>Windows has a <b>stable</b>`,
			`<p>macOS has a <b>stable</b>`},
	},
	"app.js": {
		{`Usually the router or Windows hands out`,
			`Usually the router or macOS hands out`},
	},
	"cameras.js": {
		{`Windows may ask`,
			`macOS may ask`},
	},
	"help.html": {
		{`loads the setup from GitHub, checks it and starts it; Windows asks for administrator rights. Running streams go on until you agree there, then the program ends for the setup.`,
			`loads the disk image from GitHub, checks it and asks once more. Running streams go on until you agree there; then the program ends and a Finder window opens: drag the program onto Applications, choose Replace, and start it again.`},
		{`decoded by NVIDIA, Direct3D 11, Intel Quick Sync or software`,
			`decoded by the media engine of the Mac (VideoToolbox) or by software`},
		{`encoded by NVIDIA, Intel Quick Sync or software`,
			`encoded by the media engine of the Mac (VideoToolbox)`},
		{`Auto tries NVIDIA, Intel, Direct3D 11 and software in this order, as far as the start check found them. If a decoder does not deliver pictures, the next one is taken.`,
			`Auto is Apple VideoToolbox, the media engine of the Mac. It does not take interlaced H.264: choose Software for that.`},
		{`the state of the Windows Firewall`,
			`the state of the macOS firewall`},
		{`<b>1 · Windows Firewall</b>: the button <b>Set firewall rule</b> writes <code>firewall-srt-listener.cmd</code> next to the settings and runs it; Windows asks for administrator approval. It replaces the rule "fastvideo SRT receiver (SRT listener)" with one for the saved listener ports; after new ports, set it again. Other firewall programs (for example GlassWire) must allow <code>fastvideo-receiver.exe</code> themselves`,
			`<b>1 · macOS firewall</b>: it allows programs, not ports. The button <b>Allow in macOS firewall</b> lets this program receive calls on every port; macOS asks for an administrator password. Other firewall programs (for example Little Snitch) must allow the receiver themselves`},
		{`and the Windows Firewall as a lamp`,
			`and the macOS firewall as a lamp`},
		{`<li>NVIDIA cards: set "Power management mode: Prefer maximum performance" in the NVIDIA Control Panel (Global Settings).</li>`,
			`<li><b>Microphone</b> for the talkback: macOS asks once. Later: System Settings &rarr; Privacy &amp; Security &rarr; Microphone.</li>`},
		{`<li>Set the Windows power plan to "High performance".</li>`,
			`<li>Set the Mac so that it does not go to sleep: System Settings &rarr; Energy.</li>`},
	},
	"help-control.html": {
		{`, and Windows does not ask.`,
			`. macOS asks once for the administrator password, because it has to add them.`},
		{`Windows then asks once for administrator rights, for all of them together.`,
			`macOS then asks once for the administrator password, for all of them together. A small service of macOS puts the addresses back after a restart.`},
		{`If Windows or a firewall asks`,
			`If macOS or a firewall asks`},
		{`<h4>Windows command line</h4>`,
			`<h4>Terminal</h4>`},
		{`<pre>curl.exe "`,
			`<pre>curl "`},
		{`  <h4>PowerShell</h4>
  <pre>Invoke-RestMethod "{URL}/api/talk?listen=down{KEY}"</pre>
`,
			``},
	},
}
