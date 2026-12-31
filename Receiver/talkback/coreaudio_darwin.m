// Sound devices through Core Audio's HAL, the counterpart of WASAPI on Windows. The I/O procedure of the device runs
// on a real-time thread of macOS: it only copies between the device and a ring and wakes the Go side, which does
// everything else (coreaudio_darwin.go). The ring holds sound at the rate of the device; it is converted to and from
// 48 kHz outside the real-time thread. The rate of the device is not changed, other programs may be using it.

#import <AVFoundation/AVFoundation.h>
#import <AudioToolbox/AudioToolbox.h>
#import <CoreAudio/CoreAudio.h>
#include <stdatomic.h>
#include <stdlib.h>
#include "coreaudio_darwin.h"
#include "_cgo_export.h"

#define RING 16384 // pairs, a power of two
#define PIECE 4096
#define NO_MORE 'more'

struct fvAudio {
	AudioObjectID dev;
	AudioDeviceIOProcID proc;
	int input, channels, period;
	double rate;
	dispatch_semaphore_t wake;
	AudioConverterRef conv; // NULL at 48 kHz
	float ring[RING * 2];
	_Atomic uint32_t in, out; // pairs written and read so far
	float piece[PIECE * 2];
};

static AudioObjectPropertyAddress at(AudioObjectPropertySelector what, AudioObjectPropertyScope scope) {
	return (AudioObjectPropertyAddress){what, scope, kAudioObjectPropertyElementMain};
}

static AudioObjectPropertyScope side(int input) {
	return input ? kAudioObjectPropertyScopeInput : kAudioObjectPropertyScopeOutput;
}

static int channelsOf(AudioObjectID dev, int input) {
	AudioObjectPropertyAddress a = at(kAudioDevicePropertyStreamConfiguration, side(input));
	UInt32 size = 0;
	if (AudioObjectGetPropertyDataSize(dev, &a, 0, NULL, &size) || size < sizeof(UInt32)) return 0;
	AudioBufferList *l = calloc(1, size + sizeof(AudioBufferList));
	int n = 0;
	if (!AudioObjectGetPropertyData(dev, &a, 0, NULL, &size, l))
		for (UInt32 i = 0; i < l->mNumberBuffers; i++) n += l->mBuffers[i].mNumberChannels;
	free(l);
	return n;
}

static NSString *textOf(AudioObjectID dev, AudioObjectPropertySelector what) {
	AudioObjectPropertyAddress a = at(what, kAudioObjectPropertyScopeGlobal);
	CFStringRef s = NULL;
	UInt32 size = sizeof s;
	if (AudioObjectGetPropertyData(dev, &a, 0, NULL, &size, &s) || !s) return @"";
	return CFBridgingRelease(s);
}

static double rateOf(AudioObjectID dev) {
	AudioObjectPropertyAddress a = at(kAudioDevicePropertyNominalSampleRate, kAudioObjectPropertyScopeGlobal);
	Float64 r = 0;
	UInt32 size = sizeof r;
	return AudioObjectGetPropertyData(dev, &a, 0, NULL, &size, &r) ? 0 : r;
}

static AudioObjectID *allDevices(UInt32 *n) {
	AudioObjectPropertyAddress a = at(kAudioHardwarePropertyDevices, kAudioObjectPropertyScopeGlobal);
	UInt32 size = 0;
	*n = 0;
	if (AudioObjectGetPropertyDataSize(kAudioObjectSystemObject, &a, 0, NULL, &size)) return NULL;
	AudioObjectID *list = calloc(1, size + sizeof(AudioObjectID));
	if (AudioObjectGetPropertyData(kAudioObjectSystemObject, &a, 0, NULL, &size, list)) {
		free(list);
		return NULL;
	}
	*n = size / sizeof(AudioObjectID);
	return list;
}

int fvAudioList(int input, void *to) {
	@autoreleasepool {
		UInt32 n;
		AudioObjectID *list = allDevices(&n);
		if (!list) return -1;
		for (UInt32 i = 0; i < n; i++) {
			if (channelsOf(list[i], input) == 0) continue;
			NSString *uid = textOf(list[i], kAudioDevicePropertyDeviceUID), *name = textOf(list[i], kAudioObjectPropertyName);
			if (uid.length) fvGoDevice(to, (char *)uid.UTF8String, (char *)name.UTF8String);
		}
		free(list);
		return 0;
	}
}

