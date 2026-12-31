package main

import (
	"os/exec"
	"strconv"
	"strings"
)

// sentByProcess: bytes each of these processes has sent over the network
// (OMT and NDI together), as macOS counts them (nettop, one sample). nil when
// it cannot be read: then the OMT figure of the decoder is used.
func sentByProcess(pids []int) map[int]int64 {
	if len(pids) == 0 {
		return nil
	}
	out, err := exec.Command("/usr/bin/nettop", "-P", "-L", "1", "-x", "-J", "bytes_out").Output()
	if err != nil {
		return nil
	}
	want := map[int]bool{}
	for _, p := range pids {
		want[p] = true
	}
	result := map[int]int64{}
	// Lines: "name.pid,bytes_out,"
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Split(line, ",")
		if len(fields) < 2 {
			continue
		}
		dot := strings.LastIndexByte(fields[0], '.')
		if dot < 0 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0][dot+1:])
		n, err2 := strconv.ParseInt(fields[1], 10, 64)
		if err1 == nil && err2 == nil && want[pid] {
			result[pid] = n
		}
	}
	return result
}
