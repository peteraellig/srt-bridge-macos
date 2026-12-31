package main

// Productions: named copies of the setup of the bridge, one JSON file each in
// the folder "productions" next to config.json (in the app and in the
// development copy alike: ~/Library/Application Support/SRTBridge/productions).
// The files can be copied to another Mac. config.json always holds the current
// settings, with or without a production; at the start the bridge takes up
// what it had when it ended.
//
// A production holds the signals (stream IDs, names, passphrases, matrix),
// ports, latency, forward suffixes, the WHIP input and, only on the Mac, the
// outputs of Bridge Output (OMT, NDI or SDI per signal, with their names). What
// belongs to the place or this Mac stays: the public IP, the interface address,
// remote access, the key of the data channel, start at login and where the
// programs are. The files are the same as those of the Windows version.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"
)

// ProductionOut is the output of one signal in Bridge Output.
type ProductionOut struct {
	Out  string `json:"out"`  // "off", "omt", "ndi", "sdi:<port key>" or "sdi:<port key>:i"
	Name string `json:"name"` // name of the output on the network
}

type Production struct {
	Saved      string          `json:"saved"`
	SRTPort    int             `json:"srtPort"`
	PortMode   string          `json:"portMode"`
	LatencyMs  int             `json:"latencyMs"`
	Suffixes   []string        `json:"suffixes"`
	AcceptAny  bool            `json:"acceptAny"`
	NoOriginal bool            `json:"noOriginal"`
	Slots      int             `json:"slots"`
	Places     []Place         `json:"places"`
	Whip       WhipConfig      `json:"whip"`              // without the program path
	Outputs    []ProductionOut `json:"outputs,omitempty"` // one per signal; none = Bridge Output was not known when it was saved
}

// ProductionState is what the interface shows.
type ProductionState struct {
	List    []string `json:"list"`
	Current string   `json:"current"` // the production last saved or loaded
	Changed bool     `json:"changed"` // the settings differ from that file
	Folder  string   `json:"folder"`
}

func (h *Hub) productionDir() string { return filepath.Join(filepath.Dir(h.cfgPath), "productions") }

func (h *Hub) productionFile(name string) string {
	return filepath.Join(h.productionDir(), name+".json")
}

// productionName checks a name that becomes a file name.
func productionName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("enter a name for the production")
	}
	if len([]rune(name)) > 60 {
		return "", errors.New("the name is longer than 60 characters")
	}
	if strings.ContainsAny(name, `/\:`) || strings.IndexFunc(name, func(c rune) bool { return c < 32 || c == 0x7f }) >= 0 {
		return "", errors.New(`the name must not contain / \ : or control characters`)
	}
	if strings.HasPrefix(name, ".") {
		return "", errors.New("the name must not start with a dot")
	}
	return name, nil
}

// productionOf is the part of the configuration a production holds.
func productionOf(c *Config) Production {
	p := Production{SRTPort: c.SRTPort, PortMode: c.PortMode, LatencyMs: c.LatencyMs,
		Suffixes: append([]string(nil), c.Suffixes...), AcceptAny: c.AcceptAny, NoOriginal: c.NoOriginal,
		Slots: c.Slots, Whip: c.Whip}
	p.Whip.Path = ""
	for _, pl := range c.Places {
		p.Places = append(p.Places, *pl)
	}
	return p
}

func readProduction(path string) (Production, error) {
	var p Production
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return p, errors.New("this production is not there any more")
		}
		return p, err
	}
	if len(b) > 1<<20 {
		return p, errors.New("the file is too large for a production")
	}
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	var is struct { // any JSON file can be read as a production with empty values
		SRTPort *int              `json:"srtPort"`
		Places  []json.RawMessage `json:"places"`
	}
	if json.Unmarshal(b, &is) != nil || is.SRTPort == nil || len(is.Places) == 0 {
		return p, fmt.Errorf("%q is not a production of SRT Bridge", filepath.Base(path))
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return p, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return p, nil
}

