package usbtally

import (
	"bytes"
	"errors"
	"os"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// A pseudo terminal in place of the device: raw bytes both ways, the waiting times, a device that takes nothing.
func TestSerialPort(t *testing.T) {
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	mfd := int(m.Fd())
	unix.IoctlSetInt(mfd, unix.TIOCPTYGRANT, 0)
	unix.IoctlSetInt(mfd, unix.TIOCPTYUNLK, 0)
	path := ptsName(mfd)
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(path, err)
	}
	p := &ttyPort{fd}
	if err := p.raw(); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	at := time.Now()
	if n, err := p.Read(buf); n != 0 || err != nil || time.Since(at) < 15*time.Millisecond || time.Since(at) > 200*time.Millisecond {
		t.Fatalf("nothing there: %d %v after %v", n, err, time.Since(at))
	}
	all := []byte{0, 3, 4, 10, 13, 17, 19, 26, 127, 255}
	m.Write(all)
	if n, err := p.Read(buf); err != nil || !bytes.Equal(buf[:n], all) {
		t.Fatalf("read % x %v", buf[:n], err)
	}
	got := make(chan []byte)
	go func() { b := make([]byte, 64); n, _ := m.Read(b); got <- b[:n] }()
	if n, err := p.Write(all); n != len(all) || err != nil {
		t.Fatal(n, err)
	}
	if b := <-got; !bytes.Equal(b, all) {
		t.Fatalf("written % x", b)
	}
	at = time.Now()
	if _, err := p.Write(make([]byte, 1<<16)); !errors.Is(err, ErrSilent) || time.Since(at) > 1500*time.Millisecond {
		t.Fatalf("nobody reads: %v after %v", err, time.Since(at))
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
}

func ptsName(fd int) string {
	var b [128]byte
	unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.TIOCPTYGNAME, uintptr(unsafe.Pointer(&b[0])))
	s, _, _ := bytes.Cut(b[:], []byte{0})
	return string(s)
}

func TestChipOf(t *testing.T) {
	for _, c := range []struct {
		vendor, product    int
		name, serial, want string
	}{
		{0x303A, 0x1001, "USB JTAG/serial debug unit", "aa:bb:cc:dd:ee:0f", "AABBCCDDEE0F"},
		{0x303A, 0x1001, "USB JTAG/serial debug unit", "123", ""},
		{0x303A, 0x4001, "x", "aa:bb:cc:dd:ee:0f", ""},
		{0x0403, 0x6001, "M5 Serial Converter", "715a1b2c3d", "M5-715A1B2C3D"},
		{0x0403, 0x6001, "M5 Serial Converter", "", ""},
		{0x0403, 0x6001, "FT232R USB UART", "A50285BI", ""},
	} {
		if got := chipOf(c.vendor, c.product, c.name, c.serial); got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}
