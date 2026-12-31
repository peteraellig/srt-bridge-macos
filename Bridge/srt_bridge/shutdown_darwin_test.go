package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The test never switches the Mac off: the call to macOS is replaced.
func TestShutdownAndCancel(t *testing.T) {
	calls := 0
	old := runShutdown
	runShutdown = func() error { calls++; return nil }
	t.Cleanup(func() { cancelShutdown(); runShutdown = old })

	h := testHub(t, false)
	web := newWebServer(h, nil, nil, nil)
	post := func(path string) *State {
		req := httptest.NewRequest("POST", path, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		web.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		var st State
		json.Unmarshal(rec.Body.Bytes(), &st)
		return &st
	}
	if st := post("/api/shutdown"); st.ShutdownAt == 0 {
		t.Fatal("the state must show the pending shutdown")
	}
	if st := post("/api/shutdown/cancel"); st.ShutdownAt != 0 {
		t.Fatalf("cancel: shutdownAt %d", st.ShutdownAt)
	}
	if calls != 0 {
		t.Fatalf("the countdown was cancelled, yet macOS was asked %d time(s)", calls)
	}
	req := httptest.NewRequest("POST", "/api/shutdown", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://evil.example")
	rec := httptest.NewRecorder()
	web.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || shutdownAt() != 0 {
		t.Fatalf("a foreign page must not shut down the Mac: %d", rec.Code)
	}
}
