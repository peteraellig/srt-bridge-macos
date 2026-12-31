// Decoder of macOS (VideoToolbox): H.264 / HEVC pictures as NV12.
// HEVC is part of every Mac. VideoToolbox hands out the pictures in decode order; they are put into display order
// here: the depth of that queue grows by itself when a picture comes too late.
#pragma once
#include <CoreMedia/CoreMedia.h>
#include <CoreVideo/CoreVideo.h>
#include <VideoToolbox/VideoToolbox.h>
#include <algorithm>
#include <climits>
#include <cstdint>
#include <cstring>
#include <mutex>
#include <stdexcept>
#include <string>
#include <vector>

// One decoded picture, NV12, still inside the decoder's buffer.
struct Nv12 {
    const uint8_t* luma;
    const uint8_t* chroma;
    int stride, width, height;
    bool interlaced;
    int64_t time; // 100 ns
};

class VideoDecoder {
    struct Decoded { CVPixelBufferRef buffer; int64_t time; };

    const bool hevc;
    std::vector<uint8_t> vps, sps;
    std::vector<std::vector<uint8_t>> pps; // every distinct PPS of the current SPS
    bool changed = false;                  // new parameter sets: a new session before the next picture
    CMVideoFormatDescriptionRef format = nullptr;
    VTDecompressionSessionRef session = nullptr;
    std::mutex mutex;
    std::vector<Decoded> fresh;   // filled by the callback
    std::vector<Decoded> pending; // waiting for display order
    size_t depth = 0;
    int64_t lastOut = LLONG_MIN;
    std::vector<uint8_t> sample, chromaCopy;

    static void callback(void* self, void*, OSStatus status, VTDecodeInfoFlags flags, CVImageBufferRef image, CMTime pts, CMTime) {
        auto* d = static_cast<VideoDecoder*>(self);
        std::lock_guard lock(d->mutex);
        if (status != noErr || !image || (flags & kVTDecodeInfo_FrameDropped)) { ++d->errors; return; }
        const int64_t time = CMTIME_IS_NUMERIC(pts) ? CMTimeConvertScale(pts, 10000000, kCMTimeRoundingMethod_RoundHalfAwayFromZero).value : 0;
        d->fresh.push_back({CVPixelBufferRetain(image), time});
    }

    void closeSession() {
        if (session) {
            VTDecompressionSessionWaitForAsynchronousFrames(session);
            VTDecompressionSessionInvalidate(session);
            CFRelease(session);
            session = nullptr;
        }
        if (format) { CFRelease(format); format = nullptr; }
    }

