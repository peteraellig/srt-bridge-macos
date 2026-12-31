package main

// The system tile on macOS: CPU and memory of the Mac from the Mach host statistics, CPU time and memory of this
// program and its media processes from libproc, the network adapters from getifaddrs, the Apple GPU (load and
// memory in use) from the IOKit statistics of its accelerator, as Activity Monitor shows them.

/*
#cgo LDFLAGS: -framework IOKit -framework CoreFoundation
#include <mach/mach.h>
#include <mach/mach_host.h>
#include <mach/mach_time.h>
#include <sys/sysctl.h>
#include <sys/socket.h>
#include <net/if.h>
#include <net/if_dl.h>
#include <net/if_types.h>
#include <ifaddrs.h>
#include <libproc.h>
#include <stdio.h>
#include <string.h>
#include <stdint.h>
#include <stdlib.h>
#include <IOKit/IOKitLib.h>
#include <CoreFoundation/CoreFoundation.h>

static int cpu_ticks(uint64_t *idle, uint64_t *total) {
	host_cpu_load_info_data_t info;
	mach_msg_type_number_t n = HOST_CPU_LOAD_INFO_COUNT;
	if (host_statistics(mach_host_self(), HOST_CPU_LOAD_INFO, (host_info_t)&info, &n) != KERN_SUCCESS) return -1;
	uint64_t user = info.cpu_ticks[CPU_STATE_USER], sys = info.cpu_ticks[CPU_STATE_SYSTEM],
		nice = info.cpu_ticks[CPU_STATE_NICE], idl = info.cpu_ticks[CPU_STATE_IDLE];
	*idle = idl;
	*total = user + sys + nice + idl;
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

// proc_use: CPU time (ns) and resident memory of one process.
static int proc_use(int pid, uint64_t *cpu_ns, uint64_t *resident) {
	struct proc_taskinfo ti;
	if (proc_pidinfo(pid, PROC_PIDTASKINFO, 0, &ti, sizeof ti) != sizeof ti) return -1;
	static mach_timebase_info_data_t tb;
	if (tb.denom == 0) mach_timebase_info(&tb);
	// pti_total_* count Mach time units (nanoseconds on Intel, 41.67 ns ticks on Apple silicon).
	*cpu_ns = (ti.pti_total_user + ti.pti_total_system) * tb.numer / tb.denom;
	*resident = ti.pti_resident_size;
	return 0;
}

static int child_pids(int pid, int *out, int max) {
	int n = proc_listchildpids(pid, out, max * (int)sizeof(int));
	return n < 0 ? 0 : (n > max ? max : n);
}

// One network adapter: hardware (Ethernet type), up and running. The counters of if_data are 32 bits wide;
// the Go side takes differences modulo 2^32.
typedef struct { char name[32]; uint32_t in, out, errs, drops; uint64_t baud; } netif;
static int net_list(netif *out, int max) {
	struct ifaddrs *list, *a;
	if (getifaddrs(&list) != 0) return 0;
	int n = 0;
	for (a = list; a && n < max; a = a->ifa_next) {
		if (!a->ifa_addr || a->ifa_addr->sa_family != AF_LINK || !a->ifa_data) continue;
		if ((a->ifa_flags & (IFF_UP | IFF_RUNNING)) != (IFF_UP | IFF_RUNNING) || (a->ifa_flags & IFF_LOOPBACK)) continue;
		struct sockaddr_dl *dl = (struct sockaddr_dl *)a->ifa_addr;
		if (dl->sdl_type != IFT_ETHER) continue;
		struct if_data *d = (struct if_data *)a->ifa_data;
		if (d->ifi_ibytes == 0 && d->ifi_obytes == 0) continue; // never used (Thunderbolt bridge members, AWDL idle)
		strncpy(out[n].name, a->ifa_name, sizeof out[n].name - 1);
		out[n].name[sizeof out[n].name - 1] = 0;
		out[n].in = d->ifi_ibytes; out[n].out = d->ifi_obytes;
		out[n].errs = d->ifi_ierrors + d->ifi_oerrors; out[n].drops = d->ifi_iqdrops;
		out[n].baud = d->ifi_baudrate;
		n++;
	}
	freeifaddrs(list);
	return n;
}

static int64_t dict_int(CFDictionaryRef d, const char *key) {
	CFStringRef k = CFStringCreateWithCString(NULL, key, kCFStringEncodingUTF8);
	CFNumberRef v = (CFNumberRef)CFDictionaryGetValue(d, k);
	CFRelease(k);
	int64_t x = -1;
	if (v && CFGetTypeID(v) == CFNumberGetTypeID()) CFNumberGetValue(v, kCFNumberSInt64Type, &x);
	return x;
}

// gpu_stats: the first accelerator (the Apple GPU): load in percent, memory in use (bytes), its name with the core
// count ("Apple M4 GPU · 10 cores"). The media engine (VideoToolbox) has no public load counter.
static int gpu_stats(int64_t *util, int64_t *mem, char *name, int nameLen) {
	io_iterator_t it;
	if (IOServiceGetMatchingServices(kIOMainPortDefault, IOServiceMatching("IOAccelerator"), &it) != KERN_SUCCESS) return -1;
	io_object_t s = IOIteratorNext(it);
	IOObjectRelease(it);
	if (!s) return -1;
	int ok = -1;
	CFMutableDictionaryRef props = NULL;
	if (IORegistryEntryCreateCFProperties(s, &props, kCFAllocatorDefault, 0) == KERN_SUCCESS && props) {
		CFDictionaryRef perf = (CFDictionaryRef)CFDictionaryGetValue(props, CFSTR("PerformanceStatistics"));
		if (perf && CFGetTypeID(perf) == CFDictionaryGetTypeID()) {
			*util = dict_int(perf, "Device Utilization %");
			*mem = dict_int(perf, "In use system memory");
			ok = 0;
		}
		name[0] = 0;
		CFStringRef model = (CFStringRef)CFDictionaryGetValue(props, CFSTR("model"));
		if (model && CFGetTypeID(model) == CFStringGetTypeID()) CFStringGetCString(model, name, nameLen, kCFStringEncodingUTF8);
		int64_t cores = dict_int(props, "gpu-core-count");
		if (name[0] && cores > 0) {
			size_t n = strlen(name);
			snprintf(name + n, nameLen - n, " GPU · %lld cores", (long long)cores);
		}
		CFRelease(props);
	}
	IOObjectRelease(s);
	return ok;
}
*/
import "C"

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"
)

