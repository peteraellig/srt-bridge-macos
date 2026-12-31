#!/bin/sh
# macOS build (counterpart of build.ps1): everything into ./bin:
#   srt-bridge-output     the window / the program the bridge starts (Go, cgo for the window)
#   srt_bridge_decoder    one per signal (C++: VideoToolbox, AudioToolbox, OMT; NDI loaded at run time)
#   libomt.dylib, libvmx.dylib  (Open Media Transport, from engine/third_party/omt/Libraries/MacOS)
# ARCHS="arm64 x86_64" (default) builds universal programs; MACOS_MIN=13.0 (Go needs 13).
# SDI: the Blackmagic DeckLink SDK (free from Blackmagic, not part of this project): DECKLINK_SDK=<SDK>/Mac/include,
# else the newest "Blackmagic DeckLink SDK *" next to this project or in ~/code. Without it the decoder has no SDI.
set -eu
cd "$(dirname "$0")"
here=$(pwd)
ARCHS=${ARCHS:-"arm64 x86_64"}
MACOS_MIN=${MACOS_MIN:-13.0}
omt="$here/engine/third_party/omt/Libraries/MacOS"
cache="$HOME/Library/Caches/SRTBridgeBuild/output"
mkdir -p bin "$cache"

if [ -z "${DECKLINK_SDK:-}" ]; then
	for d in "$here/../.."/"Blackmagic DeckLink SDK "* "$HOME/code"/"Blackmagic DeckLink SDK "*; do
		[ -f "$d/Mac/include/DeckLinkAPI.h" ] && DECKLINK_SDK="$d/Mac/include"
	done
fi
sdi=""
if [ -n "${DECKLINK_SDK:-}" ] && [ -f "$DECKLINK_SDK/DeckLinkAPI.h" ]; then
	echo "SDI: DeckLink SDK $DECKLINK_SDK"
	ln -sfn "$DECKLINK_SDK" "$cache/decklink-include" # a path without spaces for the compiler line
	sdi="-DSDI_DECKLINK -I$cache/decklink-include $cache/decklink-include/DeckLinkAPIDispatch.cpp"
else
	echo "note: no DeckLink SDK found, the decoder is built without SDI (set DECKLINK_SDK)" >&2
fi

decoders=""
for arch in $ARCHS; do
	flags="-arch $arch -mmacosx-version-min=$MACOS_MIN -O2"
	echo "srt_bridge_decoder ($arch) ..."
	out="$cache/srt_bridge_decoder-$arch"
	# shellcheck disable=SC2086
	clang++ $flags -std=c++20 -Wall -Wno-unused-function -I"$omt" engine/main.cpp $sdi -o "$out" \
		-L"$omt" -lomt \
		-framework VideoToolbox -framework AudioToolbox -framework CoreMedia -framework CoreVideo -framework CoreFoundation \
		-Wl,-rpath,@executable_path -Wl,-rpath,@executable_path/../../Frameworks
	decoders="$decoders $out"
done
lipo -create $decoders -output bin/srt_bridge_decoder
cp -p "$omt/libomt.dylib" "$omt/libvmx.dylib" bin/

echo "srt-bridge-output ..."
export GOTOOLCHAIN=local CGO_ENABLED=1
gos=""
for arch in $ARCHS; do
	goarch=$arch; [ "$arch" = x86_64 ] && goarch=amd64
	CGO_CFLAGS="-mmacosx-version-min=$MACOS_MIN" CGO_LDFLAGS="-mmacosx-version-min=$MACOS_MIN" \
		GOARCH=$goarch go build -trimpath -ldflags '-s -w' -o "$cache/srt-bridge-output-$arch" .
	gos="$gos $cache/srt-bridge-output-$arch"
done
lipo -create $gos -output bin/srt-bridge-output
# Unsigned arm64 programs do not start: sign ad hoc (build-app.sh of the bridge signs again for the app).
codesign --force --sign - bin/srt_bridge_decoder bin/srt-bridge-output bin/libomt.dylib bin/libvmx.dylib
ls -l bin
