package main

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestNorm(t *testing.T) {
	cases := []struct {
		h    int
		i    bool
		rate float64
		want string
	}{
		{1080, false, 50.02, "1080p50"},
		{1080, false, 59.95, "1080p59.94"},
		{720, false, 25, "720p25"},
		{1080, true, 25, "1080i50"},
		{1080, true, 50, "1080i50"},
		{2160, false, 0, "2160p"},
		{1080, false, 23.97, "1080p23.98"},
	}
	for _, c := range cases {
		if got := norm(c.h, c.i, c.rate); got != c.want {
			t.Errorf("norm(%d,%v,%v) = %q, want %q", c.h, c.i, c.rate, got, c.want)
		}
	}
}

// TestProbeFiles reads real TS files, for example made with ffmpeg:
// SRT_TS_FILES="a.ts=1080p50 HEVC 2,2,2,2 AAC;b.ts=..." go test -run TestProbeFiles -v .
func TestProbeFiles(t *testing.T) {
	list := os.Getenv("SRT_TS_FILES")
	if list == "" {
		t.Skip("SRT_TS_FILES not set")
	}
	for _, item := range strings.Split(list, ";") {
		name, want, _ := strings.Cut(item, "=")
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		p := newTSProbe()
		for off := 0; off+7*188 <= len(b); off += 7 * 188 {
			p.feed(b[off : off+7*188])
		}
		m := p.out.Load()
		if m == nil {
			t.Errorf("%s: nothing found", name)
			continue
		}
		var ch []string
		for _, c := range m.Audio {
			ch = append(ch, strconv.Itoa(c))
		}
		got := m.Video + " " + m.VideoCodec + " " + strings.Join(ch, ",") + " " + m.AudioCodec
		if got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		} else {
			t.Logf("%s: %s", name, got)
		}
	}
}

// TestInterlaceMarker: a FastVideo sender codes 50i as woven frames and marks them with a user data SEI.
func TestInterlaceMarker(t *testing.T) {
	sei := append([]byte{5, 17}, fastVideoInterlace...) // payload type 5 (user data unregistered), size 17
	sei = append(sei, 0x78, 0x80)
	pes := func(nal []byte) []byte {
		// PES header without timestamps, then one NAL unit after a start code.
		b := []byte{0, 0, 1, 0xe0, 0, 0, 0x80, 0, 0, 0, 0, 0, 1}
		return append(b, nal...)
	}
	for _, c := range []struct {
		codec string
		nal   []byte
	}{
		{"H.264", append([]byte{0x06}, sei...)},
		{"HEVC", append([]byte{0x4e, 0x01}, sei...)},
	} {
		p := newTSProbe()
		p.height, p.rate = 1080, 25
		tr := &tsTrack{codec: c.codec, video: true, buf: pes(c.nal)}
		p.videoPES(tr)
		if m := p.out.Load(); m == nil || m.Video != "1080i50" {
			t.Errorf("%s: got %+v, want 1080i50", c.codec, m)
		}
		p = newTSProbe()
		p.height, p.rate = 1080, 25
		tr.buf = pes(append(append([]byte{}, c.nal[:len(c.nal)-len(sei)]...), 5, 3, 1, 2, 3, 0x80))
		p.videoPES(tr)
		if p.interl {
			t.Errorf("%s: SEI without the marker read as interlaced", c.codec)
		}
	}
}

// TestTracksChange: the sender goes from one AAC track to eight in a running stream; its PMT keeps version 0.
func TestTracksChange(t *testing.T) {
	pmt := func(tracks int) []byte {
		n := 9 + 5*(tracks+1) + 4
		s := []byte{0, 2, 0xb0, byte(n), 0, 1, 0xc1, 0, 0, 0xe1, 0, 0xf0, 0, 0x1b, 0xe1, 0, 0xf0, 0}
		for i := 1; i <= tracks; i++ {
			s = append(s, 0x0f, 0xe1, byte(i), 0xf0, 0)
		}
		return append(s, 0, 0, 0, 0) // the CRC is not looked at
	}
	p := newTSProbe()
	for _, tracks := range []int{1, 8, 2} {
		p.pmt(pmt(tracks))
		if m := p.out.Load(); m == nil || len(m.Audio) != tracks {
			t.Errorf("%d tracks: got %+v", tracks, m)
		}
	}
}
