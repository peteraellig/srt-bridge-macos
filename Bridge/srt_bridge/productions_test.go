package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A production brings back the signals, the SRT settings and the outputs of
// Bridge Output; a sender that was connected reconnects under the loaded setup.
func TestProductionSaveLoad(t *testing.T) {
	h := testHub(t, false)
	stop := make(chan struct{})
	defer close(stop)
	if err := h.addPlace("cam1"); err != nil {
		t.Fatal(err)
	}
	outFile := h.outputConfigPath()
	os.WriteFile(outFile, []byte(`{"outs":["omt","off"],"names":["Studio 1","Studio 2"],"tapBase":19400}`), 0o600)
	if err := h.saveProduction(nil, "Show A"); err != nil {
		t.Fatal(err)
	}
	if st := h.productionState(nil); st.Current != "Show A" || st.Changed || len(st.List) != 1 {
		t.Fatalf("after saving: %+v", st)
	}

	// Another setup: other stream ID, latency, outputs.
	if err := h.addPlace("cam2"); err != nil {
		t.Fatal(err)
	}
	if err := h.updateSettings(SettingsUpdate{SRTPort: 19001, LatencyMs: 300, Slots: 8, Suffixes: []string{"forward"}}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(outFile, []byte(`{"outs":["ndi","ndi"],"names":["X","Y"],"tapBase":19400}`), 0o600)
	if st := h.productionState(nil); !st.Changed {
		t.Fatal("a changed setup is not shown as changed")
	}

	if _, err := h.loadProduction(nil, "Show A", false); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	lat, id2 := h.cfg.LatencyMs, h.cfg.Places[1].ID
	h.mu.Unlock()
	if lat != 120 || id2 != "" {
		t.Fatalf("loaded: latency %d, signal 2 %q; want 120 and free", lat, id2)
	}
	var oc struct {
		Outs    []string `json:"outs"`
		Names   []string `json:"names"`
		TapBase int      `json:"tapBase"`
	}
	b, _ := os.ReadFile(outFile)
	json.Unmarshal(b, &oc)
	if oc.Outs[0] != "omt" || oc.Names[0] != "Studio 1" || oc.TapBase != 19400 {
		t.Fatalf("Bridge Output settings after loading: %+v", oc)
	}
	if st := h.productionState(nil); st.Changed {
		t.Fatal("just loaded, but shown as changed")
	}

	// The bridge listens again: a sender gets in under the loaded stream ID.
	time.Sleep(200 * time.Millisecond)
	cam1, err := dial("cam1", "")
	if err != nil {
		t.Fatalf("after loading, the sender cannot connect: %v", err)
	}
	cam1.Close()

	if err := h.deleteProduction("Show A"); err != nil {
		t.Fatal(err)
	}
	if st := h.productionState(nil); st.Current != "" || len(st.List) != 0 {
		t.Fatalf("after deleting: %+v", st)
	}
	if _, err := h.loadProduction(nil, "../config", false); err == nil {
		t.Fatal("a name with a path was accepted")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(h.cfgPath), "productions")); err != nil {
		t.Fatal(err)
	}
}

