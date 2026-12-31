// GPU path of the send side on macOS: not used. VideoToolbox takes the picture from system memory (CPU path, cpu_convert.h).
// The same names as gpu_path.h, so the tile code compiles unchanged; a Scaler never opens.
#pragma once
#include <memory>
#include <mutex>
#include <stdexcept>
#include <string>
extern "C" {
#include <libavutil/buffer.h>
#include <libavutil/frame.h>
}

namespace gpu {
struct Picture {int width=0,height=0;const void* owner=nullptr;};
enum class Vendor {nvidia,intel};
class Device {
public:
    std::string name;
    static std::shared_ptr<Device> get(Vendor=Vendor::nvidia){throw std::runtime_error("no GPU path on this system");}
    static long lost(){return 0;} // VideoToolbox reports its own errors, the tile opens it again
    std::shared_ptr<Picture> upload(const uint8_t*,int,int,int){throw std::runtime_error("no GPU path on this system");}
};
class Scaler {
    std::shared_ptr<Device> dev;
public:
    AVBufferRef* frames=nullptr;
    Scaler(std::shared_ptr<Device> d,int,int,bool,bool,int,int):dev(std::move(d)){throw std::runtime_error("no GPU path on this system");}
    const std::shared_ptr<Device>& device() const {return dev;}
    void convert(const Picture&,AVFrame*){}
};
struct Slot {std::mutex m;std::shared_ptr<Picture> picture;};
}
