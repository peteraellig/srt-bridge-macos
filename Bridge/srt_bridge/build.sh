#!/bin/sh
# Builds srt-bridge for macOS (Apple Silicon or Intel). Needs Go and libsrt:
#   brew install go srt
# libsrt is loaded at run time: next to the program (libsrt.dylib), else Homebrew's copy.
set -eu
cd "$(dirname "$0")"
if ! command -v go >/dev/null 2>&1 && [ -x /opt/homebrew/bin/brew ]; then
	eval "$(/opt/homebrew/bin/brew shellenv)"
fi
export CGO_ENABLED=1
go vet ./...
go build -trimpath -ldflags '-s -w' -o srt-bridge .
lib="$(brew --prefix srt 2>/dev/null || true)/lib/libsrt.dylib"
if [ ! -f "$lib" ]; then
	echo "warning: libsrt not found; install it with: brew install srt" >&2
fi
ls -l srt-bridge
