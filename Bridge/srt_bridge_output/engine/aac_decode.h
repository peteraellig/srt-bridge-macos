// AAC sound (ADTS, as it comes in MPEG-TS) with Apple's AudioToolbox: mono to 8 channels, LC, HE-AAC and HE-AAC v2.
// Every channel is passed on as it arrives: no downmix, no upmix, no limiter, no loudness or dynamic range change.
// The channels come out in the order the sender put them in, as ffmpeg and vMix decode them: what the sender has
// on channel 1 is channel 1 here, also when the 8 channels are 8 separate mono sounds and not 7.1.
//
// Apple's decoder hands the channels out in the order of the elements in the stream (C first, LFE last), whatever
// channel layout it reports (measured 2026-12-18). The order of the sender (WAV order: L R C LFE, back, wide, side)
// comes from the positions of those elements: the channel configuration, or the program config element (PCE).
#pragma once
#include <AudioToolbox/AudioToolbox.h>
#include <algorithm>
#include <cstdint>
#include <cstdlib>
#include <cstring>
#include <numeric>
#include <vector>

class AudioDecoder {
    struct BitReader {
        const uint8_t* p; size_t size, pos = 0;
        BitReader(const uint8_t* d, size_t n) : p(d), size(n * 8) {}
        unsigned get(int n) {
            unsigned v = 0;
            for (int i = 0; i < n; ++i, ++pos) v = (v << 1) | (pos < size ? (p[pos >> 3] >> (7 - (pos & 7))) & 1 : 0);
            return v;
        }
        bool over() const { return pos > size; }
    };
    struct BitWriter {
        std::vector<uint8_t> bytes; size_t pos = 0;
        void put(unsigned v, int n) {
            for (int i = n - 1; i >= 0; --i, ++pos) {
                if ((pos & 7) == 0) bytes.push_back(0);
                if ((v >> i) & 1) bytes.back() |= static_cast<uint8_t>(0x80 >> (pos & 7));
            }
        }
        void align() { pos = (pos + 7) & ~static_cast<size_t>(7); }
    };

    // The channel elements of the stream by position, in stream order (a pair is 2 channels, else 1).
    struct Element { bool pair; int tag; bool operator==(const Element&) const = default; };
    struct Layout {
        std::vector<Element> front, side, back;
        std::vector<int> lfe, assoc;
        std::vector<Element> cc; // coupling channels: no sound of their own
        int tag = 0;
        int channels() const {
            int n = static_cast<int>(lfe.size());
            for (auto* v : {&front, &side, &back}) for (auto& e : *v) n += e.pair ? 2 : 1;
            return n;
        }
        bool operator==(const Layout&) const = default;
    };

    // What the decoder was opened for: a change (other sender, other layout) opens it again.
    struct Format {
        int profile = -1, rateIndex = -1, config = -1;
        Layout pce; // configuration 0 only
        bool operator==(const Format&) const = default;
    };

    AudioConverterRef converter = nullptr;
    Format format;
    int inChannels = 0;
    int frameSize = 1024;         // samples per channel of one frame: 1024, with SBR 2048
    std::vector<int> order;       // output channel c is decoder channel order[c]
    std::vector<uint8_t> pending; // the start of an ADTS frame that continues in the next piece
    int64_t pendingTime = 0;
    AudioBufferList* buffers = nullptr;
    std::vector<float> scratch;
    // The one packet AudioConverterFillComplexBuffer asks for.
    const uint8_t* packet = nullptr;
    UInt32 packetSize = 0;
    AudioStreamPacketDescription description{};

    static constexpr int rates[13] = {96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350};
    static constexpr OSStatus noMoreData = 'nomo';
    static constexpr UInt32 most = 2048; // samples per channel of one frame (HE-AAC; LC gives 1024)

