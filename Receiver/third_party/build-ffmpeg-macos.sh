#!/bin/sh
# Builds a small LGPL FFmpeg for macOS into third_party/ffmpeg-macos (include, lib/*.dylib, lib/pkgconfig): only what
# sender-media needs (the counterpart of the BtbN LGPL build in third_party/ffmpeg on Windows).
#   encoders  h264_videotoolbox, hevc_videotoolbox (CBR on Apple Silicon), aac, mjpeg (preview)
#   decoders  h264, hevc (+ VideoToolbox hwaccel), aac, aac_latm, mp2, mp3, ac3 (return feed)
#   formats   mpegts in and out, swscale, swresample
# No GPL parts, no external libraries: the dylibs need nothing but macOS. media/build-media.sh takes this build first.
#
# Needs: Xcode Command Line Tools, pkg-config (brew install pkg-config).
#   ARCHS="arm64 x86_64"   universal libraries (default: arm64)
#   MACOS_MIN=13.0         lowest macOS version (Go 1.27 needs 13 anyway)
set -eu
FF_VER=${FF_VER:-8.1.3}
ARCHS=${ARCHS:-arm64}
MACOS_MIN=${MACOS_MIN:-13.0}
HERE=$(cd "$(dirname "$0")" && pwd)
OUT="$HERE/ffmpeg-macos"
WORK="${WORK:-$HOME/Library/Caches/FastVideoSenderBuild}"
JOBS=$(sysctl -n hw.ncpu)
mkdir -p "$WORK"
cd "$WORK"
[ -f "ffmpeg-$FF_VER.tar.xz" ] || curl -fL -o "ffmpeg-$FF_VER.tar.xz" "https://ffmpeg.org/releases/ffmpeg-$FF_VER.tar.xz"
shasum -a 256 "ffmpeg-$FF_VER.tar.xz"
rm -rf "ffmpeg-$FF_VER"
tar xJf "ffmpeg-$FF_VER.tar.xz"

for arch in $ARCHS; do
	echo "FFmpeg $FF_VER ($arch) ..."
	build="$WORK/ffmpeg-build-$arch" prefix="$WORK/ffmpeg-install-$arch"
	rm -rf "$build" "$prefix"
	mkdir -p "$build"
	cd "$build"
	cross=""
	[ "$arch" != "$(uname -m)" ] && cross="--enable-cross-compile --target-os=darwin"
	# shellcheck disable=SC2086
	"$WORK/ffmpeg-$FF_VER/configure" --prefix="$prefix" --install-name-dir=@rpath --arch="$arch" $cross \
		--cc=clang --extra-cflags="-arch $arch -mmacosx-version-min=$MACOS_MIN" \
		--extra-ldflags="-arch $arch -mmacosx-version-min=$MACOS_MIN" \
		--enable-shared --disable-static --disable-programs --disable-doc --disable-debug \
		--disable-network --disable-autodetect --enable-pthreads --enable-videotoolbox \
		--disable-everything --disable-avdevice --disable-avfilter \
		--enable-encoder=h264_videotoolbox,hevc_videotoolbox,aac,mjpeg \
		--enable-decoder=h264,hevc,aac,aac_latm,mp2,mp3,ac3 \
		--enable-hwaccel=h264_videotoolbox,hevc_videotoolbox \
		--enable-parser=h264,hevc,aac,aac_latm,mpegaudio,ac3 \
		--enable-muxer=mpegts --enable-demuxer=mpegts \
		--enable-bsf=h264_mp4toannexb,hevc_mp4toannexb \
		--enable-protocol=file,pipe
	make -j "$JOBS"
	make install
	cd "$WORK"
done

rm -rf "$OUT"
mkdir -p "$OUT/lib"
first=""
for arch in $ARCHS; do first="$WORK/ffmpeg-install-$arch"; break; done
cp -R "$first/include" "$OUT/"
cp -R "$first/lib/pkgconfig" "$OUT/lib/"
for f in "$first"/lib/*.dylib; do
	[ -L "$f" ] && continue # versioned file only, the links follow
	name=$(basename "$f")
	parts=""
	for arch in $ARCHS; do parts="$parts $WORK/ffmpeg-install-$arch/lib/$name"; done
	# shellcheck disable=SC2086
	lipo -create $parts -output "$OUT/lib/$name"
done
cd "$OUT/lib"
for f in "$first"/lib/*.dylib; do
	[ -L "$f" ] && ln -sf "$(readlink "$f")" "$(basename "$f")"
done
# pkg-config files point at this folder wherever it lies (copied to another repository as it is)
for pc in pkgconfig/*.pc; do
	sed -i '' -e 's|^prefix=.*|prefix=${pcfiledir}/../..|' -e 's|^libdir=.*|libdir=${prefix}/lib|' \
		-e 's|^includedir=.*|includedir=${prefix}/include|' "$pc"
done
cp "$WORK/ffmpeg-$FF_VER/COPYING.LGPLv2.1" "$OUT/LICENSE-ffmpeg-LGPL-2.1.txt"
cat > "$OUT/BUILD.txt" <<EOF
FFmpeg $FF_VER for macOS ($ARCHS, macOS $MACOS_MIN+), LGPL, built by third_party/build-ffmpeg-macos.sh
Source: https://ffmpeg.org/releases/ffmpeg-$FF_VER.tar.xz
SHA-256: $(shasum -a 256 "$WORK/ffmpeg-$FF_VER.tar.xz" | cut -d' ' -f1)
EOF
grep -h "^configuration" "$first/lib/pkgconfig"/libavutil.pc >> "$OUT/BUILD.txt" 2>/dev/null || true
echo "FFmpeg $FF_VER: $OUT"
ls -l "$OUT/lib"
