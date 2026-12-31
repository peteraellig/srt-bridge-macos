#!/bin/sh
# macOS build of the media process (counterpart of Build-Media.ps1): bin/streamer-media, plus libomt.dylib and libvmx.dylib
# (Open Media Transport, third_party/omt/macos) next to it.
#
# FFmpeg through pkg-config: the own LGPL build in third_party/ffmpeg-macos (third_party/build-ffmpeg-macos.sh, the same
# script as in the sender) when it is there, else Homebrew's (brew install ffmpeg pkg-config: GPL, for development only).
# SDI: the Blackmagic DeckLink SDK (free from Blackmagic, not part of this project): DECKLINK_SDK=<SDK>/Mac/include, else
# the newest "Blackmagic DeckLink SDK *" next to this project or in ~/code. Without it the media process has no SDI.
# ARCH (default: this Mac's) and MACOS_MIN (default 13.0: constant bit rate in VideoToolbox) can be set.
set -eu
cd "$(dirname "$0")"
media=$(pwd)
root=$(cd .. && pwd)
bin="$root/bin"
omt="$root/third_party/omt"
ARCH=${ARCH:-$(uname -m)}
MACOS_MIN=${MACOS_MIN:-13.0}
cache="$HOME/Library/Caches/FastVideoReceiverBuild"
mkdir -p "$bin" "$cache"

if ! command -v pkg-config >/dev/null 2>&1 && [ -x /opt/homebrew/bin/brew ]; then
	eval "$(/opt/homebrew/bin/brew shellenv)"
fi
own="$root/third_party/ffmpeg-macos/lib/pkgconfig"
if [ -d "$own" ]; then
	export PKG_CONFIG_PATH="$own${PKG_CONFIG_PATH:+:$PKG_CONFIG_PATH}"
	echo "FFmpeg: $root/third_party/ffmpeg-macos"
else
	echo "FFmpeg: $(pkg-config --variable=prefix libavcodec 2>/dev/null || echo 'not found') (pkg-config)"
fi
ffmpeg_libs="libavcodec libavformat libavutil libswscale"
pkg-config --exists $ffmpeg_libs || { echo "FFmpeg not found: brew install ffmpeg pkg-config" >&2; exit 1; }

if [ -z "${DECKLINK_SDK:-}" ]; then
	for d in "$root/.."/"Blackmagic DeckLink SDK "* "$HOME/code"/"Blackmagic DeckLink SDK "*; do
		[ -f "$d/Mac/include/DeckLinkAPI.h" ] && DECKLINK_SDK="$d/Mac/include"
	done
fi
sdi=""
if [ -n "${DECKLINK_SDK:-}" ] && [ -f "$DECKLINK_SDK/DeckLinkAPI.h" ]; then
	echo "SDI: DeckLink SDK $DECKLINK_SDK"
	ln -sfn "$DECKLINK_SDK" "$cache/decklink-include" # a path without spaces for the compiler line
	sdi="-DSDI_DECKLINK -I$cache/decklink-include $cache/decklink-include/DeckLinkAPIDispatch.cpp"
else
	echo "note: no DeckLink SDK found, the media process is built without SDI (set DECKLINK_SDK)" >&2
fi

version=$(tr -d ' \r\n' < "$root/VERSION")
echo "streamer-media ($ARCH, macOS $MACOS_MIN+) ..."
# shellcheck disable=SC2086,SC2046
clang++ -arch "$ARCH" -mmacosx-version-min="$MACOS_MIN" -std=c++20 -O2 -Wall -Wno-unused-function -Wno-deprecated-declarations \
	-DSTREAMER_VERSION="\"$version\"" -I"$media" -I"$omt" $(pkg-config --cflags $ffmpeg_libs) \
	"$media/media.cpp" $sdi -o "$bin/streamer-media" \
	$(pkg-config --libs $ffmpeg_libs) -L"$omt/macos" -lomt \
	-framework CoreFoundation -framework AudioToolbox \
	-Wl,-rpath,@executable_path -Wl,-rpath,@executable_path/../Frameworks
# FFmpeg libraries next to it under the names the program asks for (@rpath/libavcodec.62.dylib ...); Homebrew's are
# linked by absolute path and stay where they are. build-app.sh moves them to Contents/Frameworks.
fflibdir=$(pkg-config --variable=libdir libavcodec)
for lib in libavcodec libavformat libavutil libswscale libswresample; do
	[ -e "$fflibdir/$lib.dylib" ] || continue
	real=$(python3 -c 'import os,sys; print(os.path.realpath(sys.argv[1]))' "$fflibdir/$lib.dylib")
	id=$(otool -D "$real" | tail -1)
	case "$id" in @rpath/*) ;; *) continue ;; esac
	rm -f "$bin/$lib".*.dylib
	cp -f "$real" "$bin/$(basename "$id")"
done
cp -p "$omt/macos/libomt.dylib" "$omt/macos/libvmx.dylib" "$bin/"
chmod u+w "$bin"/*.dylib
# Unsigned arm64 programs do not start: sign ad hoc (build-app.sh signs again for the app).
codesign --force --sign - "$bin/streamer-media" "$bin"/*.dylib
ls -l "$bin/streamer-media"