func TestProductionRefusesBrokenFiles(t *testing.T) {
	h := testHub(t, false)
	os.MkdirAll(h.productionDir(), 0o700)
	os.WriteFile(filepath.Join(h.productionDir(), "bad.json"), []byte(`{"srtPort":19001,"latencyMs":120,"slots":2,"places":[{"id":"a"},{"id":"a"}]}`), 0o600)
	if _, err := h.loadProduction(nil, "bad", false); err == nil {
		t.Fatal("two signals with one stream ID were accepted")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cfg.Production != "" {
		t.Fatal("a refused production was taken")
	}
}

// Save as and Import with files outside the list (a USB stick), files of the Windows version, and what must not be taken.
func TestProductionFiles(t *testing.T) {
	h, stick := newHub(defaultConfig(), filepath.Join(t.TempDir(), "config.json")), t.TempDir()
	h.cfg.PublicIP = "85.1.2.3"
	if name, listed, err := h.saveProductionAs(nil, filepath.Join(strings.ToUpper(h.productionDir()), "Abend.json")); err != nil || !listed || name != "Abend" || h.cfg.Production != "Abend" {
		t.Fatal("save as in the own folder:", name, listed, err, h.cfg.Production)
	}
	if h.productionState(nil).Changed {
		t.Error("changed right after saving")
	}
	if c, err := loadConfig(h.cfgPath); err != nil || c.Production != "Abend" || newHub(c, h.cfgPath).productionState(nil).Changed {
		t.Error("after a restart:", err)
	}
	set(t, h, PlaceUpdate{Slot: 2, ID: ptr("gala-key"), PassIn: ptr("0123456789")})
	if name, listed, err := h.saveProductionAs(nil, filepath.Join(stick, "Gala")); err != nil || listed || name != "Gala" || h.cfg.Production != "Abend" {
		t.Fatal("save as on a stick:", name, listed, err, h.cfg.Production)
	}
	if st := h.productionState(nil); len(st.List) != 1 || !st.Changed {
		t.Fatalf("a file on the stick changed the list: %+v", st)
	}
	never := func(string) bool { t.Error("asked without need"); return false }
	gala, stored := filepath.Join(stick, "Gala.json"), h.productionFile("Gala")
	if name, err := h.importProduction(gala, never); err != nil || name != "Gala" || h.cfg.Production != "Abend" {
		t.Fatal("import:", name, err)
	}
	os.WriteFile(stored, []byte("own"), 0o600)
	if name, err := h.importProduction(gala, func(string) bool { return false }); err != nil || name != "" {
		t.Fatal("not replaced:", name, err)
	}
	if b, _ := os.ReadFile(stored); string(b) != "own" {
		t.Fatal("replaced without permission")
	}
	if _, err := h.importProduction(gala, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if _, err := h.importProduction(stored, never); err == nil {
		t.Error("imported a file of the list onto itself")
	}
	good, _ := os.ReadFile(gala)
	if strings.Contains(string(good), "85.1.2.3") {
		t.Error("the public IP is in the production")
	}
	other := filepath.Join(stick, "other.json")
	for _, content := range []string{`{}`, `{"places":[]}`, `[1]`, `no json`,
		strings.Replace(string(good), `"id": ""`, `"id": "gala-key"`, 1), // the same key twice
		strings.Replace(string(good), `"0123456789"`, `"short"`, 1),
		strings.Replace(string(good), `"srtPort": 21101`, `"srtPort": 99999`, 1)} {
		os.WriteFile(other, []byte(content), 0o600)
		if _, err := h.importProduction(other, never); err == nil {
			t.Errorf("imported: %.80s", content)
		}
	}

	// A file of the Windows version: no outputs in it, with a byte order mark; the public IP of this Mac stays.
	win := filepath.Join(stick, "Win.json")
	os.WriteFile(win, []byte("\xef\xbb\xbf"+`{"saved":"2026-12-26 14:00:00","srtPort":21101,"portMode":"single","latencyMs":200,"suffixes":["forward","talkback"],"acceptAny":false,"noOriginal":false,"slots":2,"places":[{"id":"cam","name":"","passIn":"","passFwd":"","auto":false,"source":2,"recvId":"","off":false},{"id":"","name":"","passIn":"","passFwd":"","auto":false,"source":0,"recvId":"","off":false}],"whip":{"enabled":false,"port":21102,"key":"","id":"","aacBitrate":160}}`), 0o600)
	if name, err := h.importProduction(win, never); err != nil || name != "Win" {
		t.Fatal("file of the Windows version:", name, err)
	}
	h.closed = true // no port is opened
	h.cfg.Production = "Win"
	p, err := readProduction(h.productionFile("Win"))
	if err != nil {
		t.Fatal(err)
	}
	if c, err := configOf(h.cfg, p); err != nil || c.PublicIP != "85.1.2.3" || c.Places[0].ID != "cam" || c.Slots != 2 {
		t.Fatalf("file of the Windows version: %+v %v", c, err)
	}
	if _, err := h.loadProduction(nil, "Win", true); err != nil && !strings.Contains(err.Error(), "bridge Mac itself") {
		t.Error(err)
	}
	h.cfg.SRTPort = 19011
	if _, err := h.loadProduction(nil, "Gala", true); err == nil {
		t.Error("remote access changed the port")
	}

	mux := http.NewServeMux()
	productionDialogs(mux, h, nil, func(save bool, title, start string) (string, error) {
		if save && start != h.cfg.Production+".json" {
			t.Error("save as starts at", start)
		}
		return "", nil
	}, never)
	for _, p := range []string{"/api/import-production", "/api/save-production-as"} {
		r := httptest.NewRequest("POST", p, strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		if mux.ServeHTTP(w, r); w.Code != 200 || !strings.Contains(w.Body.String(), `"path":""`) {
			t.Error("cancelled:", p, w.Code, w.Body)
		}
		if !localOnlyAPI(r) {
			t.Error("a file window can be opened over remote access:", p)
		}
	}
}
