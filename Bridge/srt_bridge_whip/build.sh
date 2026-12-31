#!/bin/sh
# macOS build of the WHIP input, everything into ./bin:
#   srt-bridge-whip    WHIP over HTTP, WebRTC (Pion), MPEG-TS over UDP to the bridge (Go, no cgo)
#   srt_bridge_aac     Opus -> AAC (C++: libopus + Apple's AudioToolbox)
#   third_party_licenses.txt   the licences of the Go modules compiled in
# ARCHS="arm64 x86_64" (default) builds universal programs; MACOS_MIN=13.0. Needs the Xcode Command Line Tools,
# Go and CMake (brew install go cmake). libopus is built once per architecture into
# ~/Library/Caches/SRTBridgeBuild/whip (REBUILD_LIBS=1 builds them again).
set -eu
cd "$(dirname "$0")"
here=$(pwd)
ARCHS=${ARCHS:-"arm64 x86_64"}
MACOS_MIN=${MACOS_MIN:-13.0}
opus="$here/engine/third_party/opus"
cache="$HOME/Library/Caches/SRTBridgeBuild/whip"
mkdir -p bin "$cache"

convs=""
for arch in $ARCHS; do
	flags="-arch $arch -mmacosx-version-min=$MACOS_MIN -O2"
	olib="$cache/opus-$arch/libopus.a"
	if [ ! -f "$olib" ] || [ "${REBUILD_LIBS:-0}" = 1 ]; then
		echo "libopus ($arch) ..."
		rm -rf "$cache/opus-$arch"
		cmake -S "$opus" -B "$cache/opus-$arch" -DCMAKE_BUILD_TYPE=Release -DCMAKE_OSX_ARCHITECTURES="$arch" \
			-DCMAKE_OSX_DEPLOYMENT_TARGET="$MACOS_MIN" -DOPUS_BUILD_PROGRAMS=OFF -DOPUS_BUILD_TESTING=OFF \
			-DOPUS_DRED=OFF -DOPUS_OSCE=OFF -DBUILD_SHARED_LIBS=OFF >"$cache/opus-$arch.log" 2>&1
		cmake --build "$cache/opus-$arch" --target opus -j "$(sysctl -n hw.ncpu)" >>"$cache/opus-$arch.log" 2>&1 ||
			{ echo "libopus build failed, see $cache/opus-$arch.log" >&2; exit 1; }
	fi
	echo "srt_bridge_aac ($arch) ..."
	out="$cache/srt_bridge_aac-$arch"
	# shellcheck disable=SC2086
	clang++ $flags -std=c++20 -Wall -I"$opus/include" engine/aac.cpp "$olib" -framework AudioToolbox -framework CoreFoundation -o "$out"
	convs="$convs $out"
done
lipo -create $convs -output bin/srt_bridge_aac

echo "srt-bridge-whip ..."
export GOTOOLCHAIN=local CGO_ENABLED=0
go vet ./...
gos=""
for arch in $ARCHS; do
	goarch=$arch; [ "$arch" = x86_64 ] && goarch=amd64
	GOARCH=$goarch go build -trimpath -ldflags '-s -w' -o "$cache/srt-bridge-whip-$arch" .
	gos="$gos $cache/srt-bridge-whip-$arch"
done
lipo -create $gos -output bin/srt-bridge-whip

# Licences of every Go module in the program (Pion and what it uses), one file next to it.
{
	echo "Third-party Go modules compiled into srt-bridge-whip"
	go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}{{end}}' . | sort -u |
		while IFS='|' read -r path ver dir; do
			[ -n "$path" ] || continue
			echo; echo "========================================================================"
			echo "$path $ver"
			echo "========================================================================"
			lic=$(ls "$dir" 2>/dev/null | grep -E '^(LICENSE|LICENCE|COPYING)' | head -1 || true)
			if [ -n "$lic" ]; then cat "$dir/$lic"; else echo "(no licence file in the module)"; fi
		done
} > bin/third_party_licenses.txt

# Unsigned arm64 programs do not start: sign ad hoc (build-app.sh of the bridge signs again for the app).
codesign --force --sign - bin/srt_bridge_aac bin/srt-bridge-whip
ls -l bin
