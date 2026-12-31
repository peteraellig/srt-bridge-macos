package main

import (
	"sync"
	"sync/atomic"
	"time"
)

// SysStats is the system tile: sampled once a second.
type SysStats struct {
	CPUName string     `json:"cpu_name"`
	Threads int        `json:"threads"`
	CPU     float64    `json:"cpu"`     // whole PC, percent
	AppCPU  float64    `json:"app_cpu"` // this program with its child processes (media, window), percent of the whole PC
	MemUsed uint64     `json:"mem_used"`
	MemAll  uint64     `json:"mem_total"`
	AppMem  uint64     `json:"app_mem"` // working sets of this program and its children
	GPUs    []GPUStats `json:"gpus"`
	Nets    []NetStats `json:"nets"` // physical adapters that are up
}

// GPUStats comes from nvidia-smi (NVIDIA) or from the Windows counters (every other card, see gpuwin_windows.go);
// on macOS from the IOKit statistics of the Apple GPU (sysstats_darwin.go).
// A value of -1 means it is not reported.
type GPUStats struct {
	Source  string  `json:"source"` // "nvidia", "windows" or "apple"
	Vendor  uint32  `json:"vendor"`
	Copy    float64 `json:"copy"` // copy engine, Windows counters only
	Name    string  `json:"name"`
	Util    float64 `json:"util"`
	Enc     float64 `json:"enc"`
	Dec     float64 `json:"dec"`
	MemUsed float64 `json:"mem_used_mb"`
	MemAll  float64 `json:"mem_total_mb"`
	Temp    float64 `json:"temp"`
	Power   float64 `json:"power_w"`
}

// NetStats: errors and discards count from program start, so old history does not alarm anybody.
type NetStats struct {
	Name     string  `json:"name"`
	Adapter  string  `json:"adapter"`
	LinkMbps float64 `json:"link_mbps"`
	InMbps   float64 `json:"in_mbps"`
	OutMbps  float64 `json:"out_mbps"`
	Errors   uint64  `json:"errors"`
	Discards uint64  `json:"discards"`
}

type sysMonitor struct {
	current atomic.Pointer[SysStats]
	gpuMu   sync.Mutex
	gpus    map[int]GPUStats
	gpuAt   time.Time
}

func startSysMonitor() *sysMonitor {
	s := &sysMonitor{gpus: map[int]GPUStats{}}
	go s.gpuLoop()
	go s.loop()
	return s
}
