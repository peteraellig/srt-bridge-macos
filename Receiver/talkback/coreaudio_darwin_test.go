package talkback

import (
	"math"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

// Between 44.1 and 48 kHz: sides stay apart, no gaps between the pieces.
func TestConvertRate(t *testing.T) {
	for _, c := range [][2]float64{{44100, 48000}, {48000, 44100}, {96000, 48000}, {16000, 48000}} {
		in := make([]float32, 2*int(c[0]))
		for i := range len(in) / 2 {
			in[2*i] = float32(0.3 * math.Sin(2*math.Pi*500*float64(i)/c[0]))
			in[2*i+1] = float32(0.3 * math.Sin(2*math.Pi*1300*float64(i)/c[0]))
		}
		out := convertRate(c[0], c[1], in, int(c[0]/100))
		if n := float64(len(out) / 2); n < c[1]*0.99 || n > c[1]*1.001 {
			t.Fatalf("%v: %v pairs", c, n)
		}
		// a sine changes little from one sample to the next: a gap would show as a step
		for side, hz := range []float64{500, 1300} {
			most, limit := 0.0, 0.3*2*math.Pi*hz/c[1]*1.05
			for i := 1000; i < len(out)/2-1000; i++ {
				most = max(most, math.Abs(float64(out[2*i+side]-out[2*i-2+side])))
			}
			if most > limit || most < limit*0.8 {
				t.Errorf("%v side %d: step %.4f, limit %.4f", c, side, most, limit)
			}
		}
	}
}

// Recording and playing with devices of all kinds: every sample arrives once, at 48 kHz, left and right in their place.
func TestFakeDevices(t *testing.T) {
	for _, c := range []struct {
		channels int
		rate     float64
	}{{1, 48000}, {2, 48000}, {6, 48000}, {1, 16000}, {2, 44100}, {8, 96000}} {
		period := int(c.rate / 100)
		check := func(what string, at float64, l, r []float32) {
			t.Helper()
			pcm := make([]float32, 2*len(l))
			for i := range l {
				pcm[2*i], pcm[2*i+1] = l[i], r[i]
			}
			for side, hz := range []float64{500, 1300} {
				if c.channels == 1 {
					hz = 500
				}
				most, limit := 0.0, 0.3*2*math.Pi*hz/at*1.05
				for i := len(l) / 4; i < len(l)-1000; i++ {
					most = max(most, math.Abs(float64(pcm[2*i+side]-pcm[2*i-2+side])))
				}
				if most > limit || most < limit*0.8 {
					t.Errorf("%s %v side %d: step %.4f, limit %.4f", what, c, side, most, limit)
				}
			}
		}
		sound := func(i int, hz, rate float64) float32 { return float32(0.3 * math.Sin(2*math.Pi*hz*float64(i)/rate)) }

		var l, r []float32
		pos := 0
		fake(true, c.channels, c.rate, period, 200, func(pcm []float32) {
			for i := 0; i < len(pcm); i += 2 {
				l, r = append(l, pcm[i]), append(r, pcm[i+1])
			}
		}, func(dev []float32) {
			for i := range period {
				for ch := range c.channels {
					dev[i*c.channels+ch] = []float32{sound(pos, 500, c.rate), sound(pos, 1300, c.rate), 0.9}[min(ch, 2)]
				}
				pos++
			}
		})
		if n := len(l); n < 95000 || n > 96000 {
			t.Errorf("recorded %v: %d pairs", c, n)
		}
		check("recorded", 48000, l, r)

		l, r, pos = nil, nil, 0
		fake(false, c.channels, c.rate, period, 200, func(pcm []float32) {
			for i := range len(pcm) / 2 {
				pcm[2*i], pcm[2*i+1] = sound(pos, 500, 48000), sound(pos, 1300, 48000)
				if c.channels == 1 {
					pcm[2*i+1] = pcm[2*i]
				}
				pos++
			}
		}, func(dev []float32) {
			for i := range period {
				l, r = append(l, dev[i*c.channels]), append(r, dev[i*c.channels+min(1, c.channels-1)])
				if c.channels > 2 && dev[i*c.channels+2] != 0 {
					t.Fatal("sound on channel 3")
				}
			}
		})
		if pos < 96000 || pos > 99000 {
			t.Errorf("played %v: %d pairs", c, pos)
		}
		check("played", c.rate, l, r)
	}
}

// TALKBACK_DEVICES=1: opens every device of this Mac, plays only silence, and checks the pace.
func TestEveryDevice(t *testing.T) {
	if os.Getenv("TALKBACK_DEVICES") == "" {
		t.Skip("TALKBACK_DEVICES is not set")
	}
	in, out, err := Devices()
	if err != nil {
		t.Fatal(err)
	}
	try := func(what string, d Device, run func(Device, <-chan struct{}, func(), func([]float32)) error) {
		t.Run(what+" "+d.Name, func(t *testing.T) {
			t.Parallel()
			var n, first atomic.Int64
			quit, done := make(chan struct{}), make(chan error, 1)
			go func() {
				done <- run(d, quit, func() {}, func(pcm []float32) { clear(pcm); n.Add(int64(len(pcm) / 2)) })
			}()
			time.Sleep(time.Second)
			first.Store(n.Load())
			time.Sleep(4 * time.Second)
			pace := float64(n.Load()-first.Load()) / 4
			close(quit)
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			t.Logf("%s: %.0f pairs/s", d.ID, pace)
			if pace < 47000 || pace > 49000 {
				t.Error("wrong pace")
			}
		})
	}
	for _, d := range in {
		try("in", d, capture)
	}
	for _, d := range out {
		try("out", d, playback)
	}
}