static AudioObjectID find(const char *uid, int input) {
	UInt32 n;
	AudioObjectID found = kAudioObjectUnknown, *list = allDevices(&n);
	NSString *want = [NSString stringWithUTF8String:uid];
	for (UInt32 i = 0; list && i < n && !found; i++)
		if ([textOf(list[i], kAudioDevicePropertyDeviceUID) isEqualToString:want] && channelsOf(list[i], input)) found = list[i];
	free(list);
	return found;
}

static UInt32 framesOf(const AudioBufferList *l) {
	for (UInt32 i = 0; i < l->mNumberBuffers; i++)
		if (l->mBuffers[i].mNumberChannels) return l->mBuffers[i].mDataByteSize / (l->mBuffers[i].mNumberChannels * sizeof(Float32));
	return 0;
}

// channel finds channel number c in the buffers: a device can have several streams.
static float *channel(const AudioBufferList *l, UInt32 c, UInt32 *step) {
	for (UInt32 i = 0; i < l->mNumberBuffers; i++) {
		UInt32 n = l->mBuffers[i].mNumberChannels;
		if (c < n) {
			*step = n;
			return l->mBuffers[i].mData ? (float *)l->mBuffers[i].mData + c : NULL;
		}
		c -= n;
	}
	return NULL;
}

static OSStatus work(AudioObjectID dev, const AudioTimeStamp *now, const AudioBufferList *in, const AudioTimeStamp *inTime,
	AudioBufferList *out, const AudioTimeStamp *outTime, void *ctx) {
	fvAudio *a = ctx;
	if (a->input) {
		if (!in) return 0;
		uint32_t w = atomic_load_explicit(&a->in, memory_order_relaxed), r = atomic_load_explicit(&a->out, memory_order_acquire);
		UInt32 n = framesOf(in), ls = 0, rs = 0;
		float *l = channel(in, 0, &ls), *rr = a->channels > 1 ? channel(in, 1, &rs) : NULL;
		if (n > RING - (w - r)) n = RING - (w - r); // nobody has fetched it for 0.3 s: the rest is lost
		for (UInt32 i = 0; i < n; i++) {
			float *p = &a->ring[2 * ((w + i) & (RING - 1))];
			p[0] = l ? l[i * ls] : 0;
			p[1] = rr ? rr[i * rs] : p[0]; // one channel: on both sides
		}
		atomic_store_explicit(&a->in, w + n, memory_order_release);
	} else {
		if (!out) return 0;
		for (UInt32 i = 0; i < out->mNumberBuffers; i++)
			if (out->mBuffers[i].mData) memset(out->mBuffers[i].mData, 0, out->mBuffers[i].mDataByteSize);
		uint32_t r = atomic_load_explicit(&a->out, memory_order_relaxed), w = atomic_load_explicit(&a->in, memory_order_acquire);
		UInt32 n = framesOf(out), ls = 0, rs = 0;
		float *l = channel(out, 0, &ls), *rr = a->channels > 1 ? channel(out, 1, &rs) : NULL;
		if (n > w - r) n = w - r;
		for (UInt32 i = 0; i < n; i++) {
			const float *p = &a->ring[2 * ((r + i) & (RING - 1))];
			if (l) l[i * ls] = rr ? p[0] : (p[0] + p[1]) / 2;
			if (rr) rr[i * rs] = p[1];
		}
		atomic_store_explicit(&a->out, r + n, memory_order_release);
	}
	dispatch_semaphore_signal(a->wake);
	return 0;
}

static OSStatus converter(double from, double to, AudioConverterRef *c) {
	AudioStreamBasicDescription f = {.mSampleRate = from, .mFormatID = kAudioFormatLinearPCM,
		.mFormatFlags = kAudioFormatFlagsNativeFloatPacked, .mBytesPerPacket = 8, .mFramesPerPacket = 1, .mBytesPerFrame = 8,
		.mChannelsPerFrame = 2, .mBitsPerChannel = 32}, t = f;
	t.mSampleRate = to;
	return AudioConverterNew(&f, &t, c);
}

struct feed { const float *pcm; UInt32 left; };