func (s *sysMonitor) gpuLoop() {}

// Graphics cards are listed only on Windows (explainProbe names a missing NVIDIA or Intel card there).
type adapter struct{}

func adapters() []adapter { return nil }

func explainProbe(p *Probe, list []adapter) {}

func cpuName() string {
	if v, err := syscall.Sysctl("machdep.cpu.brand_string"); err == nil && v != "" {
		return v
	}
	return "CPU"
}

// processTree lists this process and everything it started (media processes).
func processTree() []int {
	list := []int{os.Getpid()}
	var buf [256]C.int
	for i := 0; i < len(list) && len(list) < 256; i++ {
		n := int(C.child_pids(C.int(list[i]), &buf[0], C.int(len(buf))))
		for _, c := range buf[:n] {
			if c > 0 {
				list = append(list, int(c))
			}
		}
	}
	return list
}

// adapterNames: "en0" -> "Ethernet", "Wi-Fi", "Thunderbolt Ethernet Slot 1" (networksetup, read once).
func adapterNames() map[string]string {
	names := map[string]string{}
	out, err := exec.Command("/usr/sbin/networksetup", "-listallhardwareports").Output()
	if err != nil {
		return names
	}
	port := ""
	for _, line := range strings.Split(string(out), "\n") {
		if v, ok := strings.CutPrefix(line, "Hardware Port: "); ok {
			port = v
		} else if v, ok := strings.CutPrefix(line, "Device: "); ok && port != "" {
			names[v] = port
		}
	}
	return names
}

