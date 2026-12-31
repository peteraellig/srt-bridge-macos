// DeckLink input on macOS: the counterpart of sdi_input.h (Windows, COM and ATL), same behaviour and the same functions
// for media.cpp (sdiJson, sdiDevices, sdiName, listSdi, SdiInput). The DeckLink API of the Mac SDK is loaded from the
// installed Desktop Video by DeckLinkAPIDispatch.cpp; the helpers (sdi::Ref instead of CComPtr, CFString names,
// device keys) come from sdi_out_mac.h. The pixels are read through IDeckLinkVideoBuffer (DeckLink 15+).
// A lock file per port instead of the named mutex of SDI Converter 2. Keep the capture logic in step with sdi_input.h.
#pragma once
#include "sdi_out_mac.h"

struct ComScope{}; // no COM on macOS
#include "low_latency_queue.h"
#include <cstdlib>
#include <iostream>
#include <mutex>
#include <optional>

inline void sdiCheck(HRESULT result,const char* action){if(result!=S_OK)throw std::runtime_error(std::string(action)+" HRESULT="+std::to_string((unsigned)result));}
inline std::string sdiJson(const std::string& value){std::string out="\"";const char hex[]="0123456789abcdef";for(unsigned char c:value){if(c=='"'||c=='\\'){out+='\\';out+=char(c);}else if(c<32){out+="\\u00";out+=hex[c>>4];out+=hex[c&15];}else out+=char(c);}return out+'"';}
inline std::vector<sdi::Ref<IDeckLink>> sdiDevices(){return sdi::devices();}
inline std::string sdiName(IDeckLink* device){return sdi::deviceName(device);}
inline std::string sdiKey(IDeckLink* device,int index){return sdi::deviceKey(device,index);}
inline bool sdiCapable(IDeckLink* d){return (sdi::attribute(d,BMDDeckLinkVideoIOSupport,0)&bmdDeviceSupportsCapture)!=0;}
inline bool sdiBusy(IDeckLink* d,int64_t& busy){sdi::Ref<IDeckLinkStatus> s;return d->QueryInterface(IID_IDeckLinkStatus,(void**)&s)==S_OK&&s&&s->GetInt(bmdDeckLinkStatusBusy,&busy)==S_OK;}
// Without Blackmagic Desktop Video there is no iterator: an empty list, as on Windows.
inline void listSdi(){auto all=sdiDevices();std::cout<<'[';for(size_t i=0;i<all.size();++i){if(i)std::cout<<',';int64_t busy=0;bool known=sdiBusy(all[i],busy);std::cout<<"{\"port\":"<<i+1<<",\"name\":"<<sdiJson(sdiName(all[i]))<<",\"key\":"<<sdiJson(sdiKey(all[i],int(i)))<<",\"capture\":"<<(sdiCapable(all[i])?"true":"false")<<",\"busy\":"<<(known?std::to_string(busy):"null")<<'}';}std::cout<<"]\n";}

struct SdiMode{BMDDisplayMode id=bmdModeUnknown;int width=0,height=0,n=0,d=1;bool interlaced=false;};
inline SdiMode sdiMode(IDeckLinkDisplayMode* m){SdiMode mode;mode.id=m->GetDisplayMode();mode.width=int(m->GetWidth());mode.height=int(m->GetHeight());BMDTimeValue duration=0;BMDTimeScale scale=0;sdiCheck(m->GetFrameRate(&duration,&scale),"SDI frame rate");mode.n=int(scale);mode.d=int(duration);auto dominance=m->GetFieldDominance();mode.interlaced=dominance==bmdUpperFieldFirst||dominance==bmdLowerFieldFirst;if(dominance==bmdLowerFieldFirst)throw std::runtime_error("Lower-field-first SDI is not supported for HD input");VideoFormat{mode.width,mode.height,mode.n,mode.d,mode.interlaced}.validate();return mode;}

