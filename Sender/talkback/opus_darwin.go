package talkback

// Opus through libopus (BSD), linked in statically (third_party/build-opus-macos.sh), 48 kHz stereo.
// One encoder or decoder per stream, never used by two goroutines at once.

/*
#cgo CFLAGS: -I${SRCDIR}/../third_party/opus-macos/include
#cgo LDFLAGS: ${SRCDIR}/../third_party/opus-macos/lib/libopus.a
#include <opus.h>
static int fvSetup(OpusEncoder *e, int bitrate) {
	int r = opus_encoder_ctl(e, OPUS_SET_BITRATE(bitrate));
	return r != OPUS_OK ? r : opus_encoder_ctl(e, OPUS_SET_VBR(1));
}
*/
import "C"

import (
	"errors"
	"fmt"
	"unsafe"
)

const (
	rate      = 48000
	frameSize = 960 // samples per channel in a packet: 20 ms
	maxPacket = 1275
)

func loadOpus() error { return nil } // on Windows it is a DLL that can be missing

type encoder struct {
	st  *C.OpusEncoder
	out [maxPacket]byte
}

func newEncoder(kbps int) (*encoder, error) {
	var e C.int
	st := C.opus_encoder_create(rate, 2, C.OPUS_APPLICATION_AUDIO, &e)
	if st == nil || e != 0 {
		return nil, fmt.Errorf("opus encoder: error %d", e)
	}
	if r := C.fvSetup(st, C.int(kbps*1000)); r != 0 {
		C.opus_encoder_destroy(st)
		return nil, fmt.Errorf("opus encoder: error %d", r)
	}
	return &encoder{st: st}, nil
}

// encode makes a packet of 20 ms (pairs left/right); it is valid until the next call.
func (o *encoder) encode(pcm []float32) ([]byte, error) {
	if len(pcm) != 2*frameSize {
		return nil, errors.New("opus: wrong frame size")
	}
	n := C.opus_encode_float(o.st, (*C.float)(unsafe.Pointer(&pcm[0])), frameSize, (*C.uchar)(unsafe.Pointer(&o.out[0])), maxPacket)
	if n < 0 {
		return nil, fmt.Errorf("opus encode: error %d", n)
	}
	return o.out[:n], nil
}

func (o *encoder) close() { C.opus_encoder_destroy(o.st) }

type decoder struct {
	st  *C.OpusDecoder
	out [2 * 5760]float32 // 120 ms, the longest packet
}

func newDecoder() (*decoder, error) {
	var e C.int
	st := C.opus_decoder_create(rate, 2, &e)
	if st == nil || e != 0 {
		return nil, fmt.Errorf("opus decoder: error %d", e)
	}
	return &decoder{st: st}, nil
}

// decode returns pairs left/right, valid until the next call. An empty packet stands for a lost one: opus fills in.
func (o *decoder) decode(packet []byte) ([]float32, error) {
	var data *C.uchar
	room := C.int(len(o.out) / 2)
	if len(packet) > 0 {
		data = (*C.uchar)(unsafe.Pointer(&packet[0]))
	} else {
		room = frameSize
	}
	n := C.opus_decode_float(o.st, data, C.opus_int32(len(packet)), (*C.float)(unsafe.Pointer(&o.out[0])), room, 0)
	if n < 0 {
		return nil, fmt.Errorf("opus decode: error %d", n)
	}
	return o.out[:2*n], nil
}

func (o *decoder) close() { C.opus_decoder_destroy(o.st) }
