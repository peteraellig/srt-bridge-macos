package usbtally

/*
#cgo LDFLAGS: -framework IOKit -framework CoreFoundation
#include <stdlib.h>
#include <CoreFoundation/CoreFoundation.h>
#include <IOKit/IOKitLib.h>
#include <IOKit/serial/IOSerialKeys.h>
#include <IOKit/usb/USBSpec.h>

static int text(io_object_t o, CFStringRef key, int up, char *out, int size) {
	CFTypeRef v = up ? IORegistryEntrySearchCFProperty(o, kIOServicePlane, key, NULL, kIORegistryIterateRecursively | kIORegistryIterateParents)
		: IORegistryEntryCreateCFProperty(o, key, NULL, 0);
	int ok = v && CFGetTypeID(v) == CFStringGetTypeID() && CFStringGetCString(v, out, size, kCFStringEncodingUTF8);
	if (v) CFRelease(v);
	return ok;
}

static int number(io_object_t o, CFStringRef key) {
	int n = -1;
	CFTypeRef v = IORegistryEntrySearchCFProperty(o, kIOServicePlane, key, NULL, kIORegistryIterateRecursively | kIORegistryIterateParents);
	if (v && CFGetTypeID(v) == CFNumberGetTypeID()) CFNumberGetValue(v, kCFNumberIntType, &n);
	if (v) CFRelease(v);
	return n;
}

static int serialPorts(io_iterator_t *it) {
	return IOServiceGetMatchingServices(MACH_PORT_NULL, IOServiceMatching(kIOSerialBSDServiceValue), it);
}

// next: 1 = an ESP32, 0 = another serial port, -1 = no more.
static int nextPort(io_iterator_t it, char *path, char *serial, int size) {
	io_object_t o = IOIteratorNext(it);
	if (!o) return -1;
	int ok = number(o, CFSTR(kUSBVendorID)) == 0x303A && number(o, CFSTR(kUSBProductID)) == 0x1001 &&
		text(o, CFSTR(kIOCalloutDeviceKey), 0, path, size) && text(o, CFSTR("USB Serial Number"), 1, serial, size);
	IOObjectRelease(o);
	return ok;
}
*/
import "C"

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// List names the ESP32 devices plugged in, without opening them: the USB serial port every ESP32-S3 (and C3, C6 ...)
// has built in. It does not tell which board it is.
func List() ([]Found, error) {
	var it C.io_iterator_t
	if r := C.serialPorts(&it); r != 0 {
		return nil, fmt.Errorf("macOS does not list its serial ports (error %#x)", uint32(r))
	}
	defer C.IOObjectRelease(it)
	var out []Found
	for {
		var path, serial [256]C.char
		r := C.nextPort(it, &path[0], &serial[0], 256)
		if r < 0 {
			return out, nil
		}
		chip := strings.ToUpper(strings.ReplaceAll(C.GoString(&serial[0]), ":", ""))
		if r == 1 && len(chip) == 12 {
			out = append(out, Found{Port: C.GoString(&path[0]), Chip: chip})
		}
	}
}

type ttyPort struct{ fd int }

// Open opens the port with both control lines off. They must stay off: set and released one after the other they
// restart the chip or leave it waiting for a new program (seen at the devices). macOS sets both when it opens the
// port, which does nothing to the chip, and here both go off in one step.
func Open(name string) (Port, error) {
	fd, err := unix.Open(name, unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, unix.EBUSY) {
			return nil, ErrBusy
		}
		return nil, err
	}
	p := &ttyPort{fd}
	if err = unix.IoctlSetInt(fd, unix.TIOCEXCL, 0); err == nil {
		if err = p.raw(); err == nil {
			err = p.Lines(false, false)
		}
	}
	if err != nil {
		unix.Close(fd)
		return nil, err
	}
	return p, nil
}

// raw: 115200 8N1, no flow control, nothing changed on the way, and the lines stay as they are after closing.
func (p *ttyPort) raw() error {
	t, err := unix.IoctlGetTermios(p.fd, unix.TIOCGETA)
	if err != nil {
		return err
	}
	t.Iflag, t.Oflag, t.Lflag = 0, 0, 0
	t.Cflag = unix.CS8 | unix.CREAD | unix.CLOCAL
	t.Ispeed, t.Ospeed = unix.B115200, unix.B115200
	t.Cc[unix.VMIN], t.Cc[unix.VTIME] = 0, 0
	return unix.IoctlSetTermios(p.fd, unix.TIOCSETA, t)
}

func (p *ttyPort) wait(events int16, d time.Duration) error {
	f := []unix.PollFd{{Fd: int32(p.fd), Events: events}}
	n, err := unix.Poll(f, int(d.Milliseconds()))
	if errors.Is(err, unix.EINTR) || err == nil && n == 0 {
		return nil
	}
	if err == nil && f[0].Revents&(unix.POLLHUP|unix.POLLERR|unix.POLLNVAL) != 0 {
		return io.ErrUnexpectedEOF // unplugged
	}
	return err
}

// Read gives what is there at once and else waits up to 20 ms for the first byte.
func (p *ttyPort) Read(b []byte) (int, error) {
	for try := range 2 {
		n, err := unix.Read(p.fd, b)
		if n > 0 {
			return n, nil
		}
		if err != nil && !errors.Is(err, unix.EAGAIN) && !errors.Is(err, unix.EINTR) {
			return 0, err
		}
		if try == 0 {
			if err := p.wait(unix.POLLIN, 20*time.Millisecond); err != nil {
				return 0, err
			}
		}
	}
	return 0, nil
}

// Write returns when the device has taken everything.
func (p *ttyPort) Write(b []byte) (int, error) {
	end := time.Now().Add(time.Second)
	done := 0
	for {
		if done < len(b) {
			n, err := unix.Write(p.fd, b[done:])
			if err != nil && !errors.Is(err, unix.EAGAIN) && !errors.Is(err, unix.EINTR) {
				return done, err
			}
			done += max(n, 0)
		} else if left, err := unix.IoctlGetInt(p.fd, unix.TIOCOUTQ); err != nil || left == 0 {
			return done, err
		}
		// The program on the device does not read its port, like the one from the factory on the ESP32-S3-Matrix.
		if time.Now().After(end) {
			unix.IoctlSetPointerInt(p.fd, unix.TIOCFLUSH, 2) // FWRITE
			return done, ErrSilent
		}
		if done < len(b) {
			if err := p.wait(unix.POLLOUT, 20*time.Millisecond); err != nil {
				return done, err
			}
		} else {
			time.Sleep(time.Millisecond)
		}
	}
}

// Lines sets DTR and RTS in one step.
func (p *ttyPort) Lines(dtr, rts bool) error {
	bits := 0
	if dtr {
		bits |= unix.TIOCM_DTR
	}
	if rts {
		bits |= unix.TIOCM_RTS
	}
	return unix.IoctlSetPointerInt(p.fd, unix.TIOCMSET, bits)
}

func (p *ttyPort) Close() error {
	unix.IoctlSetPointerInt(p.fd, unix.TIOCFLUSH, 0) // what the device never took must not hold up closing
	return unix.Close(p.fd)
}
