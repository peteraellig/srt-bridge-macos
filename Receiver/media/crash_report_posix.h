// Crash report on macOS: the counterpart of the Windows filter in crash_report.h. A fatal signal writes ONE line to stderr
// ("ERROR the media process crashed: ..." with signal, address and a few frames as "library+offset"), then the default
// action ends the process. Only async-signal-safe calls in the handler: write, dladdr and fixed buffers.
#pragma once
#include <dlfcn.h>
#include <execinfo.h>
#include <signal.h>
#include <unistd.h>
#include <atomic>
#include <cstdint>
#include <cstdlib>
#include <cstring>
#include <exception>
#include <thread>

namespace crash {

inline char* put(char* p, char* end, const char* s) { while (*s && p < end) *p++ = *s++; return p; }
inline char* hex(char* p, char* end, unsigned long long v) {
    char t[17]; int n = 0;
    do { t[n++] = "0123456789abcdef"[v & 15]; v >>= 4; } while (v && n < 16);
    p = put(p, end, "0x");
    while (n && p < end) *p++ = t[--n];
    return p;
}
// "libavcodec.62.dylib+0x1a2b3c" for an address, or the bare address outside every image
inline char* where(char* p, char* end, const void* addr) {
    Dl_info info{};
    if (dladdr(addr, &info) && info.dli_fname && info.dli_fbase) {
        const char* name = info.dli_fname;
        for (const char* c = info.dli_fname; *c; ++c) if (*c == '/') name = c + 1;
        p = put(p, end, name);
        p = put(p, end, "+");
        return hex(p, end, uintptr_t(addr) - uintptr_t(info.dli_fbase));
    }
    return hex(p, end, uintptr_t(addr));
}
inline const char* signalName(int s) {
    switch (s) {
    case SIGSEGV: return "segmentation fault (access violation)";
    case SIGBUS: return "bus error";
    case SIGILL: return "illegal instruction";
    case SIGFPE: return "arithmetic error";
    case SIGABRT: return "abort";
    default: return "signal";
    }
}
inline void write(const char* s, const char* end) { ::write(2, s, size_t(end - s)); }

inline void handler(int sig, siginfo_t* info, void*) {
    static char buf[1024];
    static std::atomic<int> once{0};
    if (!once.exchange(1)) {
        char* p = buf; char* end = buf + sizeof buf - 2;
        p = put(p, end, "ERROR the media process crashed: ");
        p = put(p, end, signalName(sig));
        if (info && (sig == SIGSEGV || sig == SIGBUS)) { p = put(p, end, " at "); p = hex(p, end, uintptr_t(info->si_addr)); }
        p = put(p, end, " stack:");
        void* frames[10];
        const int n = backtrace(frames, 10);
        for (int i = 2; i < n; ++i) { p = put(p, end, " "); p = where(p, end, frames[i]); } // 0, 1: this handler
        *p++ = '\n';
        write(buf, p);
    }
    signal(sig, SIG_DFL); // the default action ends the process with this signal
    raise(sig);
}

// Test switch FVS_TEST_CRASH=<seconds>: a deliberate access violation on a worker thread after that time.
inline void testCrash() {
    const char* v = getenv("FVS_TEST_CRASH");
    if (!v || !*v) return;
    const int seconds = atoi(v);
    std::thread([seconds] {
        std::this_thread::sleep_for(std::chrono::seconds(seconds));
        *static_cast<volatile int*>(nullptr) = 1;
    }).detach();
}

// A Go program that starts this one leaves "SA_SIGINFO, but no handler" behind for its signals (macOS clears only the
// handler at exec). The .NET runtime inside libomt takes that for an earlier handler of SIGUSR1, which it uses to pause
// threads, and calls address 0: a crash after hours. So the signals begin clean, before libomt is used.
inline void cleanSignals(){
    for(int s=1;s<NSIG;++s){
        struct sigaction a{};
        if(sigaction(s,nullptr,&a)==0&&(a.sa_flags&SA_SIGINFO)&&!a.sa_sigaction){a={};a.sa_handler=SIG_DFL;sigemptyset(&a.sa_mask);sigaction(s,&a,nullptr);}
    }
}
inline void install() {
    cleanSignals();
    struct sigaction a {};
    a.sa_sigaction = handler;
    a.sa_flags = SA_SIGINFO | SA_ONSTACK;
    sigemptyset(&a.sa_mask);
    for (int s : {SIGSEGV, SIGBUS, SIGILL, SIGFPE}) sigaction(s, &a, nullptr);
    signal(SIGPIPE, SIG_IGN); // a closed pipe to the controller is an error on write, not a silent end
    std::set_terminate([] {
        static const char msg[] = "ERROR the media process stopped: unhandled C++ error (terminate)\n";
        write(msg, msg + sizeof msg - 1);
        std::abort();
    });
    testCrash();
}

}  // namespace crash
