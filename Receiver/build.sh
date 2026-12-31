#!/bin/sh
# macOS build (counterpart of build.ps1): bin/fastvideo-receiver (Go, cgo for the window) and, through
# media/build-media.sh, bin/streamer-media with its OMT libraries. Needs Go (go.mod), Xcode command line tools and
#   brew install ffmpeg pkg-config srt
# libsrt is loaded at run time: from the app (build-app.sh), next to the program, else Homebrew's copy.
# MEDIA=0 skips the media process (Go only).
set -eu
cd "$(dirname "$0")"
if ! command -v go >/dev/null 2>&1 && [ -x /opt/homebrew/bin/brew ]; then
	eval "$(/opt/homebrew/bin/brew shellenv)"
fi
MACOS_MIN=${MACOS_MIN:-13.0}
version=$(tr -d ' \r\n' < VERSION)
export GOTOOLCHAIN=local CGO_ENABLED=1
export CGO_CFLAGS="-mmacosx-version-min=$MACOS_MIN" CGO_LDFLAGS="-mmacosx-version-min=$MACOS_MIN"
go vet ./...
mkdir -p bin
go build -trimpath -buildvcs=false -ldflags "-s -w -X main.version=$version" -o bin/fastvideo-receiver .
codesign --force --sign - bin/fastvideo-receiver
if [ "${MEDIA:-1}" != 0 ]; then
	media/build-media.sh
fi
lib="$(brew --prefix srt 2>/dev/null || true)/lib/libsrt.dylib"
[ -f "$lib" ] || echo "warning: libsrt not found; install it with: brew install srt" >&2
ls -l bin