    bool openSession() {
        closeSession();
        if (sps.empty() || pps.empty() || (hevc && vps.empty())) return false;
        std::vector<const uint8_t*> sets;
        std::vector<size_t> sizes;
        if (hevc) { sets.push_back(vps.data()); sizes.push_back(vps.size()); }
        sets.push_back(sps.data()); sizes.push_back(sps.size());
        for (auto& p : pps) { sets.push_back(p.data()); sizes.push_back(p.size()); }
        OSStatus s = hevc ? CMVideoFormatDescriptionCreateFromHEVCParameterSets(nullptr, sets.size(), sets.data(), sizes.data(), 4, nullptr, &format)
                          : CMVideoFormatDescriptionCreateFromH264ParameterSets(nullptr, sets.size(), sets.data(), sizes.data(), 4, &format);
        if (s != noErr) { ++errors; format = nullptr; return false; }
        const int32_t pixel = kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange; // NV12, video levels
        CFNumberRef number = CFNumberCreate(nullptr, kCFNumberSInt32Type, &pixel);
        const void* keys[] = {kCVPixelBufferPixelFormatTypeKey};
        const void* values[] = {number};
        CFDictionaryRef attributes = CFDictionaryCreate(nullptr, keys, values, 1, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
        VTDecompressionOutputCallbackRecord record{callback, this};
        s = VTDecompressionSessionCreate(nullptr, format, nullptr, attributes, &record, &session);
        CFRelease(attributes);
        CFRelease(number);
        if (s != noErr) {
            session = nullptr;
            throw std::runtime_error(std::string("macOS has no decoder for ") + (hevc ? "HEVC" : "H.264") + " in this format (" + std::to_string(s) + ")");
        }
        VTSessionSetProperty(session, kVTDecompressionPropertyKey_RealTime, kCFBooleanTrue);
        return true;
    }

    // Parameter sets: kept, and a change opens a new session. Returns true for a NAL unit that goes into the picture.
    bool parameter(const uint8_t* nal, size_t size) {
        const int type = hevc ? (nal[0] >> 1) & 0x3F : nal[0] & 0x1F;
        auto keep = [&](std::vector<uint8_t>& slot) {
            if (slot.size() != size || memcmp(slot.data(), nal, size) != 0) { slot.assign(nal, nal + size); changed = true; return true; }
            return false;
        };
        const int vpsType = hevc ? 32 : -1, spsType = hevc ? 33 : 7, ppsType = hevc ? 34 : 8, audType = hevc ? 35 : 9;
        if (type == vpsType) { keep(vps); return false; }
        if (type == spsType) { if (keep(sps)) pps.clear(); return false; }
        if (type == ppsType) {
            for (auto& p : pps) if (p.size() == size && memcmp(p.data(), nal, size) == 0) return false;
            if (pps.size() >= 16) pps.erase(pps.begin());
            pps.emplace_back(nal, nal + size);
            changed = true;
            return false;
        }
        return type != audType; // the access unit delimiter is not part of a sample
    }

    template <class F> void emit(Decoded& d, F&& onPicture) {
        CVPixelBufferRef b = d.buffer;
        if (CVPixelBufferLockBaseAddress(b, kCVPixelBufferLock_ReadOnly) != kCVReturnSuccess || CVPixelBufferGetPlaneCount(b) < 2) {
            ++errors;
            CVPixelBufferRelease(b);
            return;
        }
        Nv12 picture{};
        picture.luma = static_cast<const uint8_t*>(CVPixelBufferGetBaseAddressOfPlane(b, 0));
        picture.chroma = static_cast<const uint8_t*>(CVPixelBufferGetBaseAddressOfPlane(b, 1));
        picture.stride = static_cast<int>(CVPixelBufferGetBytesPerRowOfPlane(b, 0));
        const int chromaStride = static_cast<int>(CVPixelBufferGetBytesPerRowOfPlane(b, 1));
        const int chromaRows = static_cast<int>(CVPixelBufferGetHeightOfPlane(b, 1));
        if (chromaStride != picture.stride) { // the conversion reads both planes with one stride
            chromaCopy.resize(static_cast<size_t>(picture.stride) * chromaRows);
            const int row = std::min(chromaStride, picture.stride);
            for (int y = 0; y < chromaRows; ++y)
                memcpy(chromaCopy.data() + static_cast<size_t>(y) * picture.stride, picture.chroma + static_cast<size_t>(y) * chromaStride, row);
            picture.chroma = chromaCopy.data();
        }
        picture.width = static_cast<int>(CVPixelBufferGetWidth(b));
        picture.height = static_cast<int>(CVPixelBufferGetHeight(b));
        const CGRect clean = CVImageBufferGetCleanRect(b);
        if (clean.size.width > 0 && clean.size.height > 0 && clean.size.width <= picture.width && clean.size.height <= picture.height) {
            picture.width = static_cast<int>(clean.size.width);
            picture.height = static_cast<int>(clean.size.height);
        }
        if (picture.height == 1088) picture.height = 1080;
        picture.interlaced = false;
        if (CFTypeRef fields = CVBufferCopyAttachment(b, kCVImageBufferFieldCountKey, nullptr)) {
            int count = 1;
            if (CFGetTypeID(fields) == CFNumberGetTypeID()) CFNumberGetValue(static_cast<CFNumberRef>(fields), kCFNumberIntType, &count);
            picture.interlaced = count == 2;
            CFRelease(fields);
        }
        picture.time = d.time;
        onPicture(picture);
        CVPixelBufferUnlockBaseAddress(b, kCVPixelBufferLock_ReadOnly);
        CVPixelBufferRelease(b);
    }

    // Display order: the picture with the earliest time leaves once more than `depth` are waiting. One that would
    // leave after a later one was shown is dropped and the queue gets deeper (at the start of a stream with B pictures).
    template <class F> void deliver(F&& onPicture, bool all) {
        {
            std::lock_guard lock(mutex);
            pending.insert(pending.end(), fresh.begin(), fresh.end());
            fresh.clear();
        }
        while (!pending.empty() && (all || pending.size() > depth)) {
            auto first = std::min_element(pending.begin(), pending.end(), [](const Decoded& a, const Decoded& b) { return a.time < b.time; });
            Decoded d = *first;
            pending.erase(first);
            if (lastOut != LLONG_MIN && d.time < lastOut) {
                if (lastOut - d.time > 10000000) lastOut = LLONG_MIN; // more than 1 s back: a new start, not a late picture
                else {
                    if (depth < 16) ++depth;
                    CVPixelBufferRelease(d.buffer);
                    continue;
                }
            }
            lastOut = d.time;
            emit(d, onPicture);
        }
    }

public:
    uint64_t errors = 0;

    explicit VideoDecoder(bool isHevc) : hevc(isHevc) {}
    ~VideoDecoder() {
        closeSession();
        for (auto& d : fresh) CVPixelBufferRelease(d.buffer);
        for (auto& d : pending) CVPixelBufferRelease(d.buffer);
    }
    VideoDecoder(const VideoDecoder&) = delete;
    VideoDecoder& operator=(const VideoDecoder&) = delete;

    // One access unit (Annex B) in, zero or more pictures out.
    template <class F> void decode(const uint8_t* data, size_t size, int64_t time, F&& onPicture) {
        sample.clear();
        // Split at the start codes (00 00 01, also 00 00 00 01); each NAL unit gets a 4 byte length instead.
        size_t at = 0, begin = SIZE_MAX;
        auto add = [&](size_t from, size_t to) {
            while (to > from && data[to - 1] == 0) --to; // trailing zeros belong to the next start code
            if (to <= from) return;
            if (!parameter(data + from, to - from)) return;
            const uint32_t length = static_cast<uint32_t>(to - from);
            const uint8_t prefix[4] = {uint8_t(length >> 24), uint8_t(length >> 16), uint8_t(length >> 8), uint8_t(length)};
            sample.insert(sample.end(), prefix, prefix + 4);
            sample.insert(sample.end(), data + from, data + to);
        };
        while (at + 3 <= size) {
            if (data[at] == 0 && data[at + 1] == 0 && data[at + 2] == 1) {
                if (begin != SIZE_MAX) add(begin, at);
                at += 3;
                begin = at;
            } else ++at;
        }
        if (begin != SIZE_MAX) add(begin, size);
        if (changed) {
            // Pictures of the old format first, then the new session.
            if (session) { VTDecompressionSessionWaitForAsynchronousFrames(session); deliver(onPicture, true); }
            changed = false;
            if (!openSession()) { if (!sample.empty() && !sps.empty()) changed = true; return; }
        }
        if (!session || sample.empty()) return; // no parameter sets yet: wait for the next key picture

        CMBlockBufferRef block = nullptr;
        if (CMBlockBufferCreateWithMemoryBlock(nullptr, nullptr, sample.size(), nullptr, nullptr, 0, sample.size(), 0, &block) != noErr) { ++errors; return; }
        CMBlockBufferReplaceDataBytes(sample.data(), block, 0, sample.size());
        CMSampleTimingInfo timing{kCMTimeInvalid, CMTimeMake(time, 10000000), kCMTimeInvalid};
        const size_t sampleSize = sample.size();
        CMSampleBufferRef buffer = nullptr;
        OSStatus s = CMSampleBufferCreateReady(nullptr, block, format, 1, 1, &timing, 1, &sampleSize, &buffer);
        CFRelease(block);
        if (s != noErr) { ++errors; return; }
        VTDecodeInfoFlags info = 0;
        s = VTDecompressionSessionDecodeFrame(session, buffer, 0, nullptr, &info);
        CFRelease(buffer);
        if (s == kVTInvalidSessionErr) { changed = true; ++errors; return; } // e.g. after sleep: a new session next time
        if (s != noErr) { ++errors; return; }
        VTDecompressionSessionWaitForAsynchronousFrames(session);
        deliver(onPicture, false);
    }
};
