package main

// The system tile on macOS: CPU and memory of the Mac from the Mach host statistics, CPU and memory of this program and
// its media processes from proc_pid_rusage, the network adapters from getifaddrs, the GPU load from IOKit (the
// IOAccelerator statistics Activity Monitor shows too). The load of the media engine (VideoToolbox) has no public counter.

/*
#cgo LDFLAGS: -framework IOKit -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <IOKit/IOKitLib.h>
#include <mach/mach.h>
#include <mach/mach_host.h>
#include <mach/mach_time.h>
#include <sys/sysctl.h>
#include <sys/types.h>
#include <sys/socket.h>
#include <net/if.h>
#include <net/if_media.h>
#include <sys/ioctl.h>
#include <unistd.h>
#include <ifaddrs.h>
#include <libproc.h>
#include <stdint.h>
#include <string.h>
#include <stdlib.h>

static int cpu_ticks(uint64_t *idle, uint64_t *total) {
	host_cpu_load_info_data_t info;
	mach_msg_type_number_t n = HOST_CPU_LOAD_INFO_COUNT;
	if (host_statistics(mach_host_self(), HOST_CPU_LOAD_INFO, (host_info_t)&info, &n) != KERN_SUCCESS) return -1;
	uint64_t user = info.cpu_ticks[CPU_STATE_USER], sys = info.cpu_ticks[CPU_STATE_SYSTEM],
		nice = info.cpu_ticks[CPU_STATE_NICE], id = info.cpu_ticks[CPU_STATE_IDLE];
	*idle = id;
	*total = user + sys + nice + id;
	return 0;
}

// memory in use as Activity Monitor counts it (app + wired + compressed), and the total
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

// CPU time in ns and the physical footprint of one process
static int proc_use(int pid, uint64_t *cpu, uint64_t *mem) {
	struct rusage_info_v4 ri;
	if (proc_pid_rusage(pid, RUSAGE_INFO_V4, (rusage_info_t *)&ri) != 0) return -1;
	*cpu = ri.ri_user_time + ri.ri_system_time; // mach absolute time units (ns on Intel, ticks on Apple Silicon)
	*mem = ri.ri_phys_footprint;
	return 0;
}

// 1 = the adapter has a link ("status: active" in ifconfig), 0 = no cable or no network, 1 when it does not say
static int link_active(const char *name) {
	int fd = socket(AF_INET, SOCK_DGRAM, 0);
	if (fd < 0) return 1;
	struct ifmediareq m;
	memset(&m, 0, sizeof m);
	strlcpy(m.ifm_name, name, sizeof m.ifm_name);
	int r = ioctl(fd, SIOCGIFMEDIA, &m);
	close(fd);
	if (r != 0 || !(m.ifm_status & IFM_AVALID)) return 1;
	return (m.ifm_status & IFM_ACTIVE) ? 1 : 0;
}

// The first GPU (IOAccelerator): "Device Utilization %", memory in use, model and core count. 0 = found.
static long long dict_num(CFDictionaryRef d, const char *key) {
	CFStringRef k = CFStringCreateWithCString(NULL, key, kCFStringEncodingUTF8);
	CFNumberRef n = (CFNumberRef)CFDictionaryGetValue(d, k);
	CFRelease(k);
	long long v = -1;
	if (n && CFGetTypeID(n) == CFNumberGetTypeID()) CFNumberGetValue(n, kCFNumberLongLongType, &v);
	return v;
}
static int gpu_stats(int *util, long long *mem, char *model, int size, int *cores) {
	io_iterator_t it;
	if (IOServiceGetMatchingServices(kIOMainPortDefault, IOServiceMatching("IOAccelerator"), &it) != KERN_SUCCESS) return -1;
	int found = -1;
	io_object_t s;
	while (found != 0 && (s = IOIteratorNext(it))) {
		CFMutableDictionaryRef props = NULL;
		if (IORegistryEntryCreateCFProperties(s, &props, kCFAllocatorDefault, 0) == KERN_SUCCESS && props) {
			CFDictionaryRef perf = (CFDictionaryRef)CFDictionaryGetValue(props, CFSTR("PerformanceStatistics"));
			if (perf && CFGetTypeID(perf) == CFDictionaryGetTypeID()) {
				*util = (int)dict_num(perf, "Device Utilization %");
				*mem = dict_num(perf, "In use system memory");
				*cores = (int)dict_num(props, "gpu-core-count");
				model[0] = 0;
				CFStringRef m = (CFStringRef)CFDictionaryGetValue(props, CFSTR("model"));
				if (m && CFGetTypeID(m) == CFStringGetTypeID()) CFStringGetCString(m, model, size, kCFStringEncodingUTF8);
				found = 0;
			}
			CFRelease(props);
		}
		IOObjectRelease(s);
	}
	IOObjectRelease(it);
	return found;
}

static double timebase_ns(void) {
	mach_timebase_info_data_t tb;
	mach_timebase_info(&tb);
	return (double)tb.numer / (double)tb.denom;
}

static int children(int pid, int *out, int max) {
	int n = proc_listchildpids(pid, out, max * (int)sizeof(int));
	return n < 0 ? 0 : n;
}

// one adapter's counters; 0 = found, up and not loopback
static int if_counters(const char *name, uint64_t *in, uint64_t *out, uint64_t *errs, uint64_t *drops, uint64_t *baud) {
	struct ifaddrs *list = NULL, *a;
	int rc = -1;
	if (getifaddrs(&list) != 0) return -1;
	for (a = list; a; a = a->ifa_next) {
		if (!a->ifa_addr || a->ifa_addr->sa_family != AF_LINK || strcmp(a->ifa_name, name) != 0 || !a->ifa_data) continue;
		if (!(a->ifa_flags & IFF_UP) || !(a->ifa_flags & IFF_RUNNING) || (a->ifa_flags & IFF_LOOPBACK)) break;
		struct if_data *d = (struct if_data *)a->ifa_data;
		*in = d->ifi_ibytes; *out = d->ifi_obytes;
		*errs = d->ifi_ierrors + d->ifi_oerrors; *drops = d->ifi_iqdrops;
		*baud = d->ifi_baudrate;
		rc = 0;
		break;
	}
	freeifaddrs(list);
	return rc;
}
*/
import "C"

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// No graphics card list for the encoder check on macOS (gpuwin.go is Windows only): VideoToolbox is part of the chip.
type adapter struct{}