    static OSStatus input(AudioConverterRef, UInt32* count, AudioBufferList* data, AudioStreamPacketDescription** desc, void* self) {
        auto* d = static_cast<AudioDecoder*>(self);
        if (!d->packet) { *count = 0; return noMoreData; }
        data->mNumberBuffers = 1;
        data->mBuffers[0].mData = const_cast<uint8_t*>(d->packet);
        data->mBuffers[0].mDataByteSize = d->packetSize;
        data->mBuffers[0].mNumberChannels = static_cast<UInt32>(d->inChannels);
        d->description = {0, 0, d->packetSize};
        if (desc) *desc = &d->description;
        *count = 1;
        d->packet = nullptr;
        return noErr;
    }

    // The program config element at the start of a raw data block (channel configuration 0).
    static bool readPce(const uint8_t* raw, size_t size, Layout& l) {
        BitReader r(raw, size);
        if (r.get(3) != 5) return false; // ID_PCE: the PCE need not come in every frame
        l = Layout{};
        l.tag = static_cast<int>(r.get(4));
        r.get(2); r.get(4); // object type, rate index (the ADTS header has them)
        const unsigned front = r.get(4), side = r.get(4), back = r.get(4), lfe = r.get(2), assoc = r.get(3), cc = r.get(4);
        if (r.get(1)) r.get(4); // mono mixdown
        if (r.get(1)) r.get(4); // stereo mixdown
        if (r.get(1)) r.get(3); // matrix mixdown
        auto elements = [&](unsigned n, std::vector<Element>& v) {
            for (unsigned i = 0; i < n; ++i) { const bool pair = r.get(1); v.push_back({pair, static_cast<int>(r.get(4))}); }
        };
        elements(front, l.front); elements(side, l.side); elements(back, l.back);
        for (unsigned i = 0; i < lfe; ++i) l.lfe.push_back(static_cast<int>(r.get(4)));
        for (unsigned i = 0; i < assoc; ++i) l.assoc.push_back(static_cast<int>(r.get(4)));
        elements(cc, l.cc);
        return !r.over() && l.channels() > 0;
    }

    // The PCE for the AudioSpecificConfig. Apple's decoder turns down some layouts that ffmpeg writes (octagonal:
    // three elements at the back, none at the side); "apple" moves the first back element to the side, which keeps
    // the elements and their order in the stream and so changes nothing in what comes out.
    static void writePce(BitWriter& w, const Layout& given, int profile, int rateIndex, bool apple) {
        Layout l = given;
        if (apple && l.side.empty() && l.back.size() > 2) { l.side.push_back(l.back.front()); l.back.erase(l.back.begin()); }
        w.put(static_cast<unsigned>(l.tag), 4);
        w.put(static_cast<unsigned>(profile), 2);
        w.put(static_cast<unsigned>(rateIndex), 4);
        w.put(static_cast<unsigned>(l.front.size()), 4);
        w.put(static_cast<unsigned>(l.side.size()), 4);
        w.put(static_cast<unsigned>(l.back.size()), 4);
        w.put(static_cast<unsigned>(l.lfe.size()), 2);
        w.put(static_cast<unsigned>(l.assoc.size()), 3);
        w.put(static_cast<unsigned>(l.cc.size()), 4);
        w.put(0, 3); // no mixdown information
        for (auto* v : {&l.front, &l.side, &l.back}) for (auto& e : *v) { w.put(e.pair, 1); w.put(static_cast<unsigned>(e.tag), 4); }
        for (int t : l.lfe) w.put(static_cast<unsigned>(t), 4);
        for (int t : l.assoc) w.put(static_cast<unsigned>(t), 4);
        for (auto& e : l.cc) { w.put(e.pair, 1); w.put(static_cast<unsigned>(e.tag), 4); }
        w.align();
        w.put(0, 8); // no comment
    }

