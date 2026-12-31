#!/bin/sh
# Builds bin/sender-media for macOS (the counterpart of Build-Media.ps1) with clang against FFmpeg, OMT and the
# Blackmagic DeckLink SDK, and copies the libraries it needs into bin/ (FFmpeg, libomt, libvmx).
#
# FFmpeg: third_party/ffmpeg-macos (own LGPL build, third_party/build-ffmpeg-macos.sh) when it is there, else Homebrew's
# (brew install ffmpeg: GPL, for development only). Found with pkg-config.
# DeckLink: DECKLINK_SDK=<SDK>/Mac/include, else the newest "Blackmagic DeckLink SDK *" next to this project or in
# ~/code. Without it the build stops (SDI is part of the sender); NO_SDI=1 builds without it.
# ARCHS (default: what the FFmpeg libraries contain), MACOS_MIN (default 13.0).
set -eu
cd "$(dirname "$0")/.."
root=$(pwd)
if ! command -v pkg-config >/dev/null 2>&1 && [ -x /opt/homebrew/bin/brew ]; then
	eval "$(/opt/homebrew/bin/brew shellenv)"
fi
MACOS_MIN=${MACOS_MIN:-13.0}
version=$(tr -d ' \r\n' < VERSION)
case "$version" in *[!0-9.]*|"") echo "unexpected VERSION: $version" >&2; exit 1 ;; esac
cache="$HOME/Library/Caches/FastVideoSenderBuild/media"
mkdir -p bin "$cache"

# ---- FFmpeg ----
own="$root/third_party/ffmpeg-macos"
if [ -f "$own/lib/pkgconfig/libavcodec.pc" ]; then
	export PKG_CONFIG_PATH="$own/lib/pkgconfig${PKG_CONFIG_PATH:+:$PKG_CONFIG_PATH}"
	echo "FFmpeg: $own (LGPL)"
else
	echo "note: third_party/ffmpeg-macos missing (third_party/build-ffmpeg-macos.sh); using Homebrew's FFmpeg (GPL)" >&2
fi
ffcflags=$(pkg-config --cflags libavcodec libavformat libavutil libswscale)
fflibs=$(pkg-config --libs libavcodec libavformat libavutil libswscale)
fflibdir=$(pkg-config --variable=libdir libavcodec)
ARCHS=${ARCHS:-$(lipo -archs "$fflibdir/libavcodec.dylib")}

# ---- OMT ----
omt="$root/third_party/omt"
omtlib="$omt/macos"

# ---- DeckLink ----
if [ -z "${DECKLINK_SDK:-}" ]; then
	for d in "$root/.."/"Blackmagic DeckLink SDK "* "$HOME/code"/"Blackmagic DeckLink SDK "*; do
		[ -f "$d/Mac/include/DeckLinkAPI.h" ] && DECKLINK_SDK="$d/Mac/include"
	done
fi
sdi=""
if [ "${NO_SDI:-0}" != 1 ]; then
	if [ -z "${DECKLINK_SDK:-}" ] || [ ! -f "$DECKLINK_SDK/DeckLinkAPI.h" ]; then
		echo "DeckLink SDK not found: set DECKLINK_SDK=<SDK>/Mac/include (or NO_SDI=1)" >&2
		exit 1
	fi
	echo "SDI: DeckLink SDK $DECKLINK_SDK"
	ln -sfn "$DECKLINK_SDK" "$cache/decklink-include" # a path without spaces for the compiler line
	sdi="-DSDI_DECKLINK -I$cache/decklink-include $cache/decklink-include/DeckLinkAPIDispatch.cpp"
fi

parts=""
for arch in $ARCHS; do
	echo "sender-media $version ($arch) ..."
	out="$cache/sender-media-$arch"
	# shellcheck disable=SC2086
	clang++ -arch "$arch" -mmacosx-version-min="$MACOS_MIN" -O2 -std=c++20 -Wall -Wno-unused-function -Wno-deprecated-declarations \
		-DSENDER_VERSION="\"$version\"" $ffcflags -I"$omt" -Imedia media/media.cpp $sdi -o "$out" \
		$fflibs -L"$omtlib" -lomt \
		-framework AudioToolbox -framework CoreFoundation -framework CoreGraphics -framework CoreText -framework CoreVideo -framework CoreMedia -framework VideoToolbox \
		-Wl,-rpath,@executable_path -Wl,-rpath,@executable_path/../Frameworks
	parts="$parts $out"
done
# shellcheck disable=SC2086
lipo -create $parts -output bin/sender-media

# libraries next to it (the app build moves them to Contents/Frameworks)
for lib in libavcodec libavformat libavutil libswscale libswresample; do
	[ -e "$fflibdir/$lib.dylib" ] || continue
	real=$(python3 -c 'import os,sys; print(os.path.realpath(sys.argv[1]))' "$fflibdir/$lib.dylib")
	id=$(otool -D "$real" | tail -1) # @rpath/libavcodec.62.dylib: the name the programs ask for
	rm -f "bin/$lib".*.dylib
	cp -f "$real" "bin/$(basename "$id")"
done
cp -f "$omtlib/libomt.dylib" "$omtlib/libvmx.dylib" bin/ # libvmx: the video codec of OMT, without it only sound is sent
chmod u+w bin/*.dylib
# Unsigned arm64 programs do not start: sign ad hoc (build-app.sh signs again for the app).
codesign --force --sign - bin/sender-media bin/*.dylib
echo "sender-media $version built: $root/bin/sender-media"