static OSStatus give(AudioConverterRef c, UInt32 *n, AudioBufferList *l, AudioStreamPacketDescription **d, void *ctx) {
	struct feed *f = ctx;
	if (f->left == 0) {
		*n = 0;
		return NO_MORE; // not the end: the next piece follows with the next call
	}
	if (*n > f->left) *n = f->left;
	l->mNumberBuffers = 1;
	l->mBuffers[0] = (AudioBuffer){2, *n * 8, (void *)f->pcm};
	f->pcm += 2 * *n;
	f->left -= *n;
	return 0;
}

// convert turns what feed holds into at most room pairs.
static int convert(AudioConverterRef c, struct feed *f, float *out, int room) {
	UInt32 n = room;
	AudioBufferList l = {1, {{2, (UInt32)room * 8, out}}};
	OSStatus e = AudioConverterFillComplexBuffer(c, give, f, &n, &l, NULL);
	return e && e != NO_MORE ? 0 : (int)n;
}

int fvAudioConvert(double from, double to, const float *in, int frames, int piece, float *out, int room) {
	AudioConverterRef c;
	if (converter(from, to, &c)) return -1;
	int got = 0;
	for (int i = 0; i < frames; i += piece) {
		struct feed f = {in + 2 * i, (UInt32)MIN(piece, frames - i)};
		while (f.left && got < room) got += convert(c, &f, out + 2 * got, room - got);
	}
	AudioConverterDispose(c);
	return got;
}

fvAudio *fvAudioOpen(const char *uid, int input, int *status) {
	@autoreleasepool {
		*status = 0;
		AudioObjectID dev = find(uid, input);
		if (!dev) return NULL;
		fvAudio *a = calloc(1, sizeof *a);
		a->dev = dev;
		a->input = input;
		a->channels = channelsOf(dev, input);
		a->rate = rateOf(dev);
		a->wake = dispatch_semaphore_create(0);
		OSStatus e = 0;
		AudioStreamBasicDescription f = {0};
		UInt32 size = sizeof f;
		AudioObjectPropertyAddress p = at(kAudioDevicePropertyStreamFormat, side(input));
		if (!(e = AudioObjectGetPropertyData(dev, &p, 0, NULL, &size, &f)) &&
			(a->rate < 8000 || f.mFormatID != kAudioFormatLinearPCM || !(f.mFormatFlags & kAudioFormatFlagIsFloat) || f.mBitsPerChannel != 32))
			e = kAudioDeviceUnsupportedFormatError;
		if (!e && a->rate != 48000) e = input ? converter(a->rate, 48000, &a->conv) : converter(48000, a->rate, &a->conv);
		if (!e) {
			UInt32 want = (UInt32)(a->rate / 100), have = 0; // 10 ms; only for this program
			AudioValueRange r = {0};
			size = sizeof r;
			p = at(kAudioDevicePropertyBufferFrameSizeRange, side(input));
			if (!AudioObjectGetPropertyData(dev, &p, 0, NULL, &size, &r)) {
				if (want < r.mMinimum) want = (UInt32)r.mMinimum;
				if (want > r.mMaximum) want = (UInt32)r.mMaximum;
			}
			p = at(kAudioDevicePropertyBufferFrameSize, side(input));
			AudioObjectSetPropertyData(dev, &p, 0, NULL, sizeof want, &want); // refused: it keeps its own
			size = sizeof have;
			if (AudioObjectGetPropertyData(dev, &p, 0, NULL, &size, &have) || !have) have = want;
			a->period = (int)MIN(have, RING / 4);
			e = AudioDeviceCreateIOProcID(dev, work, a, &a->proc);
		}
		if (!e) e = AudioDeviceStart(dev, a->proc);
		if (e) {
			*status = (int)e;
			fvAudioClose(a);
			return NULL;
		}
		return a;
	}
}

int fvAudioWait(fvAudio *a, int ms) {
	if (dispatch_semaphore_wait(a->wake, dispatch_time(DISPATCH_TIME_NOW, ms * NSEC_PER_MSEC))) return 0;
	while (!dispatch_semaphore_wait(a->wake, DISPATCH_TIME_NOW)) {} // late: one go for all of them
	return 1;
}

int fvAudioAlive(fvAudio *a) {
	AudioObjectPropertyAddress p = at(kAudioDevicePropertyDeviceIsAlive, kAudioObjectPropertyScopeGlobal);
	UInt32 alive = 0, size = sizeof alive;
	if (AudioObjectGetPropertyData(a->dev, &p, 0, NULL, &size, &alive) || !alive) return 0;
	return rateOf(a->dev) == a->rate && channelsOf(a->dev, a->input) == a->channels ? 1 : -1;
}

