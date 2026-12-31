package main

// libsrt on Windows: srt.dll through its DLL exports, without cgo.

import (
	"encoding/binary"
	"net"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

const srtLibName = "srt.dll"

func newSRTLib(path string) *windows.LazyDLL { return windows.NewLazyDLL(path) }

var (
	srtLogCallback    = syscall.NewCallback(srtLogGo)
	srtListenCallback = syscall.NewCallback(srtListenGo)
)

func srtDLLPath() string {
	// next to the program, in bin\ (development copies), or third_party\srt\bin from the source folder (go test)
	for _, p := range []string{filepath.Join(exeDir(), "srt.dll"), filepath.Join(exeDir(), "bin", "srt.dll"),
		filepath.Join("third_party", "srt", "bin", "srt.dll")} {
		if _, err := os.Stat(p); err == nil {
			if abs, err := filepath.Abs(p); err == nil {
				return abs
			}
			return p
		}
	}
	return filepath.Join(exeDir(), "srt.dll")
}

func sockaddr(ip net.IP, port int) []byte {
	if v4 := ip.To4(); v4 != nil {
		b := make([]byte, 16) // sockaddr_in
		binary.LittleEndian.PutUint16(b[0:], 2)
		binary.BigEndian.PutUint16(b[2:], uint16(port))
		copy(b[4:8], v4)
		return b
	}
	b := make([]byte, 28) // sockaddr_in6, AF_INET6 = 23 on Windows
	binary.LittleEndian.PutUint16(b[0:], 23)
	binary.BigEndian.PutUint16(b[2:], uint16(port))
	copy(b[8:24], ip.To16())
	return b
}

func sockaddrText(b []byte) string {
	port := int(binary.BigEndian.Uint16(b[2:]))
	switch binary.LittleEndian.Uint16(b[0:]) {
	case 2:
		return targetAddr(net.IP(b[4:8]).String(), port)
	case 23:
		ip := net.IP(append([]byte(nil), b[8:24]...))
		if v4 := ip.To4(); v4 != nil {
			ip = v4 // IPv4 caller on a dual-stack listener
		}
		return targetAddr(ip.String(), port)
	}
	return ""
}
