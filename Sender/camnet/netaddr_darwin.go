package camnet

// Addresses of this Mac. The receiver takes an address of its own for each camera, and the sender may need one in the
// network of the camera when that hangs on an adapter of its own. Adding one needs administrator rights, macOS asks
// before. The address is an additional one (alias), everything the adapter had stays.
//
// macOS forgets an alias at the next start and when a USB adapter is unplugged. So the addresses are also written into a
// LaunchDaemon (/Library/LaunchDaemons/<daemonName>.plist), which puts them back when they are missing. Without
// addresses it is removed. Its script is part of the file, which only the administrator can change.
//
// Unlike Windows, macOS only has 127.0.0.1 for itself: an address that only exists on this Mac is an alias too.

import (
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// LoopbackFree: addresses from 127.0.0.2 on can be used without adding them.
const LoopbackFree = false

// Adapter is a network adapter with a cable or a WLAN connection.
type Adapter struct {
	Index int      `json:"index"`
	Name  string   `json:"name"` // as in System Settings, for example "Ethernet"
	What  string   `json:"what"` // the device, for example "en0"
	Addrs []string `json:"addrs"`
	nets  []netip.Prefix
}

var ports struct {
	sync.Mutex
	names map[string]string // en0 -> Ethernet
	at    time.Time
}

// portName gives the name of a network port; "" = not a real one (VPN, AirDrop, bridges ...).
func portName(device string) string {
	ports.Lock()
	defer ports.Unlock()
	if _, known := ports.names[device]; !known && time.Since(ports.at) > 5*time.Second || time.Since(ports.at) > time.Minute {
		out, _ := exec.Command("/usr/sbin/networksetup", "-listallhardwareports").Output()
		ports.names, ports.at = map[string]string{}, time.Now()
		name := ""
		for _, l := range strings.Split(string(out), "\n") {
			if n, ok := strings.CutPrefix(l, "Hardware Port: "); ok {
				name = n
			} else if d, ok := strings.CutPrefix(l, "Device: "); ok {
				ports.names[d] = name
			}
		}
	}
	return ports.names[device]
}

func read(i net.Interface) Adapter {
	k := Adapter{Index: i.Index, What: i.Name, Addrs: []string{}}
	list, _ := i.Addrs()
	for _, a := range list {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(n.IP)
		if ip = ip.Unmap(); !ok || !ip.Is4() {
			continue
		}
		bits, _ := n.Mask.Size()
		k.nets = append(k.nets, netip.PrefixFrom(ip, bits))
		if !ip.IsLinkLocalUnicast() {
			k.Addrs = append(k.Addrs, ip.String())
		}
	}
	return k
}

func Adapters() []Adapter {
	list := []Adapter{}
	all, _ := net.Interfaces()
	for _, i := range all {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagRunning == 0 || i.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		name := portName(i.Name)
		if name == "" {
			continue
		}
		k := read(i)
		if strings.HasPrefix(name, "Thunderbolt ") && len(k.nets) == 0 {
			continue // sockets of the Mac without a cable
		}
		k.Name = name
		list = append(list, k)
	}
	return list
}

// Way finds the adapter through which this address is reached directly; "" = none, only over the router.
func Way(addr string) (adapter, own string) {
	ip, err := netip.ParseAddr(addr)
	if err != nil {
		return "", ""
	}
	for _, a := range Adapters() {
		for _, n := range a.nets {
			if n.Contains(ip) {
				return a.Name, n.Addr().String()
			}
		}
	}
	return "", ""
}

// Change is what shall be done; empty fields are left out.
type Change struct {
	Adapter int      // index; 0 = the addresses only exist on this Mac
	Add     []string // addresses; one that the adapter has already is left as it is
	Source  bool     // this Mac itself may use them for its own connections (always so on macOS)
	Remove  []string // addresses this program has added earlier
	Rule    string   // set = this program must be allowed in the macOS firewall for Add
	Script  string   // only used on Windows
}

func place(adapter int, addr string) (device string, mask netip.Addr, err error) {
	alone := netip.AddrFrom4([4]byte{255, 255, 255, 255}) // an alias in the network the adapter is in already
	ip, err := netip.ParseAddr(strings.TrimSpace(addr))
	if adapter == 0 {
		if err != nil || !ip.Is4() || !ip.IsLoopback() || addr == "127.0.0.1" {
			return "", mask, errors.New("only for this Mac: take addresses from 127.0.0.2 to 127.255.255.254")
		}
		return "lo0", alone, nil
	}
	if err != nil || !ip.Is4() || !ip.IsPrivate() {
		return "", mask, errors.New("enter a private IPv4 address, for example 192.168.1.241")
	}
	var a Adapter
	for _, k := range Adapters() {
		if k.Index == adapter {
			a = k
		} else {
			for _, n := range k.nets {
				if n.Contains(ip) {
					return "", mask, fmt.Errorf("this address belongs to the network of the adapter %q", k.Name)
				}
			}
		}
	}
	if a.Index == 0 {
		return "", mask, errors.New("this network adapter is not connected")
	}
	bits, fits := 24, false // 24 also for a second network on the same adapter
	for _, n := range a.nets {
		if n.Contains(ip) && !n.Addr().IsLinkLocalUnicast() && (!fits || n.Bits() < bits) && n.Bits() < 32 {
			fits, bits = true, n.Bits()
		}
	}
	host := binary.BigEndian.Uint32(ip.AsSlice()) & (1<<(32-bits) - 1)
	if bits < 31 && (host == 0 || host == 1<<(32-bits)-1) {
		return "", mask, errors.New("this address stands for the whole network, take another one")
	}
	if fits {
		if !OnThisPC(addr) && answersARP(ip) {
			return "", mask, errTwice
		}
		return a.What, alone, nil
	}
	mask, _ = netip.AddrFromSlice(net.CIDRMask(bits, 32))
	return a.What, mask, nil
}

// answersARP asks the network whether a device has this address: a packet to it makes macOS look for it.
func answersARP(ip netip.Addr) bool {
	c, err := net.Dial("udp4", netip.AddrPortFrom(ip, 9).String())
	if err != nil {
		return false
	}
	defer c.Close()
	for range 5 {
		c.Write([]byte{0})
		time.Sleep(200 * time.Millisecond)
		out, _ := exec.Command("/usr/sbin/arp", "-n", ip.String()).Output()
		if s := string(out); strings.Contains(s, " at ") && !strings.Contains(s, "incomplete") {
			return true
		}
	}
	return false
}

// has: the device that has the address now.
func has(addr string) (device string, ok bool) {
	ip, err := netip.ParseAddr(addr)
	if err != nil {
		return "", false
	}
	all, _ := net.Interfaces()
	for _, i := range all {
		for _, n := range read(i).nets {
			if n.Addr() == ip {
				return i.Name, true
			}
		}
	}
	return "", false
}

// OnThisPC tells whether an adapter has this address.
func OnThisPC(addr string) bool { _, ok := has(addr); return ok }

// ---- the LaunchDaemon ----

const daemonLabel = "ch.fastvideo.cameras."

// keeper puts the addresses back that are missing; one argument each: device/address/mask.
const keeper = `for e; do d=${e%%/*}; r=${e#*/}; a=${r%%/*}; m=${r#*/}; ` +
	`/sbin/ifconfig "$d" inet 2>/dev/null | /usr/bin/grep -qF "inet $a " || /sbin/ifconfig "$d" alias "$a" "$m"; done 2>/dev/null; exit 0`

// kept reads the addresses the daemon looks after.
func kept(file string) (entries []string) {
	out, err := exec.Command("/usr/bin/plutil", "-extract", "ProgramArguments", "json", "-o", "-", file).Output()
	var args []string
	if err != nil || json.Unmarshal(out, &args) != nil || len(args) < 4 {
		return nil
	}
	for _, e := range args[4:] {
		p := strings.Split(e, "/")
		if len(p) != 3 || strings.Trim(p[0], "abcdefghijklmnopqrstuvwxyz0123456789") != "" {
			continue
		}
		if a, err := netip.ParseAddr(p[1]); err == nil && a.Is4() {
			if m, err := netip.ParseAddr(p[2]); err == nil && m.Is4() {
				entries = append(entries, e)
			}
		}
	}
	return entries
}

func daemonFile(label string, entries []string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" +
		`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n" +
		`<plist version="1.0"><dict>` + "\n<key>Label</key><string>" + label + "</string>\n<key>ProgramArguments</key><array>\n")
	for _, a := range append([]string{"/bin/sh", "-c", keeper, "cameras"}, entries...) {
		b.WriteString("<string>")
		xml.EscapeText(&b, []byte(a))
		b.WriteString("</string>\n")
	}
	b.WriteString("</array>\n<key>RunAtLoad</key><true/>\n<key>StartInterval</key><integer>15</integer>\n</dict></plist>\n")
	return b.String()
}

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func (c Change) script(exe, dir string) (string, error) {
	label := daemonLabel + strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe))
	file := filepath.Join(dir, label+".plist")
	before := kept(file)
	var l, entries []string
	for _, e := range before {
		if !slices.Contains(c.Remove, strings.Split(e, "/")[1]) {
			entries = append(entries, e)
		}
	}
	for _, r := range c.Remove {
		ip, err := netip.ParseAddr(r)
		if device, ok := has(r); err == nil && ok && ip.Is4() {
			l = append(l, fmt.Sprintf("/sbin/ifconfig %s -alias %s", device, r))
		}
	}
	// The check asks the network whether an address is free, which takes a second: all at the same time.
	errs, added := make([]error, len(c.Add)), make([]string, len(c.Add))
	var wg sync.WaitGroup
	for i, addr := range c.Add {
		wg.Add(1)
		go func() {
			defer wg.Done()
			device, mask, err := place(c.Adapter, addr)
			if err != nil {
				errs[i] = fmt.Errorf("%s: %w", addr, err)
			} else if !OnThisPC(addr) {
				added[i] = fmt.Sprintf("%s/%s/%s", device, addr, mask)
			}
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return "", errors.New(strings.ReplaceAll(err.Error(), "\n", "; "))
	}
	for _, e := range added {
		if e == "" {
			continue
		}
		p := strings.Split(e, "/")
		entries = slices.DeleteFunc(entries, func(o string) bool { return strings.Split(o, "/")[1] == p[1] })
		entries = append(entries, e)
		l = append(l, fmt.Sprintf("/sbin/ifconfig %s alias %s %s || exit 12", p[0], p[1], p[2]))
	}
	if !slices.Equal(before, entries) {
		stop := "/bin/launchctl bootout system/" + label + " 2>/dev/null"
		if len(entries) == 0 {
			l = append(l, stop, "/bin/rm -f "+quote(file))
		} else {
			l = append(l, stop,
				"/usr/bin/printf %s "+quote(daemonFile(label, entries))+" > "+quote(file)+" || exit 13",
				"/usr/sbin/chown root:wheel "+quote(file), "/bin/chmod 644 "+quote(file),
				// right after bootout macOS can still be busy with the old one
				"for i in 1 2 3 4 5; do /bin/launchctl bootstrap system "+quote(file)+" 2>/dev/null && break; /bin/sleep 0.5; done")
		}
	}
	if c.Rule != "" && len(c.Add) > 0 {
		const fw = "/usr/libexec/ApplicationFirewall/socketfilterfw"
		l = append(l, fw+" --add "+quote(exe)+" >/dev/null", fw+" --unblockapp "+quote(exe)+" >/dev/null")
	}
	if len(l) == 0 {
		return "", nil
	}
	return strings.Join(append(l, "exit 0"), "\n"), nil
}

// Run does it; it returns when the address is ready, or with what went wrong.
func (c Change) Run() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	text, err := c.script(exe, "/Library/LaunchDaemons")
	if err != nil || text == "" {
		return err
	}
	as := `do shell script "` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(text) + `" with administrator privileges`
	if out, err := exec.Command("/usr/bin/osascript", "-e", as).CombinedOutput(); err != nil {
		if strings.Contains(string(out), "-128") {
			return errors.New("macOS did not allow it (cancelled)")
		}
		return errors.New("macOS did not take the address: " + strings.TrimSpace(string(out)))
	}
	missing := c.Add
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		missing = nil
		for _, addr := range c.Add {
			if !OnThisPC(addr) {
				missing = append(missing, addr)
			}
		}
		if len(missing) == 0 {
			return nil
		}
	}
	return fmt.Errorf("added, but macOS has not made it ready: %s", strings.Join(missing, ", "))
}

var errTwice = errors.New("another device has this address already, take a free one")
