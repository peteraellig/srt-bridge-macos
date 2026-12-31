// SDI on macOS without the DeckLink SDK at build time (build.sh did not find it): no port is found.
// Same interface as sdi_out_mac.h.
#pragma once
#include <cstdint>
#include <stdexcept>
#include <string>
#include <vector>

namespace sdi {

struct Port {
    std::string key, name, model;
    bool playback = false, busy = false;
};

inline std::vector<Port> ports() { return {}; }

class Output {
public:
    struct Counters { uint64_t late = 0, dropped = 0, repeated = 0, black = 0, silent = 0, resyncs = 0; int64_t leadMs = 0, waitMs = 0; };
    struct Status { std::string mode, problem; Counters counters; };
    Output(const std::string&, int) { throw std::runtime_error("this decoder was built without SDI (no DeckLink SDK)"); }
    void picture(const std::vector<unsigned char>&, int, int, int, int, bool, int64_t) {}
    void sound(const std::vector<float>&, int, int, int64_t, int) {}
    Status status() { return {}; }
};

} // namespace sdi