    // AudioSpecificConfig in an MPEG-4 ES descriptor: the magic cookie of Apple's AAC decoder.
    // he: SBR (for mono also parametric stereo) said outright, at twice the rate, with the AAC core under it.
    std::vector<uint8_t> cookie(bool he, bool apple) const {
        BitWriter asc;
        const unsigned core = static_cast<unsigned>(format.profile + 1);
        asc.put(he ? (format.config == 1 ? 29 : 5) : core, 5);
        asc.put(static_cast<unsigned>(format.rateIndex), 4);
        asc.put(static_cast<unsigned>(format.config), 4);
        if (he) {
            asc.put(static_cast<unsigned>(format.rateIndex - 3), 4); // twice the rate is 3 steps up the table
            asc.put(core, 5);
        }
        asc.put(0, 3); // 1024 samples, no core coder, no extension
        if (format.config == 0) writePce(asc, format.pce, format.profile, format.rateIndex, apple);
        const std::vector<uint8_t>& a = asc.bytes;
        std::vector<uint8_t> dsi = {0x05, static_cast<uint8_t>(a.size())};
        dsi.insert(dsi.end(), a.begin(), a.end());
        std::vector<uint8_t> dcd = {0x04, static_cast<uint8_t>(13 + dsi.size()), 0x40, 0x15, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0};
        dcd.insert(dcd.end(), dsi.begin(), dsi.end());
        std::vector<uint8_t> es = {0x03, static_cast<uint8_t>(3 + dcd.size() + 3), 0, 0, 0};
        es.insert(es.end(), dcd.begin(), dcd.end());
        es.insert(es.end(), {0x06, 0x01, 0x02});
        return es;
    }

    // The channel configurations 1-6 as elements (7 is set apart, see senderOrder).
    static Layout standard(int config) {
        Layout l;
        const Element single{false, 0}, pair{true, 0};
        if (config == 1) l.front = {single};
        else if (config == 2) l.front = {pair};
        else if (config >= 3) l.front = {single, pair};
        if (config == 4) l.back = {single};
        if (config >= 5) l.back = {pair};
        if (config == 6) l.lfe = {0};
        return l;
    }

    // For each output channel the decoder channel (stream order) that goes there.
    static std::vector<int> senderOrder(int config, const Layout& pce) {
        // Configuration 7 is "7.1 wide" in the AAC standard, but encoders, ffmpeg among them, write ordinary 7.1
        // under it: C, L R, side pair, back pair, LFE in the stream (measured 2026-11-17, and vMix decodes it so).
        if (config == 7) return {1, 2, 0, 7, 5, 6, 3, 4};
        const Layout l = config == 0 ? pce : standard(config);
        // WAV order of the positions; what has no place of its own follows in stream order.
        enum { FL, FR, FC, LFE, BL, BR, FLC, FRC, BC, SL, SR, Extra = 100 };
        std::vector<int> rank;
        int extra = Extra;
        auto add = [&](bool pair, int where) {
            if (pair) { rank.push_back(where >= 0 ? where : extra++); rank.push_back(where >= 0 ? where + 1 : extra++); }
            else rank.push_back(where >= 0 ? where : extra++);
        };
        // Front, from the centre outward: the outermost pair is L R, a pair inside it the wide pair.
        int frontPairs = 0, frontSeen = 0;
        bool centre = false;
        for (auto& e : l.front) frontPairs += e.pair;
        for (auto& e : l.front) {
            if (e.pair) { ++frontSeen; add(true, frontSeen == frontPairs ? FL : frontSeen == frontPairs - 1 ? FLC : -1); }
            else { add(false, centre ? -1 : FC); centre = true; }
        }
        bool sides = false;
        for (auto& e : l.side) { add(e.pair, e.pair && !sides ? SL : -1); sides |= e.pair; }
        // Back, from the front to the rear: with no side pair and two pairs at the back, the first is the side pair.
        int backPairs = 0, backSeen = 0;
        bool backCentre = false;
        for (auto& e : l.back) backPairs += e.pair;
        for (auto& e : l.back) {
            if (e.pair) {
                ++backSeen;
                int where = -1;
                if (!sides && backPairs >= 2) where = backSeen == 1 ? SL : backSeen == 2 ? BL : -1;
                else if (backSeen == 1) where = BL;
                add(true, where);
            } else { add(false, backCentre ? -1 : BC); backCentre = true; }
        }
        for (size_t i = 0; i < l.lfe.size(); ++i) add(false, i == 0 ? LFE : -1);
        std::vector<int> o(rank.size());
        std::iota(o.begin(), o.end(), 0);
        std::stable_sort(o.begin(), o.end(), [&](int a, int b) { return rank[static_cast<size_t>(a)] < rank[static_cast<size_t>(b)]; });
        return o;
    }