// configOf builds the configuration a production asks for on top of the
// present one (what belongs to this Mac stays), and checks it.
func configOf(now *Config, p Production) (Config, error) {
	next := *now
	next.SRTPort, next.PortMode, next.LatencyMs = p.SRTPort, p.PortMode, p.LatencyMs
	next.Suffixes, next.AcceptAny, next.NoOriginal, next.Slots = p.Suffixes, p.AcceptAny, p.NoOriginal, p.Slots
	path := now.Whip.Path
	next.Whip = p.Whip
	next.Whip.Path = path
	next.Places = nil
	for _, pl := range p.Places {
		pl := pl
		next.Places = append(next.Places, &pl)
	}
	if p.PortMode == "" {
		next.PortMode = modeSingle
	}
	if next.PortMode != modeSingle && next.PortMode != modeSignal {
		return next, errors.New("unknown port mode")
	}
	if next.Slots < 1 || next.Slots > maxSlots {
		return next, fmt.Errorf("the number of signals must be between 1 and %d", maxSlots)
	}
	if len(next.Places) > next.Slots {
		return next, fmt.Errorf("%d signals listed, but the number of signals is %d", len(next.Places), next.Slots)
	}
	if next.LatencyMs < 20 || next.LatencyMs > 8000 {
		return next, errors.New("the latency must be between 20 and 8000 ms")
	}
	if why := checkPorts(next.SRTPort, next.Slots, next.PortMode); why != "" {
		return next, errors.New(why)
	}
	if err := checkWhipKey(next.Whip.Key); err != nil {
		return next, err
	}
	next.Suffixes = cleanSuffixes(next.Suffixes)
	seen := map[string]int{}
	for i, pl := range next.Places {
		for _, id := range []string{pl.ID, pl.RecvID} {
			if id == "" {
				continue
			}
			if why := checkPlaceID(id, next.Suffixes); why != "" {
				return next, fmt.Errorf("signal %d: %s", i+1, why)
			}
			if j, ok := seen[id]; ok {
				return next, fmt.Errorf("signals %d and %d both use the stream ID %q", j, i+1, id)
			}
			seen[id] = i + 1
		}
		for _, pass := range []string{pl.PassIn, pl.PassFwd} {
			if why := checkPassphrase(pass); why != "" {
				return next, fmt.Errorf("signal %d: %s", i+1, why)
			}
		}
	}
	if next.whipOn() {
		if err := next.checkWhipPort(next.Whip.Port); err != nil {
			return next, err
		}
	}
	next.normalize() // fills missing signals, drops a matrix source that is not there
	return next, nil
}

// ---- the outputs of Bridge Output ----

// outputConfigPath: Bridge Output keeps its settings next to the bridge's config.json.
func (h *Hub) outputConfigPath() string {
	return filepath.Join(filepath.Dir(h.cfgPath), "output-config.json")
}

// currentOutputs: what Bridge Output does with each of the first n signals: from
// the running program, else from its settings file; nil when neither is known.
func currentOutputs(o *Output, cfgFile string, n int) []ProductionOut {
	if o != nil {
		if st := o.status(); st.Running && len(st.State) > 0 {
			var s struct {
				Signals []struct {
					Slot    int    `json:"slot"`
					Out     string `json:"out"`
					OutName string `json:"outName"`
				} `json:"signals"`
			}
			if json.Unmarshal(st.State, &s) == nil && len(s.Signals) > 0 {
				outs := make([]ProductionOut, n)
				for i := range outs {
					outs[i] = ProductionOut{"off", fmt.Sprintf("SRT Bridge %d", i+1)}
				}
				for _, g := range s.Signals {
					if g.Slot >= 1 && g.Slot <= n {
						outs[g.Slot-1] = ProductionOut{g.Out, g.OutName}
					}
				}
				return outs
			}
		}
	}
	b, err := os.ReadFile(cfgFile)
	if err != nil {
		return nil
	}
	var c struct {
		Outs  []string `json:"outs"`
		Names []string `json:"names"`
	}
	if json.Unmarshal(b, &c) != nil {
		return nil
	}
	outs := make([]ProductionOut, n)
	for i := range outs {
		outs[i] = ProductionOut{"off", fmt.Sprintf("SRT Bridge %d", i+1)}
		if i < len(c.Outs) && c.Outs[i] != "" {
			outs[i].Out = c.Outs[i]
		}
		if i < len(c.Names) && strings.TrimSpace(c.Names[i]) != "" {
			outs[i].Name = strings.TrimSpace(c.Names[i])
		}
	}
	return outs
}

