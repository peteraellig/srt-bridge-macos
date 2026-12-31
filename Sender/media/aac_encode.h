// AAC-LC stereo, 48 kHz, with Apple's AudioToolbox: whole ADTS frames, as MPEG-TS carries them.
// Same file in the SRT Bridge (WHIP input) and in FastVideo Sender and Receiver.
//
// Every 1024 samples fed give one frame at once. Its first sample lies `delay` samples (2112) before the first
// sample just fed; encode() hands out that distance already taken off, so sound and picture stay together.
#pragma once
#include <AudioToolbox/AudioToolbox.h>
#include <algorithm>
#include <cstdint>
#include <cstring>
#include <vector>

class AacEncoder {
    AudioConverterRef converter = nullptr;
    const float* source = nullptr; // interleaved, for the one call of AudioConverterFillComplexBuffer
    UInt32 left = 0;
    std::vector<uint8_t> out;
    std::vector<int64_t> starts; // where the last frames fed lie on the timeline, the newest last

    static constexpr OSStatus noMoreData = 'nomo';
    static constexpr size_t header = 7;

    static OSStatus input(AudioConverterRef, UInt32* count, AudioBufferList* data, AudioStreamPacketDescription**, void* self) {
        auto* e = static_cast<AacEncoder*>(self);
        if (!e->left) { *count = 0; return noMoreData; }
        const UInt32 n = std::min(*count, e->left);
        data->mNumberBuffers = 1;
        data->mBuffers[0] = {2, n * 8, const_cast<float*>(e->source)};
        e->source += n * 2;
        e->left -= n;
        *count = n;
        return noErr;
    }

public:
    static constexpr int frame = 1024, rate = 48000;
    int delay = 0;   // samples the encoder holds back
    int bitrate = 0; // as set: the encoder takes 64 to 320 kbit/s
    OSStatus error = noErr;

    AacEncoder() = default;
    ~AacEncoder() { close(); }
    AacEncoder(const AacEncoder&) = delete;
    AacEncoder& operator=(const AacEncoder&) = delete;

    void close() {
        if (converter) AudioConverterDispose(converter);
        converter = nullptr;
        starts.clear();
    }

    // Constant bit rate: the transport stream is planned with it.
    bool open(int bitsPerSecond) {
        close();
        AudioStreamBasicDescription in{rate, kAudioFormatLinearPCM, kAudioFormatFlagsNativeFloatPacked, 8, 1, 8, 2, 32, 0}, aac{};
        aac.mFormatID = kAudioFormatMPEG4AAC;
        aac.mSampleRate = rate;
        aac.mChannelsPerFrame = 2;
        aac.mFramesPerPacket = frame;
        if ((error = AudioConverterNew(&in, &aac, &converter)) != noErr) { converter = nullptr; return false; }
        bitrate = std::clamp(bitsPerSecond, 64000, 320000);
        UInt32 mode = kAudioCodecBitRateControlMode_Constant, bits = static_cast<UInt32>(bitrate), quality = kAudioConverterQuality_High, size = 4, most = 0;
        AudioConverterPrimeInfo prime{};
        UInt32 primeSize = sizeof prime;
        if ((error = AudioConverterSetProperty(converter, kAudioCodecPropertyBitRateControlMode, 4, &mode)) != noErr ||
            (error = AudioConverterSetProperty(converter, kAudioConverterEncodeBitRate, 4, &bits)) != noErr ||
            (error = AudioConverterSetProperty(converter, kAudioConverterCodecQuality, 4, &quality)) != noErr ||
            (error = AudioConverterGetProperty(converter, kAudioConverterPropertyMaximumOutputPacketSize, &size, &most)) != noErr ||
            (error = AudioConverterGetProperty(converter, kAudioConverterPrimeInfo, &primeSize, &prime)) != noErr) { close(); return false; }
        delay = static_cast<int>(prime.leadingFrames);
        out.resize(header + most);
        return true;
    }

    // 1024 samples per channel, interleaved, the first one at `pts` (48 kHz samples).
    // onFrame(pts of the first sample in the frame, ADTS frame, bytes). False: the encoder failed (see error).
    template <class F> bool encode(const float* interleaved, int64_t pts, F&& onFrame) {
        // After a jump of the timeline the frames still in the encoder keep the time they were fed with.
        const size_t back = static_cast<size_t>((delay + frame - 1) / frame); // frames before the newest one
        while (starts.size() < back) starts.push_back(pts - static_cast<int64_t>(back - starts.size()) * frame);
        starts.push_back(pts);
        source = interleaved;
        left = frame;
        AudioBufferList list;
        list.mNumberBuffers = 1;
        list.mBuffers[0] = {2, static_cast<UInt32>(out.size() - header), out.data() + header};
        UInt32 packets = 1;
        AudioStreamPacketDescription d{};
        error = AudioConverterFillComplexBuffer(converter, input, this, &packets, &list, &d);
        const int64_t at = starts.front() + static_cast<int64_t>(back) * frame - delay;
        starts.erase(starts.begin());
        if (error != noErr && error != noMoreData) return false;
        error = noErr;
        if (packets == 0 || d.mDataByteSize == 0) return true;
        if (d.mStartOffset) std::memmove(out.data() + header, out.data() + header + d.mStartOffset, d.mDataByteSize);
        const size_t n = header + d.mDataByteSize;
        // ADTS: MPEG-4, no CRC, LC, 48 kHz, 2 channels, one block
        const uint8_t h[header] = {0xFF, 0xF1, 0x4C, static_cast<uint8_t>(0x80 | (n >> 11)), static_cast<uint8_t>(n >> 3), static_cast<uint8_t>((n << 5) | 0x1F), 0xFC};
        std::memcpy(out.data(), h, header);
        onFrame(at, out.data(), n);
        return true;
    }
};