func adapters() []adapter { return nil }

func explainProbe(p *Probe, list []adapter) {}

func (s *sysMonitor) gpuLoop() {}

func cpuName() string {
	if v, err := syscall.Sysctl("machdep.cpu.brand_string"); err == nil && v != "" {
		return strings.Join(strings.Fields(v), " ")
	}
	return "CPU"
}

// processTree lists this process and everything it started.
func processTree() []int {
	list := []int{os.Getpid()}
	buf := make([]C.int, 256)
	for i := 0; i < len(list) && len(list) < 256; i++ {
		n := int(C.children(C.int(list[i]), &buf[0], C.int(len(buf))))
		for _, c := range buf[:n] {
			if c > 0 {
				list = append(list, int(c))
			}
		}
	}
	return list
}

// hardware adapters: names from "networksetup -listallhardwareports" (Ethernet, Wi-Fi, Thunderbolt Bridge ...)
func hardwarePorts() map[string]string {
	out, err := exec.Command("/usr/sbin/networksetup", "-listallhardwareports").Output()
	ports := map[string]string{}
	if err != nil {
		return ports
	}
	var port string
	for _, line := range strings.Split(string(out), "\n") {
		if v, ok := strings.CutPrefix(line, "Hardware Port: "); ok {
			port = strings.TrimSpace(v)
		} else if v, ok := strings.CutPrefix(line, "Device: "); ok && port != "" {
			ports[strings.TrimSpace(v)] = port
		}
	}
	return ports
}

