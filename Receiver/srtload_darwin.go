package main

// libsrt on macOS: libsrt.dylib (Homebrew: brew install srt) loaded at run time with dlopen, so the same calls as
// on Windows (proc.Call with uintptr arguments) work unchanged. srtcall_darwin.c holds the C side.

/*
#include <dlfcn.h>
#include <stdint.h>
#include <stdlib.h>

uintptr_t srtCall6(void *fn, uintptr_t a, uintptr_t b, uintptr_t c, uintptr_t d, uintptr_t e, uintptr_t f);
uintptr_t srtListenTrampAddr(void);
uintptr_t srtLogTrampAddr(void);
*/
import "C"

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"unsafe"
)

const srtLibName = "libsrt.dylib"

// srtLib is the loaded library (the counterpart of windows.LazyDLL).
type srtLib struct {
	Name   string
	once   sync.Once
	handle unsafe.Pointer
	err    error
}

func newSRTLib(path string) *srtLib { return &srtLib{Name: path} }

func (l *srtLib) Load() error {
	l.once.Do(func() {
		name := C.CString(l.Name)
		defer C.free(unsafe.Pointer(name))
		l.handle = C.dlopen(name, C.RTLD_NOW|C.RTLD_LOCAL)
		if l.handle == nil {
			l.err = errors.New(C.GoString(C.dlerror()))
		}
	})
	return l.err
}

// srtProc is one export of libsrt (the counterpart of windows.LazyProc).
type srtProc struct {
	lib  *srtLib
	name string
	once sync.Once
	addr unsafe.Pointer
}

func (l *srtLib) NewProc(name string) *srtProc { return &srtProc{lib: l, name: name} }

func (p *srtProc) find() unsafe.Pointer {
	p.once.Do(func() {
		if err := p.lib.Load(); err != nil {
			panic(fmt.Sprintf("%s: %v", p.lib.Name, err))
		}
		name := C.CString(p.name)
		defer C.free(unsafe.Pointer(name))
		p.addr = C.dlsym(p.lib.handle, name)
	})
	if p.addr == nil {
		panic(fmt.Sprintf("%s: %s not found", p.lib.Name, p.name))
	}
	return p.addr
}

// Call calls the export with up to six integer or pointer arguments. Like windows.LazyProc.Call, the pointers that
// arrive as uintptr are kept alive and in place for the call.
//
//go:uintptrescapes
func (p *srtProc) Call(a ...uintptr) (uintptr, uintptr, error) {
	if len(a) > 6 {
		panic(p.name + ": more than six arguments")
	}
	var v [6]uintptr
	copy(v[:], a)
	r := C.srtCall6(p.find(), C.uintptr_t(v[0]), C.uintptr_t(v[1]), C.uintptr_t(v[2]), C.uintptr_t(v[3]),
		C.uintptr_t(v[4]), C.uintptr_t(v[5]))
	return uintptr(r), 0, nil
}

//export srtGoListen
func srtGoListen(opaque C.uintptr_t, ns C.int, hsVersion C.int, peer C.uintptr_t, streamID C.uintptr_t) C.int {
	return C.int(int32(srtListenGo(uintptr(opaque), uintptr(uint32(ns)), uintptr(uint32(hsVersion)), uintptr(peer), uintptr(streamID))))
}

//export srtGoLog
func srtGoLog(opaque C.uintptr_t, level C.int, file C.uintptr_t, line C.int, area C.uintptr_t, message C.uintptr_t) {
	srtLogGo(uintptr(opaque), uintptr(uint32(level)), uintptr(file), uintptr(uint32(line)), uintptr(area), uintptr(message))
}

var (
	srtLogCallback    = uintptr(C.srtLogTrampAddr())
	srtListenCallback = uintptr(C.srtListenTrampAddr())
)

// srtDLLPath: the copy inside fastvideo SRT receiver.app (Contents/Frameworks, put there by build-app.sh), libsrt.dylib next
// to the program, third_party/srt-macos/lib from the source folder (go test, build-srt-macos.sh), else Homebrew's
// copy (Apple Silicon, then Intel), else whatever dyld finds.
func srtDLLPath() string {
	if p := os.Getenv("FVS_LIBSRT"); p != "" { // tests and comparisons: this libsrt and no other
		return p
	}
	for _, p := range []string{filepath.Join(exeDir(), "..", "Frameworks", "libsrt.1.5.dylib"),
		filepath.Join(exeDir(), "libsrt.dylib"), filepath.Join(exeDir(), "libsrt.1.5.dylib"),
		filepath.Join(exeDir(), "third_party", "srt-macos", "lib", "libsrt.1.5.dylib"),
		filepath.Join("third_party", "srt-macos", "lib", "libsrt.1.5.dylib"),
		"/opt/homebrew/opt/srt/lib/libsrt.dylib", "/usr/local/opt/srt/lib/libsrt.dylib"} {
		if _, err := os.Stat(p); err == nil {
			if abs, err := filepath.Abs(p); err == nil {
				return abs
			}
			return p
		}
	}
	return "libsrt.dylib"
}

// BSD socket addresses: one length byte, one family byte; AF_INET = 2, AF_INET6 = 30 on macOS.
const (
	afInet  = 2
	afInet6 = 30
)

func sockaddr(ip net.IP, port int) []byte {
	if v4 := ip.To4(); v4 != nil {
		b := make([]byte, 16) // sockaddr_in
		b[0], b[1] = 16, afInet
		binary.BigEndian.PutUint16(b[2:], uint16(port))
		copy(b[4:8], v4)
		return b
	}
	b := make([]byte, 28) // sockaddr_in6
	b[0], b[1] = 28, afInet6
	binary.BigEndian.PutUint16(b[2:], uint16(port))
	copy(b[8:24], ip.To16())
	return b
}

func sockaddrText(b []byte) string {
	port := int(binary.BigEndian.Uint16(b[2:]))
	switch b[1] {
	case afInet:
		return targetAddr(net.IP(b[4:8]).String(), port)
	case afInet6:
		ip := net.IP(append([]byte(nil), b[8:24]...))
		if v4 := ip.To4(); v4 != nil {
			ip = v4 // IPv4 caller on a dual-stack listener
		}
		return targetAddr(ip.String(), port)
	}
	return ""
}
