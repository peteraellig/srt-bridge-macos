package main

import (
	"testing"
	"time"
)

// A decoder that ends soon after its start waits 1 s, 2 s, 4 s ... up to 30 s before the next try;
// one that ran long enough, or was stopped on purpose, starts again at once.
func TestRestartPause(t *testing.T) {
	a := &App{}
	e := &engine{}
	want := []time.Duration{1, 2, 4, 8, 16, 30, 30}
	for n, w := range want {
		before := time.Now()
		a.ended(0, e, time.Second, "")
		got := a.retryAt[0].Sub(before)
		if got < w*time.Second-50*time.Millisecond || got > w*time.Second+50*time.Millisecond {
			t.Fatalf("failure %d: pause %s, want %ds", n+1, got, w)
		}
	}
	if a.fails[0] != len(want) {
		t.Fatalf("fails = %d, want %d", a.fails[0], len(want))
	}
	a.ended(0, e, healthyAt, "")
	if a.fails[0] != 0 || !a.retryAt[0].IsZero() {
		t.Fatalf("after a healthy run: fails %d, retryAt %v", a.fails[0], a.retryAt[0])
	}
	a.ended(0, e, 0, "")
	a.ended(0, &engine{asked: true}, 0, "")
	if a.fails[0] != 0 || !a.retryAt[0].IsZero() {
		t.Fatalf("after a requested stop: fails %d, retryAt %v", a.fails[0], a.retryAt[0])
	}
}

func TestProblemOf(t *testing.T) {
	if got := problemOf([]byte(`{"state":"failed","problem":"port busy"}`)); got != " (port busy)" {
		t.Fatalf("got %q", got)
	}
	if got := problemOf([]byte(`{"state":"running","problem":""}`)); got != "" {
		t.Fatalf("got %q", got)
	}
}
