package main

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// Every wording for the Mac still fits its page, and no page tells the user about Windows.
func TestMacWording(t *testing.T) {
	static, _ := fs.Sub(webFiles, "web")
	for name, words := range macWords {
		b, err := fs.ReadFile(static, name)
		if err != nil {
			t.Error(err)
		}
		for _, w := range words {
			if n := strings.Count(string(b), w[0]); n != 1 {
				t.Errorf("%s: %d times: %.80s", name, n, w[0])
			}
		}
	}
	left := regexp.MustCompile(`Windows|this PC|\.exe\b|\.cmd\b|PowerShell|APPDATA`)
	pages, _ := fs.Glob(static, "*.html")
	for _, name := range pages {
		b, _ := fs.ReadFile(static, name)
		for i, l := range strings.Split(macText(name, string(b)), "\n") {
			if m := left.FindString(l); m != "" {
				t.Errorf("%s:%d: %s: %.120s", name, i+1, m, strings.TrimSpace(l))
			}
		}
	}
}