class SdiCapture:public IDeckLinkInputCallback {
    std::atomic<ULONG> refs{1};
    IDeckLinkInput* input;
    std::mutex stateMutex;
    SdiMode mode;
    const int audioChannels;
    bool rebase=false;
    int64_t offset=0,lastEnd=-1;
    std::string failure;
public:
    LowLatencyQueue<InputPacket> queue{std::chrono::milliseconds(100)};
    std::atomic<uint64_t> videoBytes{0},audioBytes{0},formatChanges{0};
    SdiCapture(IDeckLinkInput* i,SdiMode m,int channels):input(i),mode(m),audioChannels(channels){}
    void fail(const std::string& s){{std::lock_guard lock(stateMutex);failure=s;}queue.close();}
    void check(){std::lock_guard lock(stateMutex);if(!failure.empty())throw std::runtime_error(failure);}
    HRESULT QueryInterface(REFIID iid,LPVOID* result)override{if(!result)return E_POINTER;*result=nullptr;CFUUIDBytes unknown=CFUUIDGetUUIDBytes(IUnknownUUID);
        if(sdi::sameIid(iid,unknown)||sdi::sameIid(iid,IID_IDeckLinkInputCallback)){*result=static_cast<IDeckLinkInputCallback*>(this);AddRef();return S_OK;}return E_NOINTERFACE;}
    ULONG AddRef()override{return ++refs;}
    ULONG Release()override{auto n=--refs;if(!n)delete this;return n;}
    HRESULT VideoInputFormatChanged(BMDVideoInputFormatChangedEvents,IDeckLinkDisplayMode* next,BMDDetectedVideoInputFormatFlags)override{
        try{if(!next)return S_OK;auto m=sdiMode(next);{std::lock_guard lock(stateMutex);if(m.id==mode.id)return S_OK;}
            sdiCheck(input->PauseStreams(),"Pause SDI");sdiCheck(input->EnableVideoInput(m.id,bmdFormat8BitYUV,bmdVideoInputEnableFormatDetection),"Change SDI format");sdiCheck(input->FlushStreams(),"Flush SDI");queue.clearAll();{std::lock_guard lock(stateMutex);mode=m;rebase=true;}++formatChanges;sdiCheck(input->StartStreams(),"Restart SDI");
        }catch(const std::exception& e){fail(e.what());}catch(...){fail("Unknown SDI format callback failure");}return S_OK;
    }
    HRESULT VideoInputFrameArrived(IDeckLinkVideoInputFrame* video,IDeckLinkAudioInputPacket* audio)override{
        try{
            if(video&&!(video->GetFlags()&bmdFrameHasNoInputSource)){
                BMDTimeValue t=0,duration=0;sdiCheck(video->GetStreamTime(&t,&duration,10000000),"SDI video clock");
                sdi::Ref<IDeckLinkVideoBuffer> buffer;sdiCheck(video->QueryInterface(IID_IDeckLinkVideoBuffer,(void**)&buffer),"SDI video buffer");
                sdiCheck(buffer->StartAccess(bmdBufferAccessRead),"SDI video access");
                struct Access{IDeckLinkVideoBuffer* b;~Access(){b->EndAccess(bmdBufferAccessRead);}} access{buffer};
                void* data=nullptr;sdiCheck(buffer->GetBytes(&data),"SDI video bytes");
                InputPacket p;auto& f=p.frame;f.Type=OMTFrameType_Video;f.Codec=OMTCodec_UYVY;f.Width=int(video->GetWidth());f.Height=int(video->GetHeight());f.Stride=int(video->GetRowBytes());
                if(!data||duration<=0||f.Width<2||f.Width>3840||f.Height<1||f.Height>2160||f.Stride<f.Width*2||f.Stride>65536)throw std::runtime_error("Invalid SDI capture buffer");
                {std::lock_guard lock(stateMutex);if(rebase){offset=lastEnd>=0?lastEnd-t:0;rebase=false;}f.Timestamp=t+offset;lastEnd=std::max<int64_t>(lastEnd,f.Timestamp+duration);f.FrameRateN=mode.n;f.FrameRateD=mode.d;f.Flags=mode.interlaced?OMTVideoFlags_Interlaced:OMTVideoFlags_None;}
                f.ColorSpace=OMTColorSpace_BT709;f.DataLength=f.Stride*f.Height;p.video.assign((uint8_t*)data,(uint8_t*)data+f.DataLength);videoBytes+=f.DataLength;auto stamp=f.Timestamp;queue.push(std::move(p),true,stamp);
            }else if(video){queue.clearVideo();}
            if(audio){
                void* data=nullptr;BMDTimeValue t=0;int count=int(audio->GetSampleFrameCount());if(count<=0)return S_OK;if(count>48000)throw std::runtime_error("Invalid SDI audio packet");sdiCheck(audio->GetBytes(&data),"SDI audio bytes");sdiCheck(audio->GetPacketTime(&t,10000000),"SDI audio clock");if(!data)return S_OK;
                InputPacket p;auto& f=p.frame;f.Type=OMTFrameType_Audio;f.Codec=OMTCodec_FPA1;{std::lock_guard lock(stateMutex);if(rebase)return S_OK;f.Timestamp=t+offset;}
                int skip=std::max(0,count-5760);if(skip){queue.discardAudioSamples(skip);f.Timestamp+=int64_t(skip)*10000000/48000;count-=skip;}
                const int nc=audioChannels;f.SampleRate=48000;f.Channels=nc;f.SamplesPerChannel=count;p.audio.resize(size_t(count)*nc);auto samples=(int32_t*)data+skip*nc;
                for(int ch=0;ch<nc;++ch)for(int i=0;i<count;++i)p.audio[size_t(ch)*count+i]=float(samples[i*nc+ch]/2147483648.0);
                f.DataLength=int(p.audio.size()*4);audioBytes+=f.DataLength;auto stamp=f.Timestamp;queue.push(std::move(p),false,stamp,count);
            }
        }catch(const std::exception& e){fail(e.what());}catch(...){fail("Unknown SDI capture callback failure");}return S_OK;
    }
};

