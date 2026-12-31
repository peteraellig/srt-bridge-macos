// SDI on macOS without the DeckLink SDK at build time (build-media.sh did not find it): no port is found, an SDI input or
// output fails with a clear message. Same names as sdi_input_mac.h / sdi_out_mac.h.
#pragma once
#include <cstdint>
#include <iostream>
#include <stdexcept>
#include <string>
#include <vector>

struct ComScope{};
inline std::string sdiJson(const std::string& value){std::string out="\"";const char hex[]="0123456789abcdef";for(unsigned char c:value){if(c=='"'||c=='\\'){out+='\\';out+=char(c);}else if(c<32){out+="\\u00";out+=hex[c>>4];out+=hex[c&15];}else out+=char(c);}return out+'"';}
inline std::vector<int*> sdiDevices(){return {};}
inline std::string sdiName(int*){return "SDI";}
inline void listSdi(){std::cout<<"[]\n";}
class SdiInput:public MediaInput {
public:
    explicit SdiInput(int){throw std::runtime_error("this media program was built without SDI (no DeckLink SDK)");}
    OMTMediaFrame* read(int)override{return nullptr;}
    InputTraffic traffic()override{return {};}
};

namespace sdi {
inline std::vector<int*> devices(){return {};}
inline std::string deviceKey(int*,int index){return "index-"+std::to_string(index);}
class Output {
public:
    struct Counters { uint64_t late = 0, dropped = 0, repeated = 0, black = 0, silent = 0, resyncs = 0; int64_t leadMs = 0, waitMs = 0; };
    struct Status { std::string mode, problem; Counters counters; };
    Output(const std::string&, int) { throw std::runtime_error("this media program was built without SDI (no DeckLink SDK)"); }
    void picture(const std::vector<unsigned char>&, int, int, int, int, bool, int64_t) {}
    void sound(const std::vector<float>&, int, int, int64_t, int) {}
    Status status() { return {}; }
};
}
