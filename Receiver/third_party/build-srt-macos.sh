#!/bin/sh
# Builds third_party/srt-macos/lib/libsrt.1.5.dylib (libsrt 1.5.7, MPL-2.0) with mbedTLS 3.6.8 (Apache-2.0)
# linked in statically, as build-srt.cmd does for Windows. The result needs nothing but macOS itself and runs
# on macOS 12 and newer, unlike Homebrew's libsrt (built for the running macOS, with OpenSSL as a separate
# library). build-app.sh takes this copy when it is there.
#
# Same script as in SRT Bridge. Without libsrt's fork handler (HAVE_PTHREAD_ATFORK=0): it runs in every child process this program starts
# (media processes, socketfilterfw, osascript, open) and can wait there forever for a lock another thread held at the fork.
# The child then never runs its program and keeps the ports of its parent open.
#
# Needs: Xcode Command Line Tools, cmake (brew install cmake).
#   ARCHS="arm64 x86_64"   universal library (default: arm64)
#   MACOS_MIN=12.0         lowest macOS version
set -eu
SRT_VER=1.5.7
MBED_VER=3.6.8
ARCHS=${ARCHS:-arm64}
MACOS_MIN=${MACOS_MIN:-12.0}
HERE=$(cd "$(dirname "$0")" && pwd)
OUT="$HERE/srt-macos"
WORK="${WORK:-$HOME/Library/Caches/FastVideoReceiverBuild}"
CMAKE_ARCHS=$(echo "$ARCHS" | tr ' ' ';')
JOBS=$(sysctl -n hw.ncpu)
if ! command -v cmake >/dev/null 2>&1 && [ -x /opt/homebrew/bin/brew ]; then
	eval "$(/opt/homebrew/bin/brew shellenv)"
fi
command -v cmake >/dev/null || { echo "cmake missing: brew install cmake" >&2; exit 1; }

mkdir -p "$WORK"
cd "$WORK"
[ -f "mbedtls-$MBED_VER.tar.bz2" ] || curl -fL -o "mbedtls-$MBED_VER.tar.bz2" \
	"https://github.com/Mbed-TLS/mbedtls/releases/download/mbedtls-$MBED_VER/mbedtls-$MBED_VER.tar.bz2"
[ -f "srt-$SRT_VER.tar.gz" ] || curl -fL -o "srt-$SRT_VER.tar.gz" \
	"https://github.com/Haivision/srt/archive/refs/tags/v$SRT_VER.tar.gz"
shasum -a 256 "mbedtls-$MBED_VER.tar.bz2" "srt-$SRT_VER.tar.gz"
rm -rf "mbedtls-$MBED_VER" "srt-$SRT_VER" build-mbedtls build-srt mbedtls-install srt-install
tar xjf "mbedtls-$MBED_VER.tar.bz2"
tar xzf "srt-$SRT_VER.tar.gz"

COMMON="-DCMAKE_BUILD_TYPE=Release -DCMAKE_OSX_ARCHITECTURES=$CMAKE_ARCHS -DCMAKE_OSX_DEPLOYMENT_TARGET=$MACOS_MIN"
MBED="$WORK/mbedtls-install"
cmake -S "mbedtls-$MBED_VER" -B build-mbedtls $COMMON -DENABLE_PROGRAMS=OFF -DENABLE_TESTING=OFF \
	-DUSE_SHARED_MBEDTLS_LIBRARY=OFF -DUSE_STATIC_MBEDTLS_LIBRARY=ON -DCMAKE_POSITION_INDEPENDENT_CODE=ON \
	-DCMAKE_INSTALL_PREFIX="$MBED"
cmake --build build-mbedtls --target install -j "$JOBS"

cmake -S "srt-$SRT_VER" -B build-srt $COMMON -DENABLE_APPS=OFF -DENABLE_STATIC=OFF -DENABLE_SHARED=ON \
	-DENABLE_STDCXX_SYNC=ON -DENABLE_ENCRYPTION=ON -DUSE_ENCLIB=mbedtls -DHAVE_PTHREAD_ATFORK=0 \
	-DSSL_INCLUDE_DIRS="$MBED/include" -DSSL_LIBRARY_DIRS="$MBED/lib" \
	-DSSL_LIBRARIES="$MBED/lib/libmbedtls.a;$MBED/lib/libmbedx509.a;$MBED/lib/libmbedcrypto.a" \
	-DCMAKE_INSTALL_PREFIX="$WORK/srt-install" -DCMAKE_INSTALL_NAME_DIR=@rpath
cmake --build build-srt --target install -j "$JOBS"

rm -rf "$OUT"
mkdir -p "$OUT/lib" "$OUT/include"
cp "$WORK/srt-install/lib/libsrt.$SRT_VER.dylib" "$OUT/lib/libsrt.1.5.dylib"
install_name_tool -id @rpath/libsrt.1.5.dylib "$OUT/lib/libsrt.1.5.dylib"
cp -R "$WORK/srt-install/include/srt" "$OUT/include/"
cp "srt-$SRT_VER/LICENSE" "$OUT/LICENSE-srt-MPL-2.0.txt"
cp "mbedtls-$MBED_VER/LICENSE" "$OUT/LICENSE-mbedtls-Apache-2.0.txt"
if nm -u "$OUT/lib/libsrt.1.5.dylib" | grep -q pthread_atfork; then
	echo "error: libsrt still registers a fork handler" >&2
	exit 1
fi
echo "libsrt $SRT_VER with mbedTLS $MBED_VER, $ARCHS, macOS $MACOS_MIN+, no fork handler:"
otool -L "$OUT/lib/libsrt.1.5.dylib"
