// Sound devices of the Mac (coreaudio_darwin.m) for coreaudio_darwin.go. Sound is always pairs left/right, float.
#pragma once

typedef struct fvAudio fvAudio;

// fvAudioList calls back into Go (fvGoDevice) for every device that has channels in this direction.
int fvAudioList(int input, void *to);
// fvAudioOpen opens and starts the device with this UID; NULL = failed, *status tells why (0 = not plugged in).
fvAudio *fvAudioOpen(const char *uid, int input, int *status);
int fvAudioWait(fvAudio *a, int ms); // 1 = the device has worked, 0 = nothing within this time
int fvAudioAlive(fvAudio *a);        // 0 = gone, -1 = its sample rate or number of channels has changed
int fvAudioRead(fvAudio *a, float *pcm, int frames);  // at 48 kHz; returns the frames there were
int fvAudioRoom(fvAudio *a);                          // frames at 48 kHz the device wants now
void fvAudioWrite(fvAudio *a, const float *pcm, int frames);
void fvAudioClose(fvAudio *a);

// fvMicrophone: 1 = allowed, 0 = macOS is asking the user, -1 = refused.
int fvMicrophone(void);

// For the test: converts pairs from one rate to the other, in pieces; returns the frames written to out.
int fvAudioConvert(double from, double to, const float *in, int frames, int piece, float *out, int room);

// For the test: a device that does not exist, moved round by round.
fvAudio *fvAudioFake(int input, int channels, double rate, int period);
void fvAudioRound(fvAudio *a, float *samples, int frames);
