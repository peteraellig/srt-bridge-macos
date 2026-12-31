// What the media process needs from the operating system, for Windows and macOS: thread priority for the picture threads,
// the shared preview control block, stdin as raw bytes, the arguments as UTF-8 and the protection against power saving.
// Same file in FastVideo Sender and Receiver.
#pragma once
#include <cstdint>
#include <string>
#include <vector>

#ifdef _WIN32
#define NOMINMAX
#include <windows.h>
#include <shellapi.h>
#pragma comment(lib, "shell32.lib")
#include <avrt.h>
#pragma comment(lib, "avrt.lib")
#include <io.h>
#include <fcntl.h>
// 0.2.6: the picture threads are registered with the Windows multimedia scheduler as "Playback", so that a busy machine
// (vMix next to it) does not push them aside for long. Without the service the call fails and nothing changes.
struct MmThread{HANDLE h=nullptr;DWORD task=0;MmThread(){h=AvSetMmThreadCharacteristicsW(L"Playback",&task);}~MmThread(){if(h)AvRevertMmThreadCharacteristics(h);}
    MmThread(const MmThread&)=delete;MmThread& operator=(const MmThread&)=delete;
    const char* what()const{return h?"Playback":"not available";}};

namespace plat {
inline int64_t tickMs(){return int64_t(GetTickCount64());}
inline void endNow(int code){TerminateProcess(GetCurrentProcess(),UINT(code));} // at once, without tidying up
inline void sleepForever(){Sleep(INFINITE);}
inline void lowerThreadPriority(){SetThreadPriority(GetCurrentThread(),THREAD_PRIORITY_BELOW_NORMAL);}
// The controller's block with the time between two preview pictures (preview.go).
inline const volatile int32_t* openPreviewControl(const std::string& name){
    HANDLE h=OpenFileMappingA(FILE_MAP_READ,FALSE,name.c_str());if(!h)return nullptr;
    return (const volatile int32_t*)MapViewOfFile(h,FILE_MAP_READ,0,0,sizeof(LONG));
}
// Raw bytes from stdin: >0 bytes read, 0 at the end.
inline long readStdin(void* buffer,size_t size){
    static HANDLE h=GetStdHandle(STD_INPUT_HANDLE);DWORD n=0;
    if(!ReadFile(h,buffer,DWORD(size),&n,nullptr))return 0;return long(n);
}
inline void binaryStdout(){_setmode(_fileno(stdout),_O_BINARY);}
// The arguments as UTF-8 from the wide command line: OMT names may hold any character.
inline std::vector<std::string> arguments(int,char**){
    std::vector<std::string> a;int n=0;LPWSTR* w=CommandLineToArgvW(GetCommandLineW(),&n);
    for(int i=1;w&&i<n;++i){int len=WideCharToMultiByte(CP_UTF8,0,w[i],-1,nullptr,0,nullptr,nullptr);std::string s(size_t(len>0?len-1:0),'\0');if(len>1)WideCharToMultiByte(CP_UTF8,0,w[i],-1,s.data(),len,nullptr,nullptr);a.push_back(std::move(s));}
    if(w)LocalFree(w);
    return a;
}
// Out of Windows power throttling (EcoQoS): as a hidden child process this process otherwise lands on the efficiency
// cores while the operator works in another program. 2026-12-03, 4K50: picture conversion 3.8 instead of 1.5 ms,
// the receiver fell behind the stream and lost data before the decoder.
inline void noPowerThrottling(){
    PROCESS_POWER_THROTTLING_STATE s{};s.Version=PROCESS_POWER_THROTTLING_CURRENT_VERSION;
    s.ControlMask=PROCESS_POWER_THROTTLING_EXECUTION_SPEED|0x4/*IGNORE_TIMER_RESOLUTION*/;s.StateMask=0;
    SetProcessInformation(GetCurrentProcess(),ProcessPowerThrottling,&s,sizeof s);
}
}

#else // macOS
#include <cerrno>
#include <fcntl.h>
#include <pthread.h>
#include <sys/mman.h>
#include <sys/qos.h>
#include <unistd.h>
#include <chrono>
// The picture threads run in the "user interactive" class: macOS keeps them on the performance cores and does not slow
// them down when the receiver's window is in the background (the counterpart of the Windows multimedia scheduler).
struct MmThread{bool ok=false;MmThread(){ok=pthread_set_qos_class_self_np(QOS_CLASS_USER_INTERACTIVE,0)==0;}
    MmThread(const MmThread&)=delete;MmThread& operator=(const MmThread&)=delete;
    const char* what()const{return ok?"user interactive (QoS)":"not available";}};

namespace plat {
inline int64_t tickMs(){return int64_t(std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::steady_clock::now().time_since_epoch()).count());}
inline void endNow(int code){_exit(code);} // at once, without tidying up
inline void sleepForever(){for(;;)pause();}
inline void lowerThreadPriority(){pthread_set_qos_class_self_np(QOS_CLASS_UTILITY,0);}
// preview_darwin.go: a 4-byte file that the controller and every media process map into memory.
inline const volatile int32_t* openPreviewControl(const std::string& path){
    const int fd=open(path.c_str(),O_RDONLY);if(fd<0)return nullptr;
    void* p=mmap(nullptr,4,PROT_READ,MAP_SHARED,fd,0);close(fd);
    return p==MAP_FAILED?nullptr:(const volatile int32_t*)p;
}
inline long readStdin(void* buffer,size_t size){
    for(;;){const ssize_t n=read(0,buffer,size);if(n<0&&errno==EINTR)continue;return n>0?long(n):0;}
}
inline void binaryStdout(){}
inline std::vector<std::string> arguments(int argc,char** argv){return std::vector<std::string>(argv+1,argv+argc);} // UTF-8 already
// App Nap and timer coalescing are switched off by the controller for itself; for this process the QoS class of the
// picture threads (MmThread) does the same.
inline void noPowerThrottling(){}
}
#endif