func (s *sysMonitor) loop() {
	name := cpuName()
	ns := float64(C.timebase_ns())
	var lastIdle, lastTotal C.uint64_t
	C.cpu_ticks(&lastIdle, &lastTotal)
	lastProc := map[int]uint64{}
	lastNet, firstNet := map[string]netCounters{}, map[string]netCounters{}
	ports := hardwarePorts()
	last := time.Now()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for range tick.C {
		now := time.Now()
		secs := now.Sub(last).Seconds()
		last = now
		st := &SysStats{CPUName: name, Threads: runtime.NumCPU()}

		var idle, total C.uint64_t
		if C.cpu_ticks(&idle, &total) == 0 {
			if busy := uint64(total - lastTotal); busy > 0 {
				st.CPU = 100 * float64(busy-min(uint64(idle-lastIdle), busy)) / float64(busy)
			}
			lastIdle, lastTotal = idle, total
		}

		var appNs float64
		cur := map[int]uint64{}
		for _, pid := range processTree() {
			var cpu, mem C.uint64_t
			if C.proc_use(C.int(pid), &cpu, &mem) != 0 {
				continue
			}
			cur[pid] = uint64(cpu)
			st.AppMem += uint64(mem)
			if before, had := lastProc[pid]; had && uint64(cpu) >= before {
				appNs += float64(uint64(cpu)-before) * ns
			}
		}
		lastProc = cur
		if secs > 0 {
			st.AppCPU = min(100, 100*appNs/1e9/secs/float64(runtime.NumCPU()))
		}
		var used, all C.uint64_t
		if C.mem_used(&used, &all) == 0 {
			st.MemUsed, st.MemAll = uint64(used), uint64(all)
		}
		if g, ok := appleGPU(); ok {
			st.GPUs = []GPUStats{g}
		}

		ifs, _ := net.Interfaces()
		for _, i := range ifs {
			port, ok := ports[i.Name]
			if !ok || i.Flags&net.FlagUp == 0 {
				continue
			}
			cn := C.CString(i.Name)
			active := C.link_active(cn) != 0
			C.free(unsafe.Pointer(cn))
			if !active { // hardware adapters with a link, as on Windows
				continue
			}
			cname := C.CString(i.Name)
			var in, out, errs, drops, baud C.uint64_t
			r := C.if_counters(cname, &in, &out, &errs, &drops, &baud)
			C.free(unsafe.Pointer(cname))
			if r != 0 {
				continue
			}
			c := netCounters{uint64(in), uint64(out), uint64(errs), uint64(drops)}
			if _, had := firstNet[i.Name]; !had {
				firstNet[i.Name] = c
			}
			n := NetStats{Name: i.Name, Adapter: port, LinkMbps: float64(baud) / 1e6,
				Errors: c.errors - firstNet[i.Name].errors, Discards: c.discards - firstNet[i.Name].discards}
			if before, had := lastNet[i.Name]; had && secs > 0 && c.in >= before.in && c.out >= before.out {
				n.InMbps = float64(c.in-before.in) * 8 / 1e6 / secs
				n.OutMbps = float64(c.out-before.out) * 8 / 1e6 / secs
			}
			lastNet[i.Name] = c
			st.Nets = append(st.Nets, n)
		}
		s.current.Store(st)
	}
}

// appleGPU: the load of the Mac's GPU (shaders; the media engine that encodes is not counted by macOS). The memory is
// the system memory the GPU uses (unified memory: no separate VRAM, so no total).
func appleGPU() (GPUStats, bool) {
	var util, cores C.int
	var mem C.longlong
	var model [128]C.char
	if C.gpu_stats(&util, &mem, &model[0], C.int(len(model)), &cores) != 0 || util < 0 {
		return GPUStats{}, false
	}
	name := C.GoString(&model[0])
	if name == "" {
		name = "Apple GPU"
	}
	if cores > 0 {
		name = fmt.Sprintf("%s GPU, %d cores", name, int(cores))
	}
	g := GPUStats{Source: "apple", Vendor: 0x106b, Name: name, Util: float64(util), Enc: -1, Dec: -1, Copy: -1,
		MemUsed: -1, MemAll: -1, Temp: -1, Power: -1}
	if mem >= 0 {
		g.MemUsed = float64(mem) / (1 << 20)
	}
	return g, true
}
