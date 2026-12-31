package main

// The box on the left on macOS: CPU and memory of the Mac from the Mach host
// statistics, CPU and memory of the bridge from getrusage and task_info.

/*
#include <mach/mach.h>
#include <mach/mach_host.h>
#include <sys/sysctl.h>
#include <stdint.h>

// cpu_ticks: busy and total ticks of all cores since boot.
static int cpu_ticks(uint64_t *busy, uint64_t *total) {
	host_cpu_load_info_data_t info;
	mach_msg_type_number_t n = HOST_CPU_LOAD_INFO_COUNT;
	if (host_statistics(mach_host_self(), HOST_CPU_LOAD_INFO, (host_info_t)&info, &n) != KERN_SUCCESS) return -1;
	uint64_t user = info.cpu_ticks[CPU_STATE_USER], sys = info.cpu_ticks[CPU_STATE_SYSTEM],
		nice = info.cpu_ticks[CPU_STATE_NICE], idle = info.cpu_ticks[CPU_STATE_IDLE];
	*busy = user + sys + nice;
	*total = user + sys + nice + idle;
	return 0;
}

// mem_used: memory in use as Activity Monitor counts it (app + wired + compressed), and the total.
static int mem_used(uint64_t *used, uint64_t *total) {
	uint64_t memsize = 0;
	size_t len = sizeof(memsize);
	if (sysctlbyname("hw.memsize", &memsize, &len, NULL, 0) != 0) return -1;
	vm_statistics64_data_t vm;
	mach_msg_type_number_t n = HOST_VM_INFO64_COUNT;
	if (host_statistics64(mach_host_self(), HOST_VM_INFO64, (host_info64_t)&vm, &n) != KERN_SUCCESS) return -1;
	vm_size_t page = 0;
	host_page_size(mach_host_self(), &page);
	uint64_t app = (uint64_t)(vm.internal_page_count > vm.purgeable_count ? vm.internal_page_count - vm.purgeable_count : 0);
	*used = (app + vm.wire_count + vm.compressor_page_count) * (uint64_t)page;
	*total = memsize;
	return 0;
}

// self_resident: resident memory of this process.
static uint64_t self_resident(void) {
	mach_task_basic_info_data_t info;
	mach_msg_type_number_t n = MACH_TASK_BASIC_INFO_COUNT;
	if (task_info(mach_task_self(), MACH_TASK_BASIC_INFO, (task_info_t)&info, &n) != KERN_SUCCESS) return 0;
	return info.resident_size;
}
*/
import "C"

import (
	"runtime"
	"sync"
	"syscall"
	"time"
)

// SysState is what the box on the left shows about this Mac and the bridge itself.
type SysState struct {
	CPU     float64 `json:"cpu"`     // all cores of the Mac, percent
	ProcCPU float64 `json:"procCpu"` // the bridge, percent of all cores
	RAMPct  int     `json:"ramPct"`  // memory of the Mac in use, percent
	RAMGB   float64 `json:"ramGb"`   // memory of the Mac, total
	ProcMB  float64 `json:"procMb"`  // memory of the bridge (resident)
}

var (
	sysMu  sync.Mutex
	sysNow SysState
)

func procCPUTime() time.Duration {
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) != nil {
		return 0
	}
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

// watchSystem measures every two seconds; reading the result costs nothing.
func watchSystem() {
	var lastBusy, lastAll uint64
	var lastProc time.Duration
	var lastTime time.Time
	for {
		var busy, all C.uint64_t
		okCPU := C.cpu_ticks(&busy, &all) == 0
		proc := procCPUTime()
		now := time.Now()

		var st SysState
		if !lastTime.IsZero() {
			if d := uint64(all) - lastAll; okCPU && d > 0 {
				st.CPU = 100 * float64(uint64(busy)-lastBusy) / float64(d)
			}
			if wall := now.Sub(lastTime).Seconds(); wall > 0 {
				st.ProcCPU = 100 * (proc - lastProc).Seconds() / wall / float64(runtime.NumCPU())
			}
		}
		lastBusy, lastAll, lastProc, lastTime = uint64(busy), uint64(all), proc, now

		var used, total C.uint64_t
		if C.mem_used(&used, &total) == 0 && total > 0 {
			st.RAMPct = int(100 * float64(used) / float64(total))
			st.RAMGB = float64(total) / (1 << 30)
		}
		st.ProcMB = float64(C.self_resident()) / (1 << 20)
		sysMu.Lock()
		sysNow = st
		sysMu.Unlock()
		time.Sleep(2 * time.Second)
	}
}

func sysSnapshot() SysState {
	sysMu.Lock()
	defer sysMu.Unlock()
	return sysNow
}