    void close() {
        if (converter) AudioConverterDispose(converter);
        converter = nullptr;
        std::free(buffers);
        buffers = nullptr;
        channels = rate = 0;
    }

    bool open(const Format& f, int channelCount) {
        close();
        format = f;
        inChannels = channelCount;
        const int core = rates[f.rateIndex];
        // HE-AAC in ADTS says only "LC" at half the rate: open the HE-AAC decoder for rates up to 24 kHz,
        // it plays plain LC as well.
        const bool he = core <= 24000 && f.profile == 1 && f.rateIndex >= 3;
        AudioStreamBasicDescription in{};
        in.mFormatID = !he ? kAudioFormatMPEG4AAC : channelCount == 1 ? kAudioFormatMPEG4AAC_HE_V2 : kAudioFormatMPEG4AAC_HE;
        in.mSampleRate = he ? core * 2 : core;
        in.mChannelsPerFrame = static_cast<UInt32>(channelCount);
        in.mFramesPerPacket = he ? 2048 : 1024;
        frameSize = static_cast<int>(in.mFramesPerPacket);
        AudioStreamBasicDescription out{};
        out.mFormatID = kAudioFormatLinearPCM;
        out.mFormatFlags = kAudioFormatFlagIsFloat | kAudioFormatFlagIsPacked | kAudioFormatFlagIsNonInterleaved | kAudioFormatFlagsNativeEndian;
        out.mSampleRate = in.mSampleRate;
        out.mChannelsPerFrame = static_cast<UInt32>(he && channelCount == 1 ? 2 : channelCount); // parametric stereo
        out.mBitsPerChannel = 32;
        out.mBytesPerFrame = out.mBytesPerPacket = 4;
        out.mFramesPerPacket = 1;
        bool ok = false;
        for (bool apple : {false, true}) {
            if (apple && f.config != 0) break;
            if (AudioConverterNew(&in, &out, &converter) != noErr) { converter = nullptr; return false; }
            const std::vector<uint8_t> c = cookie(he, apple);
            if (AudioConverterSetProperty(converter, kAudioConverterDecompressionMagicCookie, static_cast<UInt32>(c.size()), c.data()) == noErr) { ok = true; break; }
            AudioConverterDispose(converter);
            converter = nullptr;
        }
        if (!ok) return false;
        // No loudness or dynamic range processing (the defaults, set so they stay so).
        UInt32 none = 0;
        AudioConverterSetProperty(converter, kAudioCodecPropertyDynamicRangeControlMode, sizeof none, &none);
        AudioConverterSetProperty(converter, kAudioCodecPropertyProgramTargetLevel, sizeof none, &none);
        channels = static_cast<int>(out.mChannelsPerFrame);
        rate = static_cast<int>(out.mSampleRate);
        order = senderOrder(f.config, f.pce);
        if (static_cast<int>(order.size()) != channels) { order.resize(static_cast<size_t>(channels)); std::iota(order.begin(), order.end(), 0); }
        buffers = static_cast<AudioBufferList*>(std::calloc(1, offsetof(AudioBufferList, mBuffers) + sizeof(AudioBuffer) * static_cast<size_t>(channels)));
        scratch.assign(static_cast<size_t>(channels) * most, 0.0f);
        return true;
    }

