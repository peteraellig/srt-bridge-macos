// Trampolines for libsrt on macOS (srtload_darwin.go): one call shape for every export, and the two callbacks
// with the C signatures libsrt expects. arm64 and x86-64 pass the first six integer/pointer arguments in
// registers, so calling a function of up to six such arguments through this shape is exact.

#include <stdint.h>
#include "_cgo_export.h"

typedef uintptr_t (*srt_fn6)(uintptr_t, uintptr_t, uintptr_t, uintptr_t, uintptr_t, uintptr_t);

uintptr_t srtCall6(void *fn, uintptr_t a, uintptr_t b, uintptr_t c, uintptr_t d, uintptr_t e, uintptr_t f) {
	return ((srt_fn6)fn)(a, b, c, d, e, f);
}

// srt_listen_callback_fn
static int srtListenTramp(void *opaque, int ns, int hsversion, const void *peer, const char *streamid) {
	return srtGoListen((uintptr_t)opaque, ns, hsversion, (uintptr_t)peer, (uintptr_t)streamid);
}

// SRT_LOG_HANDLER_FN
static void srtLogTramp(void *opaque, int level, const char *file, int line, const char *area, const char *message) {
	srtGoLog((uintptr_t)opaque, level, (uintptr_t)file, line, (uintptr_t)area, (uintptr_t)message);
}

uintptr_t srtListenTrampAddr(void) { return (uintptr_t)&srtListenTramp; }
uintptr_t srtLogTrampAddr(void) { return (uintptr_t)&srtLogTramp; }
