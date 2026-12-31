package main

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// piperPaths finds piper.exe and the voice: next to the program (installed), or in third_party of the working copy.
func piperPaths() (exe, model string, err error) {
	dir := exeDir()
	for _, root := range []string{filepath.Join(dir, "piper"), filepath.Join(dir, "..", "third_party", "piper")} {
		exe, model = filepath.Join(root, "piper.exe"), filepath.Join(root, "voices", speechVoice+".onnx")
		if fileExists(exe) && fileExists(model) && fileExists(model+".json") {
			return exe, model, nil
		}
	}
	return "", "", errors.New("Piper (piper.exe and the voice " + speechVoice + ") not found next to the program")
}

// synthesize writes the spoken text as a WAV file (16-bit PCM) to out.
func synthesize(text, out string) error {
	exe, model, err := piperPaths()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "--model", model, "--output_file", out)
	cmd.Dir = filepath.Dir(exe) // piper finds espeak-ng-data in its working directory
	cmd.Stdin = strings.NewReader(text + "\n")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	msg, err := cmd.CombinedOutput()
	if err != nil || !fileExists(out) {
		lines := strings.Split(strings.TrimSpace(string(msg)), "\n")
		return fmt.Errorf("Piper failed: %v %s", err, strings.TrimSpace(lines[len(lines)-1]))
	}
	return nil
}
