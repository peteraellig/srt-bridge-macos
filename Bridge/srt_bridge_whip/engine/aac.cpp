// srt_bridge_aac: turns the Opus sound of a WHIP sender into AAC (ADTS) for the MPEG-TS stream.
// Started by srt-bridge-whip, which talks to it over stdin and stdout (binary, little endian).
//
// stdin, one record after the other:
//   u8 kind, i64 pts (48 kHz samples), u32 len, len bytes
//   kind 1 = Opus packet, kind 2 = lost packet (len = missing samples, no bytes follow), kind 3 = new sender (reset)
// stdout, one record per AAC frame:
//   i64 pts (48 kHz samples, first sample of the frame), u32 len, len bytes ADTS
// stderr: one JSON line at the start ({"ready":...}), then messages for the log.
//
// AAC-LC stereo 48 kHz with Apple's AudioToolbox. The delay of the encoder is taken off the
// timestamps, so sound and picture stay together.
#include "aac_encode.h"
#include "opus.h"
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <vector>

static const int kRate = 48000;
static const int kChannels = 2;
static const int kMaxOpusSamples = 5760; // 120 ms, the longest Opus packet

static bool readAll(void* buf, size_t n) {
    return n == 0 || fread(buf, 1, n, stdin) == n;
}

struct State {
    OpusDecoder* dec = nullptr;
    AacEncoder enc;
    int bitrate = 192000;
    bool started = false;
    int64_t basePts = 0;       // pts of the first sample fed since the last reset
    int64_t fed = 0;           // samples (per channel) fed since basePts
    std::vector<float> waiting; // interleaved, less than one AAC frame
};

static void writeFrame(int64_t pts, const uint8_t* data, size_t size) {
    const uint32_t len = (uint32_t)size;
    fwrite(&pts, 8, 1, stdout);
    fwrite(&len, 4, 1, stdout);
    fwrite(data, 1, len, stdout);
    fflush(stdout);
}

// feed takes interleaved 16-bit stereo samples and writes every finished AAC frame.
static bool feed(State& s, const int16_t* pcm, int samples) {
    for (int i = 0; i < samples * kChannels; i++) s.waiting.push_back((float)pcm[i] / 32768.0f);
    s.fed += samples;
    const size_t need = (size_t)AacEncoder::frame * kChannels;
    size_t used = 0;
    while (s.waiting.size() - used >= need) {
        const int64_t pts = s.basePts + s.fed - (int64_t)(s.waiting.size() - used) / kChannels;
        if (!s.enc.encode(s.waiting.data() + used, pts, writeFrame)) {
            fprintf(stderr, "AAC encoder error %d\n", (int)s.enc.error);
            return false;
        }
        used += need;
    }
    s.waiting.erase(s.waiting.begin(), s.waiting.begin() + (std::ptrdiff_t)used);
    return true;
}

static bool reset(State& s, int64_t pts) {
    if (!s.enc.open(s.bitrate)) {
        fprintf(stderr, "AAC encoder could not be opened\n");
        return false;
    }
    opus_decoder_ctl(s.dec, OPUS_RESET_STATE);
    s.started = true;
    s.basePts = pts;
    s.fed = 0;
    s.waiting.clear();
    return true;
}

int main(int argc, char** argv) {
    State s;
    for (int i = 1; i + 1 < argc; i++) {
        if (!strcmp(argv[i], "--bitrate")) s.bitrate = atoi(argv[i + 1]);
    }
    if (s.bitrate < 64000 || s.bitrate > 320000) s.bitrate = 192000;
    int err = 0;
    s.dec = opus_decoder_create(kRate, kChannels, &err);
    if (!s.dec || err != OPUS_OK || !s.enc.open(s.bitrate)) {
        fprintf(stderr, "{\"ready\":false,\"error\":\"codec could not be opened\"}\n");
        return 1;
    }
    fprintf(stderr, "{\"ready\":true,\"delay\":%d,\"frame\":%d,\"bitrate\":%d,\"opus\":\"%s\"}\n", s.enc.delay, AacEncoder::frame, s.enc.bitrate, opus_get_version_string());
    fflush(stderr);

    std::vector<int16_t> pcm(kMaxOpusSamples * kChannels);
    std::vector<uint8_t> packet;
    for (;;) {
        uint8_t kind;
        int64_t pts;
        uint32_t len;
        if (!readAll(&kind, 1) || !readAll(&pts, 8) || !readAll(&len, 4)) break; // pipe closed: the end
        if (kind == 1) {
            if (len > 4000) return 2;
            packet.resize(len);
            if (!readAll(packet.data(), len)) break;
        }
        if (kind == 3) {
            s.started = false;
            continue;
        }
        if (!s.started && !reset(s, pts)) return 3;
        // Where this packet belongs on the timeline of the encoder.
        int64_t expect = s.basePts + s.fed;
        int64_t gap = pts - expect;
        if (gap > kRate || gap < -kRate / 10) {
            // More than a second missing, or far too early: start again from here.
            if (!reset(s, pts)) return 3;
            gap = 0;
        }
        while (gap > 0) { // a hole the sender did not tell about: filled with silence, the timeline stays
            int n = gap > kMaxOpusSamples ? kMaxOpusSamples : (int)gap;
            std::fill(pcm.begin(), pcm.begin() + n * kChannels, (int16_t)0);
            if (!feed(s, pcm.data(), n)) return 4;
            gap -= n;
        }
        int samples = 0;
        if (kind == 1) {
            samples = opus_decode(s.dec, packet.data(), (opus_int32)len, pcm.data(), kMaxOpusSamples, 0);
        } else if (kind == 2) {
            int want = (int)len;
            if (want <= 0 || want > kMaxOpusSamples) want = 960;
            samples = opus_decode(s.dec, nullptr, 0, pcm.data(), want, 0); // packet loss concealment
        }
        if (samples < 0) {
            fprintf(stderr, "Opus decode error %d\n", samples);
            continue;
        }
        int skip = gap < 0 ? (int)(-gap) : 0; // overlaps what was fed already
        if (skip >= samples) continue;
        if (!feed(s, pcm.data() + skip * kChannels, samples - skip)) return 4;
    }
    s.enc.close();
    if (s.dec) opus_decoder_destroy(s.dec);
    return 0;
}
