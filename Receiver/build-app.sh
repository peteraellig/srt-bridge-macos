#!/bin/bash
# Builds "fastvideo SRT receiver.app" for macOS: the receiver (Go), the media process (C++), libsrt, FFmpeg with every
# library it needs that is not part of macOS, and OMT, so the app runs on Macs without Homebrew. Writes
# dist/fastvideo SRT receiver.app and, on request, a .zip / .dmg. Pattern taken from SRT Bridge (build-app.sh).
#
#   ./build-app.sh                      ad-hoc signed app (runs on this Mac and, after a right-click > Open, on others)
#   ./build-app.sh --zip --dmg          also dist/fastvideo-SRT-receiver-<version>-macOS.zip / .dmg to pass on
#   ./build-app.sh --install            also puts it to /Applications in place of the old one, link on the desktop
#   ./build-app.sh --identity "Developer ID Application: Name (TEAMID)" --zip --notarize
#                                       signed with a Developer ID and the hardened runtime, notarized by Apple
#
# libsrt: third_party/srt-macos (third_party/build-srt-macos.sh: mbedTLS built in, no fork handler) when it is there,
# else Homebrew's (brew install srt; its fork handler can hang the media processes: only for tests,
# ALLOW_FORK_HANDLER=1). SRT_LIB=/path/to/libsrt.dylib picks another one.
# FFmpeg: the own LGPL build in third_party/ffmpeg-macos (third_party/build-ffmpeg-macos.sh). Without it media/build-media.sh
# falls back to Homebrew's FFmpeg (GPL, built for the running macOS): then the app is for testing only.
# The app is built for one architecture (ARCH, default this Mac's).
# Environment: MACOS_MIN (default 13.0), SIGN_IDENTITY (as --identity), NOTARY_PROFILE (keychain profile of
# "xcrun notarytool store-credentials", default fastvideo-notary).
set -eu

APP_NAME="fastvideo SRT receiver"
BUNDLE_ID="ch.fastvideo.srt-receiver"
EXE="fastvideo-receiver"
MACOS_MIN=${MACOS_MIN:-13.0} # Go 1.27 and VideoToolbox CBR need macOS 13
IDENTITY=${SIGN_IDENTITY:--}
NOTARY_PROFILE=${NOTARY_PROFILE:-fastvideo-notary}
ARCH=${ARCH:-$(uname -m)}
ZIP=0 DMG=0 NOTARIZE=0 INSTALL=0
while [ $# -gt 0 ]; do
	case "$1" in
	--identity) IDENTITY="$2"; shift ;;
	--zip) ZIP=1 ;;
	--dmg) DMG=1 ;;
	--install) INSTALL=1 ;;
	--notarize) NOTARIZE=1; ZIP=1 ;;
	-h|--help) sed -n '2,20p' "$0"; exit 0 ;;
	*) echo "unknown option $1" >&2; exit 2 ;;
	esac
	shift
done
if [ "$NOTARIZE" = 1 ] && [ "$IDENTITY" = "-" ]; then
	echo "--notarize needs --identity \"Developer ID Application: ...\"" >&2
	exit 2
fi

cd "$(dirname "$0")"
HERE=$(pwd)
if ! command -v go >/dev/null 2>&1 && [ -x /opt/homebrew/bin/brew ]; then
	eval "$(/opt/homebrew/bin/brew shellenv)"
fi
VERSION=$(tr -d ' \r\n' < VERSION)
realpath_() { python3 -c 'import os,sys; print(os.path.realpath(sys.argv[1]))' "$1"; }

# ---- libsrt ----
if [ -z "${SRT_LIB:-}" ]; then
	if [ -f third_party/srt-macos/lib/libsrt.1.5.dylib ]; then
		SRT_LIB="$HERE/third_party/srt-macos/lib/libsrt.1.5.dylib"
	elif command -v brew >/dev/null 2>&1 && [ -f "$(brew --prefix srt)/lib/libsrt.1.5.dylib" ]; then
		SRT_LIB="$(brew --prefix srt)/lib/libsrt.1.5.dylib"
	else
		echo "no libsrt: run third_party/build-srt-macos.sh or brew install srt" >&2
		exit 1
	fi
fi
SRT_LIB=$(realpath_ "$SRT_LIB")
if nm -u "$SRT_LIB" | grep -q pthread_atfork && [ "${ALLOW_FORK_HANDLER:-0}" != 1 ]; then
	echo "error: $SRT_LIB registers a fork handler that can hang the media processes." >&2
	echo "       Build libsrt with third_party/build-srt-macos.sh (or set ALLOW_FORK_HANDLER=1 to test anyway)." >&2
	exit 1
