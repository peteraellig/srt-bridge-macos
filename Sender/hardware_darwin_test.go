package main

import (
	"strings"
	"testing"
)

// macOS: "auto" uses VideoToolbox or reports it, never a software encoder or decoder in silence.
func TestAutoIsVideoToolboxOnly(t *testing.T) {
	ok := &Probe{Encoders: []EncoderProbe{{Name: "h264_videotoolbox", Backend: "apple", Usable: true},
		{Name: "libopenh264", Backend: "software", Usable: true}}}
	if name, err := ok.resolve("h264", "auto"); err != nil || name != "h264_videotoolbox" {
		t.Fatalf("auto = %q, %v; want h264_videotoolbox", name, err)
	}
	broken := &Probe{Encoders: []EncoderProbe{{Name: "h264_videotoolbox", Backend: "apple", Error: "Generic error in an external library"},
		{Name: "libopenh264", Backend: "software", Usable: true}}}
	if name, err := broken.resolve("h264", "auto"); err == nil || !strings.Contains(err.Error(), "VideoToolbox") {
		t.Fatalf("auto without VideoToolbox = %q, %v; want an error naming VideoToolbox", name, err)
	}
	if name, err := broken.resolve("h264", "software"); err != nil || name != "libopenh264" {
		t.Fatalf("software chosen = %q, %v", name, err)
	}
	e := &Engine{}
	for setting, want := range map[string]string{"auto": "videotoolbox", "apple": "videotoolbox", "software": "software"} {
		if got := e.decoderList(setting); got != want {
			t.Errorf("decoder %q = %q, want %q", setting, got, want)
		}
	}
}
