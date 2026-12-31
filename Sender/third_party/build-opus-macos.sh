#!/bin/sh
# libopus (BSD) for the talkback on macOS, static and universal: third_party/opus-macos/{lib,include,COPYING}.
# The sources are those of the WHIP input of SRT Bridge; OPUS_SRC=/path/to/opus-1.x picks others
# (https://downloads.xiph.org/releases/opus/). Needs the Xcode Command Line Tools and CMake.
set -eu
cd "$(dirname "$0")"
src=${OPUS_SRC:-$(pwd)/../../Bridge/srt_bridge_whip/engine/third_party/opus}
[ -f "$src/CMakeLists.txt" ] || { echo "no opus sources in $src, set OPUS_SRC" >&2; exit 1; }
ARCHS=${ARCHS:-"arm64 x86_64"}
MACOS_MIN=${MACOS_MIN:-13.0}
out="$(pwd)/opus-macos"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
libs=""
for arch in $ARCHS; do
	cmake -S "$src" -B "$work/$arch" -DCMAKE_BUILD_TYPE=Release -DCMAKE_OSX_ARCHITECTURES="$arch" \
		-DCMAKE_OSX_DEPLOYMENT_TARGET="$MACOS_MIN" -DOPUS_BUILD_PROGRAMS=OFF -DOPUS_BUILD_TESTING=OFF \
		-DOPUS_DRED=OFF -DOPUS_OSCE=OFF -DBUILD_SHARED_LIBS=OFF >"$work/$arch.log" 2>&1 &&
	cmake --build "$work/$arch" --target opus -j "$(sysctl -n hw.ncpu)" >>"$work/$arch.log" 2>&1 ||
		{ tail -30 "$work/$arch.log" >&2; exit 1; }
	libs="$libs $work/$arch/libopus.a"
done
mkdir -p "$out/lib" "$out/include"
# shellcheck disable=SC2086
lipo -create $libs -output "$out/lib/libopus.a"
cp "$src"/include/opus*.h "$out/include/"
cp "$src/COPYING" "$out/COPYING"
ls -l "$out/lib"