type macNet struct{ in, out, errs, drops uint32 }

func (s *sysMonitor) loop() {
	name := cpuName()
	ports := adapterNames()
	var lastIdle, lastTotal C.uint64_t
	C.cpu_ticks(&lastIdle, &lastTotal)
	lastProc := map[int]uint64{}
	lastNet, firstNet := map[string]macNet{}, map[string]macNet{}
	last := time.Now()
	ncpu := float64(runtime.NumCPU())
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for range tick.C {
		now := time.Now()
		secs := now.Sub(last).Seconds()
		last = now
		st := &SysStats{CPUName: name, Threads: runtime.NumCPU()}

		var idle, total C.uint64_t
		if C.cpu_ticks(&idle, &total) == 0 && total > lastTotal {
			busy := uint64(total - lastTotal)
			st.CPU = 100 * float64(busy-min(uint64(idle-lastIdle), busy)) / float64(busy)
			lastIdle, lastTotal = idle, total
		}

		var appNs uint64
		cur := map[int]uint64{}
		for _, pid := range processTree() {
			var cpu, mem C.uint64_t
			if C.proc_use(C.int(pid), &cpu, &mem) != 0 {
				continue
			}
			cur[pid] = uint64(cpu)
			st.AppMem += uint64(mem)
			if before, had := lastProc[pid]; had && uint64(cpu) >= before {
				appNs += uint64(cpu) - before
			}
		}
		lastProc = cur
		if secs > 0 {
			st.AppCPU = min(100, 100*float64(appNs)/1e9/secs/ncpu)
		}
		var used, all C.uint64_t
		if C.mem_used(&used, &all) == 0 {
			st.MemUsed, st.MemAll = uint64(used), uint64(all)
		}

		var nets [32]C.netif
		n := int(C.net_list(&nets[0], C.int(len(nets))))
		for _, x := range nets[:n] {
			ifname := C.GoString(&x.name[0])
			c := macNet{uint32(x.in), uint32(x.out), uint32(x.errs), uint32(x.drops)}
			if _, had := firstNet[ifname]; !had {
				firstNet[ifname] = c
			}
			adapter := ports[ifname]
			if adapter == "" {
				adapter = ifname
			}
			ns := NetStats{Name: ifname, Adapter: adapter, LinkMbps: float64(x.baud) / 1e6,
				Errors: uint64(c.errs - firstNet[ifname].errs), Discards: uint64(c.drops - firstNet[ifname].drops)}
			if before, had := lastNet[ifname]; had && secs > 0 {
				ns.InMbps = float64(c.in-before.in) * 8 / 1e6 / secs // modulo 2^32: the counters wrap
				ns.OutMbps = float64(c.out-before.out) * 8 / 1e6 / secs
			}
			lastNet[ifname] = c
			st.Nets = append(st.Nets, ns)
		}

		var util, gmem C.int64_t
		var gname [128]C.char
		if C.gpu_stats(&util, &gmem, &gname[0], C.int(len(gname))) == 0 {
			g := GPUStats{Source: "apple", Name: C.GoString(&gname[0]), Util: float64(util), Enc: -1, Dec: -1, Copy: -1,
				MemUsed: -1, MemAll: -1, Temp: -1, Power: -1}
			if g.Name == "" {
				g.Name = "Apple GPU"
			}
			if util < 0 {
				g.Util = -1
			}
			if gmem >= 0 {
				g.MemUsed = float64(gmem) / (1 << 20) // shared with the system: no total of its own
			}
			st.GPUs = append(st.GPUs, g)
		}
		s.current.Store(st)
	}
}