fi
lipo "$SRT_LIB" -verify_arch "$ARCH" || { echo "error: $SRT_LIB lacks $ARCH" >&2; exit 1; }
echo "libsrt: $SRT_LIB"

# ---- the programs ----
DIST=${DIST:-$HERE/dist}
APP="$DIST/$APP_NAME.app"
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Frameworks" "$APP/Contents/Resources/licenses"
case "$ARCH" in arm64) goarch=arm64 ;; x86_64) goarch=amd64 ;; *) echo "unknown arch $ARCH" >&2; exit 1 ;; esac
export GOTOOLCHAIN=local CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET="$MACOS_MIN"
# in the flags as well: they are part of Go's build cache key, the environment variable is not
export CGO_CFLAGS="-O2 -mmacosx-version-min=$MACOS_MIN" CGO_LDFLAGS="-mmacosx-version-min=$MACOS_MIN"
go vet ./...
GOARCH=$goarch go build -trimpath -buildvcs=false -ldflags "-s -w -X main.version=$VERSION" -o "$APP/Contents/MacOS/$EXE" .
ARCH="$ARCH" MACOS_MIN="$MACOS_MIN" media/build-media.sh >/dev/null
cp bin/streamer-media "$APP/Contents/MacOS/"

# ---- libraries: copy each one and what it needs, point them at each other ----
FW="$APP/Contents/Frameworks"
LICENSES="$APP/Contents/Resources/licenses"
is_system() { case "$1" in /usr/lib/*|/System/*) return 0 ;; *) return 1 ;; esac; }
deps() { otool -L "$1" | awk '/^\t/ {print $1}' | sort -u; }
# licences of a Homebrew formula: the files at the top of its keg
brew_licenses() {
	local keg name f
	keg=$(dirname "$(dirname "$1")")
	case "$keg" in */Cellar/*) ;; *) return 0 ;; esac
	name=$(basename "$(dirname "$keg")")
	for f in "$keg"/LICENSE* "$keg"/COPYING* "$keg"/NOTICE*; do
		[ -f "$f" ] || continue
		mkdir -p "$LICENSES/$name"
		cp "$f" "$LICENSES/$name/"
	done
}
bundle_lib() { # $1 = source path, $2 = name in Frameworks (recursive: keep the variables local)
	local dst d base src
	dst="$FW/$2"
	[ -f "$dst" ] && return 0
	cp "$1" "$dst"
	chmod u+w "$dst"
	install_name_tool -id "@rpath/$2" "$dst" 2>/dev/null
	brew_licenses "$1"
	for d in $(deps "$1"); do
		is_system "$d" && continue
		case "$d" in "@rpath/$2"|"$1") continue ;; esac
		base=$(basename "$d")
		[ "$base" = "$2" ] && continue
		case "$d" in
		@rpath/*|@loader_path/*) src="$(dirname "$1")/$base" ;;
		*) src="$d" ;;
		esac
		src=$(realpath_ "$src")
		bundle_lib "$src" "$base"
		install_name_tool -change "$d" "@loader_path/$base" "$dst" 2>/dev/null
	done
}
# a program: its libraries into Frameworks, found through @rpath (@executable_path/../Frameworks)
bundle_exe() {
	local exe d base src
	exe="$1"
	for d in $(deps "$exe"); do
		is_system "$d" && continue
		base=$(basename "$d")
		case "$d" in
		@rpath/*|@loader_path/*|@executable_path/*) src="$HERE/bin/$base" ;;
		*) src="$d" ;;
		esac
		src=$(realpath_ "$src")
		bundle_lib "$src" "$base"
		[ "$d" = "@rpath/$base" ] || install_name_tool -change "$d" "@rpath/$base" "$exe" 2>/dev/null
	done
}
bundle_lib "$SRT_LIB" libsrt.1.5.dylib
for f in "$(dirname "$(dirname "$SRT_LIB")")"/LICENSE*.txt; do [ -f "$f" ] && cp "$f" "$LICENSES/"; done
bundle_exe "$APP/Contents/MacOS/streamer-media"
# libvmx: the video codec of OMT, loaded at run time (not in otool -L); without it OMT sends only sound
bundle_lib "$HERE/third_party/omt/macos/libvmx.dylib" libvmx.dylib
cp LICENSE "$LICENSES/LICENSE-fastvideo-receiver-0BSD.txt"
cp third_party/omt/LICENSE.txt "$LICENSES/LICENSE-omt-MIT.txt"
cp third_party/opus-macos/COPYING "$LICENSES/LICENSE-opus-BSD.txt" # linked into the program (talkback)
if [ -f third_party/ffmpeg-macos/BUILD.txt ]; then
	cp third_party/ffmpeg-macos/LICENSE-ffmpeg-LGPL-2.1.txt "$LICENSES/"
	cp third_party/ffmpeg-macos/BUILD.txt "$LICENSES/FFmpeg-BUILD.txt" # version, source URL and SHA-256, configuration
else
	echo "warning: Homebrew's FFmpeg (GPL) in the app: for testing only, not to pass on" >&2
fi
# Go itself and the modules in the program (websocket, qrcode, x/sys ...)
cp "$(go env GOROOT)/LICENSE" "$LICENSES/go.txt" 2>/dev/null || cp "$(go env GOROOT)/../LICENSE" "$LICENSES/go.txt"
go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' . | sort -u | while read -r module dir; do
	text=$(find "$dir" -maxdepth 1 -name 'LICENSE*' | head -1)
	[ -n "$text" ] || { echo "no licence file found for $module" >&2; exit 1; }
	cp "$text" "$LICENSES/$(echo "$module" | tr / _).txt"
	chmod 644 "$LICENSES/$(echo "$module" | tr / _).txt"
done
cp licenses/omt-vmx-LICENSE.txt "$LICENSES/" 2>/dev/null || true

# nothing may point outside macOS and the bundle any more
bad=0
for f in "$APP/Contents/MacOS/$EXE" "$APP/Contents/MacOS/streamer-media" "$FW"/*.dylib; do
	for d in $(deps "$f"); do
		case "$d" in /usr/lib/*|/System/*|@rpath/*|@loader_path/*|@executable_path/*) ;;
		*) echo "error: $(basename "$f") still needs $d" >&2; bad=1 ;; esac
	done
	lipo "$f" -verify_arch "$ARCH" || { echo "error: $(basename "$f") lacks $ARCH" >&2; bad=1; }
done
[ "$bad" = 0 ] || exit 1
echo "libraries: $(ls "$FW" | wc -l | tr -d ' ') in Frameworks"

# the lowest macOS: the highest minos of all parts
minos=$(for f in "$APP/Contents/MacOS/$EXE" "$APP/Contents/MacOS/streamer-media" "$FW"/*.dylib; do
	otool -l "$f" | awk '/minos/ {print $2}'
done | sort -t. -k1,1n -k2,2n | tail -1)
echo "lowest macOS: $minos"

# ---- icon ----
ICONSET="$DIST/AppIcon.iconset"
rm -rf "$ICONSET"
mkdir -p "$ICONSET"
for s in 16 32 128 256 512; do
	sips -z $s $s logo/fast_video_SRT_receiver_logo.png --out "$ICONSET/icon_${s}x${s}.png" >/dev/null
	d=$((s * 2))
	sips -z $d $d logo/fast_video_SRT_receiver_logo.png --out "$ICONSET/icon_${s}x${s}@2x.png" >/dev/null
done
iconutil -c icns "$ICONSET" -o "$APP/Contents/Resources/AppIcon.icns"
rm -rf "$ICONSET"

# ---- Info.plist ----
cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key>
	<string>$APP_NAME</string>
	<key>CFBundleDisplayName</key>
	<string>$APP_NAME</string>
	<key>CFBundleIdentifier</key>
	<string>$BUNDLE_ID</string>
	<key>CFBundleExecutable</key>
	<string>$EXE</string>
	<key>CFBundleIconFile</key>
	<string>AppIcon</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleShortVersionString</key>
	<string>$VERSION</string>
	<key>CFBundleVersion</key>
	<string>$VERSION</string>
	<key>CFBundleInfoDictionaryVersion</key>
	<string>6.0</string>
	<key>LSMinimumSystemVersion</key>
	<string>$minos</string>
	<key>LSApplicationCategoryType</key>
	<string>public.app-category.video</string>
	<key>NSHighResolutionCapable</key>
	<true/>
	<key>NSHumanReadableCopyright</key>
	<string>Copyright © 2026 Peter Aellig. 0BSD. libsrt: MPL-2.0. FFmpeg: LGPL-2.1. OMT: MIT. Opus: BSD. See licenses.</string>
	<key>NSAppTransportSecurity</key>
	<dict>
		<key>NSAllowsLocalNetworking</key>
		<true/>
	</dict>
	<key>NSMicrophoneUsageDescription</key>
	<string>The microphone is for the talkback between control room and studio.</string>
	<key>NSLocalNetworkUsageDescription</key>
	<string>fastvideo SRT receiver receives SRT video streams, sends the return feed and finds OMT and NDI sources on your network.</string>
	<key>NSBonjourServices</key>
	<array>
		<string>_omt._tcp</string>
		<string>_ndi._tcp</string>
	</array>
</dict>
</plist>
PLIST
printf 'APPL????' > "$APP/Contents/PkgInfo"
plutil -lint "$APP/Contents/Info.plist" >/dev/null

# ---- signing: libraries first, then the programs and the app ----
if [ "$IDENTITY" = "-" ]; then
	# Ad-hoc: no hardened runtime, it would refuse libraries without a Team ID.
	SIGN=(codesign --force --sign -)
	echo "signing ad-hoc"
else
	SIGN=(codesign --force --sign "$IDENTITY" --timestamp --options runtime)
	echo "signing as $IDENTITY with the hardened runtime"
fi
# The media process loads the NDI runtime of NDI Tools / the NDI SDK (another vendor's signature).
MEDIAENT="$DIST/media-entitlements.plist"
cat > "$MEDIAENT" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>com.apple.security.cs.disable-library-validation</key>
	<true/>
</dict>
</plist>
PLIST
# The app itself records sound for the talkback; the hardened runtime needs this to ask for the microphone.
APPENT="$DIST/app-entitlements.plist"
cat > "$APPENT" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>com.apple.security.device.audio-input</key>
	<true/>
</dict>
</plist>
PLIST
for f in "$FW"/*.dylib; do "${SIGN[@]}" "$f"; done
"${SIGN[@]}" --entitlements "$MEDIAENT" "$APP/Contents/MacOS/streamer-media"
"${SIGN[@]}" --entitlements "$APPENT" "$APP"
codesign --verify --deep --strict "$APP"
rm -f "$MEDIAENT" "$APPENT"
echo "built: $APP"

# ---- to pass on ----
BASE="fastvideo-SRT-receiver-$VERSION-macOS"
ZIPFILE="$DIST/$BASE.zip"
make_zip() { rm -f "$ZIPFILE"; ditto -c -k --keepParent "$APP" "$ZIPFILE"; echo "zip: $ZIPFILE"; }
[ "$ZIP" = 1 ] && make_zip
if [ "$NOTARIZE" = 1 ]; then
	# Once: xcrun notarytool store-credentials fastvideo-notary --apple-id <id> --team-id <TEAMID>
	xcrun notarytool submit "$ZIPFILE" --keychain-profile "$NOTARY_PROFILE" --wait
	xcrun stapler staple "$APP"
	make_zip # again, with the ticket stapled to the app
fi
if [ "$DMG" = 1 ]; then
	DMGFILE="$DIST/$BASE.dmg"
	STAGE="$DIST/dmg"
	rm -rf "$STAGE" "$DMGFILE"
	mkdir -p "$STAGE"
	ditto "$APP" "$STAGE/$APP_NAME.app"
	ln -s /Applications "$STAGE/Applications"
	hdiutil create -volname "$APP_NAME $VERSION" -srcfolder "$STAGE" -ov -format UDZO "$DMGFILE" >/dev/null
	rm -rf "$STAGE"
	[ "$IDENTITY" != "-" ] && codesign --force --sign "$IDENTITY" --timestamp "$DMGFILE"
	if [ "$NOTARIZE" = 1 ]; then
		xcrun notarytool submit "$DMGFILE" --keychain-profile "$NOTARY_PROFILE" --wait
		xcrun stapler staple "$DMGFILE"
	fi
	echo "dmg: $DMGFILE"
fi

# ---- one place only ----
# macOS keeps the permission for the local network per app and place: every copy under another name or in another folder
# is one more entry in System Settings and has to be allowed again. So the build folder is not made known to macOS, and
# --install always puts the app to the same place, with a link on the desktop.
LSREGISTER=/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister
"$LSREGISTER" -u "$APP" >/dev/null 2>&1 || true
if [ "$INSTALL" = 1 ]; then
	TARGET="${INSTALL_DIR:-/Applications}/$APP_NAME.app"
	if pgrep -f "/$APP_NAME[^/]*\.app/Contents/MacOS/$EXE" >/dev/null; then
		echo "not installed: $APP_NAME is running, quit it first" >&2
		exit 1
	fi
	NEW="$TARGET.new"
	rm -rf "$NEW"
	ditto "$APP" "$NEW"
	codesign --verify --deep --strict "$NEW"
	if [ -e "$TARGET" ]; then # the version until now goes to the trash
		"$LSREGISTER" -u "$TARGET" >/dev/null 2>&1 || true
		mv "$TARGET" "$HOME/.Trash/$APP_NAME $(date +%Y-%m-%d-%H%M%S).app"
	fi
	mv "$NEW" "$TARGET"
	"$LSREGISTER" -f "$TARGET"
	LINK="${LINK_DIR:-$HOME/Desktop}/$APP_NAME"
	if [ -L "$LINK" ] || [ ! -e "$LINK" ]; then ln -sfn "$TARGET" "$LINK"; fi
	echo "installed: $TARGET"
fi
