package main

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

// The bridge starts programs while SRT runs (socketfilterfw every 3 s on the Setup page, osascript, open).
// A libsrt with its fork handler can hang such a child before it runs its program, holding the bridge's ports
// (third_party/build-srt-macos.sh builds it without). This starts programs while a stream flows.
func TestStartProgramsWhileSRTRuns(t *testing.T) {
	const port = 21391
	ln, err := srtListen("127.0.0.1", port, srtOptions{LatencyMs: 120}, func(string, string) (string, int) { return "", 0 })
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	accepted := make(chan *srtConn, 1)
	go func() {
		c, _, err := ln.Accept()
		if err == nil {
			accepted <- c
		}
	}()
	quit := make(chan struct{})
	defer close(quit)
	out, err := srtDial("127.0.0.1", port, srtOptions{LatencyMs: 120, StreamID: "fork"}, quit)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	in := <-accepted
	defer in.Close()
	go func() { // a stream in both directions keeps libsrt's threads and locks busy
		buf := make([]byte, 1316)
		for {
			if _, err := in.Read(buf); err != nil {
				return
			}
		}
	}()
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		buf := make([]byte, 1316)
		for {
			select {
			case <-stop:
				return
			default:
			}
			if _, err := out.Write(buf); err != nil {
				return
			}
			time.Sleep(200 * time.Microsecond)
		}
	}()
	for i := 0; i < 100; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := exec.CommandContext(ctx, "/usr/bin/true").Run()
		cancel()
		if err != nil {
			t.Fatalf("program %d did not run: %v (the child hung after the fork: libsrt with fork handler %s?)", i, err, srtDLL.Name)
		}
	}
}
