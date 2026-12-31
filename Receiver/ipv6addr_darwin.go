package main

// IPv6 on macOS: the addresses and their flags as ifconfig shows them. macOS keeps a stable address
// ("autoconf secured") and temporary ones ("temporary") that change daily.

import (
	"bufio"
	"bytes"
	"net"
	"os/exec"
	"sort"
	"strings"
)

func globalIPv6() []IPv6Addr {
	out, err := exec.Command("/sbin/ifconfig").Output()
	if err != nil {
		return nil
	}
	return parseIfconfigIPv6(out)
}

// parseIfconfigIPv6 reads "en0: flags=8863<UP,...,RUNNING,...>" headers and "inet6 ADDR prefixlen 64 autoconf
// temporary" lines. Kept: interfaces that are up and running, global unicast, not fc00::/7, not deprecated,
// tentative or detached. Stable addresses first.
func parseIfconfigIPv6(out []byte) []IPv6Addr {
	var list []IPv6Addr
	name, up := "", false
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		if line != "" && line[0] != '\t' && line[0] != ' ' {
			name, _, _ = strings.Cut(line, ":")
			up = strings.Contains(line, "<UP,") && strings.Contains(line, "RUNNING") && !strings.Contains(line, "LOOPBACK")
			continue
		}
		f := strings.Fields(line)
		if !up || len(f) < 2 || f[0] != "inet6" {
			continue
		}
		addr, _, _ := strings.Cut(f[1], "%")
		ip := net.ParseIP(addr)
		if ip == nil || ip.To4() != nil || !ip.IsGlobalUnicast() || ip.IsPrivate() {
			continue
		}
		flags := " " + strings.Join(f[2:], " ") + " "
		if strings.Contains(flags, " deprecated ") || strings.Contains(flags, " tentative ") || strings.Contains(flags, " detached ") {
			continue
		}
		list = append(list, IPv6Addr{IP: ip.String(), Adapter: name, Temporary: strings.Contains(flags, " temporary ")})
	}
	sort.SliceStable(list, func(i, j int) bool { return !list[i].Temporary && list[j].Temporary })
	return list
}
