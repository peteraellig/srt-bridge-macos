package talkback

// Sound devices through Core Audio (coreaudio_darwin.m), the counterpart of wasapi_windows.go: other programs can use
// the same device, everything here is 48 kHz. A stream that ends, because the device was unplugged for example, returns
// an error; the caller opens it anew (keepOpen in engine.go).

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework CoreAudio -framework AudioToolbox -framework AVFoundation -framework Foundation
#include <stdlib.h>
#include "coreaudio_darwin.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"runtime/cgo"
	"strings"
	"time"
	"unsafe"
)

// Device is one sound device. The ID is that of macOS; it can change with the USB port, the name then still fits.
type Device struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var (
	errNoDevice   = errors.New("not plugged in")
	usbPortNumber = regexp.MustCompile(`\(\d+- `) // in names taken over from Windows
)

const deviceStall = 2 * time.Second

//export fvGoDevice
func fvGoDevice(to unsafe.Pointer, uid, name *C.char) {
	list := (*(*cgo.Handle)(to)).Value().(*[]Device)
	*list = append(*list, Device{C.GoString(uid), C.GoString(name)})
}

func devices(input bool) ([]Device, error) {
	list := []Device{}
	h := cgo.NewHandle(&list)
	defer h.Delete()
	if C.fvAudioList(flag(input), unsafe.Pointer(&h)) != 0 {
		return nil, errors.New("macOS does not list its sound devices")
	}
	return list, nil
}

func flag(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

// Devices lists the inputs and outputs that are plugged in.
func Devices() (in, out []Device, err error) {
	if in, err = devices(true); err == nil {
		out, err = devices(false)
	}
	return
}

func sameName(a, b string) bool {
	return strings.EqualFold(usbPortNumber.ReplaceAllString(a, "("), usbPortNumber.ReplaceAllString(b, "("))
}

// choose finds the wanted device: by ID, else by exact name, else by the name in other spelling. -1 = not there.
func choose(list []Device, want Device) int {
	for _, fits := range []func(Device) bool{
		func(d Device) bool { return want.ID != "" && d.ID == want.ID },
		func(d Device) bool { return want.Name != "" && d.Name == want.Name },
		func(d Device) bool { return want.Name != "" && sameName(d.Name, want.Name) },
	} {
		for i, d := range list {
			if fits(d) {
				return i
			}
		}
	}
	return -1
}

func openDevice(input bool, want Device) (*C.fvAudio, error) {
	list, err := devices(input)
	if err != nil {
		return nil, err
	}
	i := choose(list, want)
	if i < 0 {
		return nil, errNoDevice
	}
	if input {
		switch C.fvMicrophone() {
		case 0:
			return nil, errors.New("macOS asks whether this program may use the microphone: allow it")
		case -1:
			return nil, errors.New("macOS does not allow the microphone for this program (System Settings, Privacy & Security, Microphone)")
		}
	}
	uid := C.CString(list[i].ID)
	defer C.free(unsafe.Pointer(uid))
	var status C.int
	a := C.fvAudioOpen(uid, flag(input), &status)
	if a == nil {
		return nil, soundError(int32(status))
	}
	return a, nil
}

func soundError(status int32) error {
	switch status {
	case 0, 0x216f626a, 0x21646576: // '!obj', '!dev'
		return errNoDevice
	case 0x21686f67: // '!hog'
		return errors.New("another program uses this device alone")
	case 0x21646174: // '!dat'
		return errors.New("this device has no usable sound format")
	}
	return fmt.Errorf("macOS sound error %d", status)
}

// stream calls step whenever the device has worked, until quit closes or something fails.
func stream(input bool, want Device, quit <-chan struct{}, opened func(), step func(a *C.fvAudio)) error {
	a, err := openDevice(input, want)
	if err != nil {
		return err
	}
	defer C.fvAudioClose(a)
	if !input {
		step(a) // something to play before its first round
	}
	opened()
	last, looked := time.Now(), time.Now()
	for {
		select {
		case <-quit:
			return nil
		default:
		}
		worked := C.fvAudioWait(a, 100) == 1
		now := time.Now()
		if !worked || now.Sub(looked) > 500*time.Millisecond {
			looked = now
			switch C.fvAudioAlive(a) {
			case 0:
				return errNoDevice
			case -1:
				return errors.New("the sound format of the device has changed")
			}
		}
		if worked {
			last = now
			step(a)
		} else if now.Sub(last) > deviceStall {
			return errors.New("the device has stopped working")
		}
	}
}

func samples(pcm []float32) *C.float { return (*C.float)(unsafe.Pointer(&pcm[0])) }

// capture hands on what the device records, as pairs left/right. A device with one channel gives it on both sides,
// of a device with more than two the first two are taken.
func capture(want Device, quit <-chan struct{}, opened func(), take func(pcm []float32)) error {
	return stream(true, want, quit, opened, fetch(take))
}

func fetch(take func(pcm []float32)) func(a *C.fvAudio) {
	buf := make([]float32, 2*2048)
	return func(a *C.fvAudio) {
		for {
			n := int(C.fvAudioRead(a, samples(buf), C.int(len(buf)/2)))
			if n == 0 {
				return
			}
			if n < 0 {
				continue
			}
			pcm := buf[:2*n]
			for i, v := range pcm { // a broken driver must not poison the filters
				if v != v || math.IsInf(float64(v), 0) {
					pcm[i] = 0
				}
			}
			take(pcm)
		}
	}
}

// playback fetches pairs left/right whenever the device has room.
func playback(want Device, quit <-chan struct{}, opened func(), give func(pcm []float32)) error {
	return stream(false, want, quit, opened, fill(give))
}

func fill(give func(pcm []float32)) func(a *C.fvAudio) {
	buf := make([]float32, 2*2048)
	return func(a *C.fvAudio) {
		for room := int(C.fvAudioRoom(a)); room > 0; {
			pcm := buf[:2*min(room, len(buf)/2)]
			give(pcm)
			C.fvAudioWrite(a, samples(pcm), C.int(len(pcm)/2))
			room -= len(pcm) / 2
		}
	}
}

// fake moves a device that does not exist round by round, for the test: round gets or fills the samples of the device.
func fake(input bool, channels int, rate float64, period, rounds int, sound func(pcm []float32), round func(dev []float32)) {
	a := C.fvAudioFake(flag(input), C.int(channels), C.double(rate), C.int(period))
	defer C.fvAudioClose(a)
	step := fill(sound)
	if input {
		step = fetch(sound)
	} else {
		step(a)
	}
	dev := make([]float32, period*channels)
	for range rounds {
		if input {
			round(dev)
		}
		C.fvAudioRound(a, samples(dev), C.int(period))
		if !input {
			round(dev)
		}
		step(a)
	}
}

// convertRate is only for the test (cgo cannot be used in test files).
func convertRate(from, to float64, pcm []float32, piece int) []float32 {
	out := make([]float32, 2*(int(float64(len(pcm)/2)*to/from)+4096))
	n := C.fvAudioConvert(C.double(from), C.double(to), samples(pcm), C.int(len(pcm)/2), C.int(piece), samples(out), C.int(len(out)/2))
	return out[:2*max(0, int(n))]
}
