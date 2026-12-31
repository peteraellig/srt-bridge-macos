#!/bin/sh
# macOS (counterpart of build.ps1): builds bin/fastvideo-sender (Go, cgo for the window and libsrt) next to
# bin/sender-media (media/build-media.sh) and copies libsrt there. For the app: build-app.sh.
# Needs Go (go.mod), Xcode Command Line Tools, libsrt: third_party/build-srt-macos.sh (or brew install srt).
#   ./build.sh            the program
#   ./build.sh --media    media/build-media.sh first
set -eu
cd "$(dirname "$0")"
if ! command -v go >/dev/null 2>&1 && [ -x /opt/homebrew/bin/brew ]; then
	eval "$(/opt/homebrew/bin/brew shellenv)"
fi
[ "${1:-}" = "--media" ] && ./media/build-media.sh
version=$(tr -d ' \r\n' < VERSION)
export GOTOOLCHAIN=local CGO_ENABLED=1
mkdir -p bin
go vet ./...
go build -trimpath -buildvcs=false -ldflags "-s -w -X main.version=$version" -o bin/fastvideo-sender .
# libsrt, loaded at run time (srtload_darwin.go); without its fork handler (see third_party/build-srt-macos.sh)
srt=third_party/srt-macos/lib/libsrt.1.5.dylib
if [ -f "$srt" ]; then
	cp -f "$srt" bin/
else
	echo "warning: $srt missing (third_party/build-srt-macos.sh); Homebrew's libsrt is used if installed" >&2
fi
codesign --force --sign - bin/fastvideo-sender
[ -x bin/sender-media ] || echo "note: bin/sender-media missing: run media/build-media.sh" >&2
ls -l bin/fastvideo-sender