    // One ADTS frame. Returns the samples per channel it stands for (0 if it gave no sound).
    template <class F> int frame(const uint8_t* data, size_t size, int64_t time, F&& onSound) {
        BitReader r(data, size);
        r.get(15);
        const bool noCrc = r.get(1);
        Format f;
        f.profile = static_cast<int>(r.get(2));
        f.rateIndex = static_cast<int>(r.get(4));
        r.get(1);
        f.config = static_cast<int>(r.get(3));
        r.get(4); r.get(13); r.get(11);
        const int blocks = static_cast<int>(r.get(2)) + 1;
        const size_t header = noCrc ? 7 : 9;
        if (f.rateIndex > 12 || blocks != 1 || size <= header) { ++errors; return 0; }
        const uint8_t* raw = data + header;
        const size_t rawSize = size - header;
        int count = f.config == 7 ? 8 : f.config;
        if (f.config == 0) {
            if (!readPce(raw, rawSize, f.pce)) {
                if (format.config != 0) { ++errors; return 0; } // no layout known yet
                f.pce = format.pce;
            }
            count = f.pce.channels();
        }
        if (!converter || !(f == format)) {
            if (f == format && !converter) { ++errors; return 0; } // this format did not open: do not try every frame
            if (!open(f, count)) { format = f; ++errors; return 0; }
        }
        packet = raw;
        packetSize = static_cast<UInt32>(rawSize);
        UInt32 got = most;
        buffers->mNumberBuffers = static_cast<UInt32>(channels);
        for (int c = 0; c < channels; ++c) {
            buffers->mBuffers[c].mNumberChannels = 1;
            buffers->mBuffers[c].mDataByteSize = most * 4;
            buffers->mBuffers[c].mData = scratch.data() + static_cast<size_t>(c) * most;
        }
        const OSStatus s = AudioConverterFillComplexBuffer(converter, input, this, &got, buffers, nullptr);
        packet = nullptr;
        if (s != noErr && s != noMoreData) { ++errors; AudioConverterReset(converter); return 0; }
        if (got == 0) return 0;
        const int n = static_cast<int>(got);
        std::vector<float> planar(static_cast<size_t>(n) * channels);
        for (int c = 0; c < channels; ++c)
            std::memcpy(planar.data() + static_cast<size_t>(c) * n, scratch.data() + static_cast<size_t>(order[static_cast<size_t>(c)]) * most, static_cast<size_t>(n) * 4);
        // A short frame lacks samples at its start (with SBR the first frame after opening gives 1086 of 2048):
        // its sound begins that much later, so ffmpeg and Apple put each sound at the same moment (measured).
        const int64_t skipped = n < frameSize ? static_cast<int64_t>(frameSize - n) * 10000000 / rate : 0;
        onSound(planar, n, channels, time + skipped, rate);
        return std::max(n, frameSize);
    }

public:
    int channels = 0, rate = 0;
    uint64_t errors = 0;

    AudioDecoder() = default;
    ~AudioDecoder() { close(); }
    AudioDecoder(const AudioDecoder&) = delete;
    AudioDecoder& operator=(const AudioDecoder&) = delete;

    // One PES payload (one or more ADTS frames). onSound(planar float, samples per channel, channels, time, rate).
    template <class F> void decode(const uint8_t* data, size_t size, int64_t time, F&& onSound) {
        std::vector<uint8_t> joined;
        if (!pending.empty()) {
            // The rest of a frame that began in the last piece: it keeps the time it began with.
            joined = std::move(pending);
            joined.insert(joined.end(), data, data + size);
            data = joined.data();
            size = joined.size();
            time = pendingTime;
            pending.clear();
        }
        size_t p = 0;
        while (p + 7 <= size) {
            if (data[p] != 0xFF || (data[p + 1] & 0xF6) != 0xF0) {
                ++errors; // not an ADTS frame here: look for the next one
                ++p;
                while (p + 1 < size && !(data[p] == 0xFF && (data[p + 1] & 0xF6) == 0xF0)) ++p;
                continue;
            }
            const size_t length = (static_cast<size_t>(data[p + 3] & 3) << 11) | (static_cast<size_t>(data[p + 4]) << 3) | (data[p + 5] >> 5);
            if (length < 7) { ++errors; ++p; continue; }
            if (p + length > size) break;
            const int n = frame(data + p, length, time, onSound);
            if (n > 0 && rate > 0) time += static_cast<int64_t>(n) * 10000000 / rate;
            p += length;
        }
        if (p < size && size - p < 8192) { pending.assign(data + p, data + size); pendingTime = time; }
    }
};
