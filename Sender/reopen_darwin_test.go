package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestReopenDue(t *testing.T) {
	at := func(day, h, m int) time.Time { return time.Date(2026, 12, day, h, m, 0, 0, time.Local) }
	for _, c := range []struct {
		name      string
		cfg       reopenConfig
		last, now time.Time
		want      bool
	}{
		{"off", reopenConfig{false, "00:00"}, at(1, 23, 0), at(2, 0, 1), false},
		{"midnight", reopenConfig{true, "00:00"}, at(1, 23, 59), at(2, 0, 0), true},
		{"not yet", reopenConfig{true, "03:30"}, at(1, 23, 59), at(2, 3, 29), false},
		{"done today", reopenConfig{true, "03:30"}, at(2, 3, 30), at(2, 9, 0), false},
		{"over midnight", reopenConfig{true, "23:59"}, at(1, 23, 0), at(2, 0, 5), true},
		{"set after the time", reopenConfig{true, "03:30"}, at(2, 9, 0), at(2, 23, 0), false},
		{"next day", reopenConfig{true, "03:30"}, at(2, 3, 30), at(3, 3, 30), true},
	} {
		if got := reopenDue(c.cfg, c.last, c.now); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestReopenSetting(t *testing.T) {
	w := &windowReopen{path: filepath.Join(t.TempDir(), "window.json")}
	for _, bad := range []string{"", "24:00", "7:00", "12:60", "abc"} {
		if w.set(reopenConfig{true, bad}) == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if err := w.set(reopenConfig{true, "04:15"}); err != nil {
		t.Fatal(err)
	}
	r := &windowReopen{}
	r.start(filepath.Dir(w.path))
	if r.cfg != (reopenConfig{true, "04:15"}) {
		t.Errorf("read back %+v", r.cfg)
	}
	if r.request("test") != errNoWindow {
		t.Error("there is no window here")
	}
}