// A port is captured by one process only: a lock file per port (macOS drops the lock when the process ends).
class SdiInputLease {
    int fd=-1;
public:
    explicit SdiInputLease(const std::string& key){
        const std::string path="/tmp/SDIConverter2-Port-"+key+".lock";
        fd=open(path.c_str(),O_RDWR|O_CREAT|O_CLOEXEC,0666);if(fd<0)throw std::runtime_error("SDI port reservation failed");
        if(flock(fd,LOCK_EX|LOCK_NB)!=0){close(fd);fd=-1;throw std::runtime_error("SDI port reserved by another channel");}
    }
    ~SdiInputLease(){if(fd>=0){flock(fd,LOCK_UN);close(fd);}}
    SdiInputLease(const SdiInputLease&)=delete;SdiInputLease& operator=(const SdiInputLease&)=delete;
};

class SdiInput:public MediaInput {
    sdi::Ref<IDeckLink> device;
    sdi::Ref<IDeckLinkInput> input;
    sdi::Ref<SdiCapture> capture;
    std::unique_ptr<SdiInputLease> lease;
    std::optional<InputPacket> current;
    void stop(){if(input){input->StopStreams();input->SetCallback(nullptr);input->DisableAudioInput();input->DisableVideoInput();}if(capture)capture->queue.close();lease.reset();}
public:
    explicit SdiInput(int port){try{
        auto all=sdiDevices();if(port<1||port>int(all.size()))throw std::runtime_error("Invalid SDI port; use --list-sdi");device=all[size_t(port-1)];if(!sdiCapable(device))throw std::runtime_error("SDI port is not an input in its current profile");
        auto key=sdiKey(device,port-1);lease=std::make_unique<SdiInputLease>(key);
        int64_t busy=0;if(!sdiBusy(device,busy)||(busy&bmdDeviceCaptureBusy))throw std::runtime_error("SDI input is busy (another program captures it) or its busy status is unavailable");
        // not full duplex: input and output of one port exclude each other (full duplex: only the same direction, sdi_out_mac.h)
        {sdi::Ref<IDeckLinkProfileAttributes> at;int64_t dx=0;const bool duplex=device->QueryInterface(IID_IDeckLinkProfileAttributes,(void**)&at)==S_OK&&at&&at->GetInt(BMDDeckLinkDuplex,&dx)==S_OK&&dx==bmdDuplexFull;
         if(!duplex&&(busy&bmdDevicePlaybackBusy))throw std::runtime_error("SDI port is playing (this device is not full duplex: input and output exclude each other)");}
        sdiCheck(device->QueryInterface(IID_IDeckLinkInput,(void**)&input),"SDI capture interface");sdi::Ref<IDeckLinkDisplayModeIterator> it;sdiCheck(input->GetDisplayModeIterator(&it),"SDI modes");SdiMode initial;bool found=false;
        for(;;){sdi::Ref<IDeckLinkDisplayMode> m;if(it->Next(&m)!=S_OK)break;try{auto value=sdiMode(m);if(!found){initial=value;found=true;}if(value.id==bmdModeHD1080i50){initial=value;break;}}catch(const std::exception&){}}
        if(!found)throw std::runtime_error("SDI card reports no supported HD mode");const int64_t most=sdi::attribute(device,BMDDeckLinkMaximumAudioChannels,8);
        int channels=most>=16?16:8;if(const char* forced=getenv("FVS_SDI_CHANNELS");forced&&std::string(forced)=="8")channels=8;capture.Attach(new SdiCapture(input,initial,channels));
        sdiCheck(input->EnableVideoInput(initial.id,bmdFormat8BitYUV,bmdVideoInputEnableFormatDetection),"Enable SDI video");sdiCheck(input->EnableAudioInput(bmdAudioSampleRate48kHz,bmdAudioSampleType32bitInteger,uint32_t(channels)),"Enable SDI audio");sdiCheck(input->SetCallback(capture),"SDI callback");sdiCheck(input->StartStreams(),"Start SDI");std::cerr<<"SDI_INPUT port="<<port<<" name="<<sdiName(device)<<" key="<<key<<" audio_channels="<<channels<<"\n";
    }catch(...){stop();throw;}}
    ~SdiInput(){stop();}
    OMTMediaFrame* read(int ms)override{capture->check();current=capture->queue.waitFor(ms);capture->check();return current?current->bind():nullptr;}
    InputTraffic traffic()override{return {};}// SDI capture is not network ingress.
};
