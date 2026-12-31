package main

import (
	"testing"
	"time"
)

func TestQuietCount(t *testing.T) {
	var q quietCount
	t0 := time.Now()
	if got := q.shown(20, t0, "x", 0); got != 20 {
		t.Fatalf("start: %d", got)
	}
	if got := q.shown(20, t0.Add(59*time.Second), "x", 0); got != 20 {
		t.Fatalf("before a minute: %d", got)
	}
	if got := q.shown(20, t0.Add(61*time.Second), "x", 0); got != 0 {
		t.Fatalf("after a quiet minute: %d", got)
	}
	if got := q.shown(23, t0.Add(70*time.Second), "x", 0); got != 3 {
		t.Fatalf("new errors count from the reset: %d", got)
	}
	if got := q.shown(2, t0.Add(80*time.Second), "x", 0); got != 2 {
		t.Fatalf("counter started over: %d", got)
	}
}
