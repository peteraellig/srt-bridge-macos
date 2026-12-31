package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// synthesize writes the spoken text as a WAV file (16-bit PCM) to out. Piper (folder "piper" next to the program or
// in third_party of the working copy, program "piper") when it is there, else the voice of macOS itself ("say", the
// system voice set in System Settings > Accessibility > Spoken Content).
func synthesize(text, out string) error {
	dir := exeDir()
	for _, root := range []string{filepath.Join(dir, "piper"), filepath.Join(dir, "..", "third_party", "piper"), filepath.Join("third_party", "piper")} {
		exe, model := filepath.Join(root, "piper"), filepath.Join(root, "voices", speechVoice+".onnx")
		if !fileExists(exe) || !fileExists(model) {
			continue
		}
		cmd := exec.Command(exe, "--model", model, "--output_file", out)
		cmd.Dir = root
		cmd.Stdin = strings.NewReader(text + "\n")
		if msg, err := cmd.CombinedOutput(); err != nil || !fileExists(out) {
			lines := strings.Split(strings.TrimSpace(string(msg)), "\n")
			return fmt.Errorf("Piper failed: %v %s", err, strings.TrimSpace(lines[len(lines)-1]))
		}
		return nil
	}
	cmd := exec.Command("/usr/bin/say", "--file-format=WAVE", "--data-format=LEI16@24000", "-o", out, "--", text)
	if msg, err := cmd.CombinedOutput(); err != nil || !fileExists(out) {
		return fmt.Errorf("macOS speech (say) failed: %v %s", err, strings.TrimSpace(string(msg)))
	}
	return nil
}