static int take(fvAudio *a, float *pcm, int frames) {
	uint32_t r = atomic_load_explicit(&a->out, memory_order_relaxed), w = atomic_load_explicit(&a->in, memory_order_acquire);
	int n = (int)MIN((uint32_t)frames, w - r);
	for (int i = 0; i < n; i++) memcpy(pcm + 2 * i, &a->ring[2 * ((r + i) & (RING - 1))], 8);
	atomic_store_explicit(&a->out, r + n, memory_order_release);
	return n;
}

int fvAudioRead(fvAudio *a, float *pcm, int frames) {
	if (!a->conv) return take(a, pcm, frames);
	int want = (int)(frames * a->rate / 48000) - 16; // what comes out must have room
	int n = take(a, a->piece, MAX(1, MIN(want, PIECE)));
	if (!n) return 0;
	struct feed f = {a->piece, (UInt32)n};
	int got = convert(a->conv, &f, pcm, frames);
	return got ? got : -1; // -1: the converter has taken it in, nothing out yet
}

int fvAudioRoom(fvAudio *a) {
	uint32_t w = atomic_load_explicit(&a->in, memory_order_relaxed), r = atomic_load_explicit(&a->out, memory_order_acquire);
	int want = MAX(2 * a->period, (int)(a->rate / 50)) - (int)(w - r); // two rounds of the device, at least 20 ms
	return want <= 0 ? 0 : (int)(want * 48000 / a->rate);
}

static void put(fvAudio *a, const float *pcm, int n) {
	uint32_t w = atomic_load_explicit(&a->in, memory_order_relaxed), r = atomic_load_explicit(&a->out, memory_order_acquire);
	n = (int)MIN((uint32_t)n, RING - (w - r));
	for (int i = 0; i < n; i++) memcpy(&a->ring[2 * ((w + i) & (RING - 1))], pcm + 2 * i, 8);
	atomic_store_explicit(&a->in, w + n, memory_order_release);
}

void fvAudioWrite(fvAudio *a, const float *pcm, int frames) {
	if (!a->conv) {
		put(a, pcm, frames);
		return;
	}
	struct feed f = {pcm, (UInt32)frames};
	for (;;) {
		int n = convert(a->conv, &f, a->piece, PIECE);
		put(a, a->piece, n);
		if (n < PIECE) return; // all of it is taken in
	}
}

void fvAudioClose(fvAudio *a) {
	if (a->proc) {
		AudioDeviceStop(a->dev, a->proc);
		AudioDeviceDestroyIOProcID(a->dev, a->proc); // waits for a round that is running
	}
	if (a->conv) AudioConverterDispose(a->conv);
	a->wake = nil;
	free(a);
}

int fvMicrophone(void) {
	@autoreleasepool {
		switch ([AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio]) {
		case AVAuthorizationStatusAuthorized: return 1;
		case AVAuthorizationStatusNotDetermined: break;
		default: return -1;
		}
		// Without this text in its Info.plist macOS ends a program that asks. Started in a terminal, macOS asks for the terminal.
		if (![[NSBundle mainBundle] objectForInfoDictionaryKey:@"NSMicrophoneUsageDescription"]) return 1;
		static dispatch_once_t once;
		dispatch_once(&once, ^{ [AVCaptureDevice requestAccessForMediaType:AVMediaTypeAudio completionHandler:^(BOOL ok) {}]; });
		return 0;
	}
}

// ---- for the test: a device that does not exist, moved by hand ----

fvAudio *fvAudioFake(int input, int channels, double rate, int period) {
	fvAudio *a = calloc(1, sizeof *a);
	a->input = input;
	a->channels = channels;
	a->rate = rate;
	a->period = period;
	a->wake = dispatch_semaphore_create(0);
	if (rate != 48000) input ? converter(rate, 48000, &a->conv) : converter(48000, rate, &a->conv);
	return a;
}

void fvAudioRound(fvAudio *a, float *samples, int frames) {
	AudioBufferList l = {1, {{(UInt32)a->channels, (UInt32)(frames * a->channels * 4), samples}}};
	if (a->input) work(0, NULL, &l, NULL, NULL, NULL, a);
	else work(0, NULL, NULL, NULL, &l, NULL, a);
}