// applyOutputs hands the outputs to Bridge Output: to the running program,
// else into its settings file, which it reads when it starts.
func applyOutputs(o *Output, cfgFile string, want []ProductionOut) error {
	if len(want) == 0 {
		return nil
	}
	if o != nil && o.status().Running {
		have := currentOutputs(o, cfgFile, len(want))
		var todo []int
		for i := range want {
			if have == nil || i >= len(have) || have[i] != want[i] {
				todo = append(todo, i)
			}
		}
		// Names must stay unique at every step: a name still used by another
		// signal is taken on the second round, once that signal has its new one.
		var last error
		for round := 0; round < 3 && len(todo) > 0; round++ {
			var again []int
			for _, i := range todo {
				body, _ := json.Marshal(map[string]any{"slot": i + 1, "out": want[i].Out, "name": want[i].Name})
				if err := o.setOut(body); err != nil {
					last = fmt.Errorf("Bridge Output, signal %d: %w", i+1, err)
					again = append(again, i)
				}
			}
			todo = again
		}
		if len(todo) > 0 {
			return last
		}
		return nil
	}
	c := map[string]any{}
	if b, err := os.ReadFile(cfgFile); err == nil {
		json.Unmarshal(b, &c)
	}
	outs, names := make([]string, len(want)), make([]string, len(want))
	for i, w := range want {
		outs[i], names[i] = w.Out, w.Name
	}
	if old, ok := c["outs"].([]any); ok { // signals the production does not cover stay as they are
		for i := len(want); i < len(old); i++ {
			s, _ := old[i].(string)
			outs = append(outs, s)
		}
	}
	if old, ok := c["names"].([]any); ok {
		for i := len(want); i < len(old); i++ {
			s, _ := old[i].(string)
			names = append(names, s)
		}
	}
	c["outs"], c["names"] = outs, names
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(cfgFile+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(cfgFile+".tmp", cfgFile)
}

// ---- the hub ----

func (h *Hub) productionState(o *Output) ProductionState {
	h.mu.Lock()
	st := ProductionState{List: []string{}, Current: h.cfg.Production, Folder: h.productionDir()}
	now := productionOf(h.cfg)
	outFile := h.outputConfigPath()
	h.mu.Unlock()
	files, _ := os.ReadDir(st.Folder)
	for _, f := range files {
		if n := f.Name(); !f.IsDir() && strings.EqualFold(filepath.Ext(n), ".json") && !strings.HasPrefix(n, ".") {
			st.List = append(st.List, n[:len(n)-5])
		}
	}
	sort.Slice(st.List, func(a, b int) bool { return strings.ToLower(st.List[a]) < strings.ToLower(st.List[b]) })
	if st.Current == "" {
		return st
	}
	stored, err := readProduction(filepath.Join(st.Folder, st.Current+".json"))
	if err != nil {
		st.Changed = true
		return st
	}
	outs := stored.Outputs
	stored.Saved, stored.Outputs = "", nil
	if stored.PortMode == "" {
		stored.PortMode = modeSingle
	}
	stored.Suffixes = cleanSuffixes(stored.Suffixes)
	for len(stored.Places) < stored.Slots {
		stored.Places = append(stored.Places, Place{})
	}
	st.Changed = !reflect.DeepEqual(now, stored)
	if !st.Changed && len(outs) > 0 {
		if have := currentOutputs(o, outFile, len(outs)); have != nil {
			st.Changed = !reflect.DeepEqual(have, outs)
		}
	}
	return st
}

// writeProduction stores the present setup in a file.
func (h *Hub) writeProduction(o *Output, path string) error {
	h.mu.Lock()
	p := productionOf(h.cfg)
	outFile := h.outputConfigPath()
	h.mu.Unlock()
	p.Outputs = currentOutputs(o, outFile, p.Slots)
	p.Saved = time.Now().Format("2006-01-02 15:04:05")
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(path, b, true)
}

func (h *Hub) saveProduction(o *Output, name string) error {
	name, err := productionName(name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(h.productionDir(), 0o700); err != nil {
		return err
	}
	if err := h.writeProduction(o, h.productionFile(name)); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	next := *h.cfg
	next.Production = name
	if err := h.commitLocked(next); err != nil {
		return err
	}
	h.eventf("production %q saved", name)
	return nil
}

// saveAsStart is the name the window «Save as» offers. It has no folder: the window is for other places than the list,
// and macOS begins where the last file was.
func (h *Hub) saveAsStart() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cfg.Production == "" {
		return "production.json"
	}
	return h.cfg.Production + ".json"
}

// saveProductionAs stores the setup where the window «Save as» says. In the folder of the list it becomes the present
// production; anywhere else (a USB stick) only the file is written, and list and present production stay.
func (h *Hub) saveProductionAs(o *Output, path string) (name string, listed bool, err error) {
	if !strings.EqualFold(filepath.Ext(path), ".json") {
		path += ".json"
		if _, err := os.Stat(path); err == nil { // the window has asked about the name without the ending
			return "", false, fmt.Errorf("%q exists already, choose it in the window to replace it", filepath.Base(path))
		}
	}
	name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if sameFolder(filepath.Dir(path), h.productionDir()) {
		return name, true, h.saveProduction(o, name)
	}
	return name, false, h.writeProduction(o, path)
}

// importProduction copies a production file into the list, without loading it. replace is asked when the name is
// taken; "" = not replaced.
func (h *Hub) importProduction(path string, replace func(name string) bool) (string, error) {
	name, err := productionName(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	if err != nil {
		return "", err
	}
	if sameFolder(filepath.Dir(path), h.productionDir()) {
		return "", fmt.Errorf("%q is in the list already", name)
	}
	p, err := readProduction(path)
	if err != nil {
		return "", err
	}
	h.mu.Lock()
	_, err = configOf(h.cfg, p)
	h.mu.Unlock()
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	to := h.productionFile(name)
	if _, err := os.Stat(to); err == nil && !replace(name) {
		return "", nil
	}
	if err := os.MkdirAll(h.productionDir(), 0o700); err != nil {
		return "", err
	}
	return name, writeFile(to, b, true)
}

// loadProduction takes over a stored setup. Every device is disconnected and
// reconnects on its own, under the new stream IDs and ports. It says whether the
// WHIP input must start again. remote: over remote access the port must stay,
// it is the port of the viewer too.
func (h *Hub) loadProduction(o *Output, name string, remote bool) (whipChanged bool, err error) {
	name, err = productionName(name)
	if err != nil {
		return false, err
	}
	p, err := readProduction(h.productionFile(name))
	if err != nil {
		return false, err
	}
	h.mu.Lock()
	if remote && (p.SRTPort != h.cfg.SRTPort || (p.PortMode != "" && p.PortMode != h.cfg.PortMode)) {
		h.mu.Unlock()
		return false, errors.New("this production has another port or port mode; it can only be loaded on the bridge Mac itself")
	}
	next, err := configOf(h.cfg, p)
	if err != nil {
		h.mu.Unlock()
		return false, fmt.Errorf("%s: %w", name, err)
	}
	next.Production = name
	whipChanged = next.Whip != h.cfg.Whip
	oldSlots := len(h.rt)
	if err := h.commitLocked(next); err != nil {
		h.mu.Unlock()
		return false, err
	}
	for i := 0; i < oldSlots; i++ {
		h.detachLocked(i)
	}
	for len(h.rt) < next.Slots {
		h.rt = append(h.rt, newPlaceRT())
	}
	h.rt = h.rt[:next.Slots]
	h.rejected = nil
	h.rebuildLocked()
	h.stopLocked()
	h.startLocked()
	h.eventf("production %q loaded: every device reconnects", name)
	outFile := h.outputConfigPath()
	h.mu.Unlock()
	if err := applyOutputs(o, outFile, p.Outputs); err != nil {
		return whipChanged, fmt.Errorf("%q loaded, but %w", name, err)
	}
	return whipChanged, nil
}

func (h *Hub) deleteProduction(name string) error {
	name, err := productionName(name)
	if err != nil {
		return err
	}
	if err := os.Remove(h.productionFile(name)); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errors.New("this production is not there any more")
		}
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.eventf("production %q deleted", name)
	if strings.EqualFold(h.cfg.Production, name) {
		next := *h.cfg
		next.Production = ""
		return h.commitLocked(next)
	}
	return nil
}
