#!/bin/sh
# Builds "fastvideo SRT sender.app" for macOS: the program, the media process (sender-media), libsrt, FFmpeg (LGPL),
# OMT, so the app runs on Macs without Homebrew. Writes dist/fastvideo SRT sender.app and, on request, a .zip / .dmg.
# Adapted from SRT Bridge (srt_bridge/build-app.sh).
#
#   ./build-app.sh                      ad-hoc signed app (runs on this Mac and, after a right-click > Open, on others)
#   ./build-app.sh --zip --dmg          also dist/fastvideo-SRT-sender-<version>-macOS.zip / .dmg to pass on
#   ./build-app.sh --install            also puts it to /Applications in place of the old one, link on the desktop
#   ./build-app.sh --identity "Developer ID Application: Name (TEAMID)" --zip --notarize
#                                       signed with a Developer ID and the hardened runtime, notarized by Apple
#
# Before: third_party/build-srt-macos.sh (libsrt without fork handler) and third_party/build-ffmpeg-macos.sh (FFmpeg,
# LGPL); the DeckLink SDK for SDI (media/build-media.sh finds it). NDI is loaded at run time from NDI Tools.
# Environment: MACOS_MIN (default 13.0), DIST (default dist), SIGN_IDENTITY, NOTARY_PROFILE (default fastvideo-notary).
set -eu

APP_NAME="fastvideo SRT sender"
BUNDLE_ID="ch.fastvideo.srt-sender"
EXE="fastvideo-sender"
MACOS_MIN=${MACOS_MIN:-13.0} # Go 1.27 itself needs macOS 13
IDENTITY=${SIGN_IDENTITY:--}
NOTARY_PROFILE=${NOTARY_PROFILE:-fastvideo-notary}
ZIP=0 DMG=0 NOTARIZE=0 INSTALL=0
while [ $# -gt 0 ]; do
	case "$1" in
	--identity) IDENTITY="$2"; shift ;;
	--zip) ZIP=1 ;;
	--dmg) DMG=1 ;;
	--install) INSTALL=1 ;;
	--notarize) NOTARIZE=1; ZIP=1 ;;
	-h|--help) sed -n '2,16p' "$0"; exit 0 ;;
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

SRT_LIB="$HERE/third_party/srt-macos/lib/libsrt.1.5.dylib"
[ -f "$SRT_LIB" ] || { echo "no libsrt: run third_party/build-srt-macos.sh" >&2; exit 1; }
if nm -u "$SRT_LIB" | grep -q pthread_atfork; then
	echo "error: $SRT_LIB registers a fork handler that can hang the media processes" >&2
	exit 1
fi
[ -f third_party/ffmpeg-macos/lib/libavcodec.dylib ] || { echo "no FFmpeg: run third_party/build-ffmpeg-macos.sh" >&2; exit 1; }

# ---- the programs ----
MACOS_MIN="$MACOS_MIN" ./media/build-media.sh
ARCHS=$(lipo -archs bin/sender-media)
echo "architectures: $ARCHS"
DIST=${DIST:-$HERE/dist}
APP="$DIST/$APP_NAME.app"
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Frameworks" "$APP/Contents/Resources/licenses"
export GOTOOLCHAIN=local CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET="$MACOS_MIN"
export CGO_CFLAGS="-O2 -mmacosx-version-min=$MACOS_MIN" CGO_LDFLAGS="-mmacosx-version-min=$MACOS_MIN"
go vet ./...
parts=""
for a in $ARCHS; do
	case "$a" in arm64) goarch=arm64 ;; x86_64) goarch=amd64 ;; *) echo "unknown arch $a" >&2; exit 1 ;; esac
	GOARCH=$goarch go build -trimpath -buildvcs=false -ldflags "-s -w -X main.version=$VERSION" -o "$DIST/$EXE-$a" .
	parts="$parts $DIST/$EXE-$a"
done
# shellcheck disable=SC2086
lipo -create $parts -output "$APP/Contents/MacOS/$EXE"
# shellcheck disable=SC2086
rm -f $parts
cp bin/sender-media "$APP/Contents/MacOS/"

# ---- libraries ----
FW="$APP/Contents/Frameworks"
LICENSES="$APP/Contents/Resources/licenses"
cp "$SRT_LIB" "$FW/libsrt.1.5.dylib"
cp bin/*.dylib "$FW/"
chmod u+w "$FW"/*.dylib
cp "$HERE/LICENSE" "$LICENSES/fastvideo-srt-sender-0BSD.txt"
cp third_party/srt-macos/LICENSE-srt-MPL-2.0.txt "$LICENSES/libsrt-MPL-2.0.txt"
cp third_party/srt-macos/LICENSE-mbedtls-Apache-2.0.txt "$LICENSES/mbedtls-Apache-2.0.txt"
cp third_party/ffmpeg-macos/LICENSE-ffmpeg-LGPL-2.1.txt "$LICENSES/ffmpeg-LGPL-2.1.txt"
cp third_party/ffmpeg-macos/BUILD.txt "$LICENSES/ffmpeg-BUILD.txt"
cp third_party/omt/LICENSE.txt "$LICENSES/omt-vmx-LICENSE.txt"
cp licenses/golang.org_x_sys.txt "$LICENSES/"
cp third_party/opus-macos/COPYING "$LICENSES/opus-BSD.txt" # linked into the program (talkback)
cp usbtally/firmware/LICENSES.txt "$LICENSES/esp32-firmware-LICENSES.txt" # programs for the USB lamps, inside the program

# nothing may point outside macOS and the bundle
deps() { otool -L "$1" | awk '/^\t/ {print $1}' | sort -u; }
bad=0
for f in "$APP/Contents/MacOS/$EXE" "$APP/Contents/MacOS/sender-media" "$FW"/*.dylib; do
	for d in $(deps "$f"); do
		case "$d" in /usr/lib/*|/System/*|@rpath/*|@loader_path/*|@executable_path/*) ;;
		*) echo "error: $(basename "$f") still needs $d" >&2; bad=1 ;; esac
	done
	for a in $ARCHS; do lipo "$f" -verify_arch "$a" || { echo "error: $(basename "$f") lacks $a" >&2; bad=1; }; done
done
for d in $(deps "$APP/Contents/MacOS/sender-media"); do
	case "$d" in @rpath/*) [ -f "$FW/$(basename "$d")" ] || { echo "error: $d is not in Frameworks" >&2; bad=1; } ;; esac
done
[ "$bad" = 0 ] || exit 1
minos=$(for f in "$APP/Contents/MacOS/$EXE" "$APP/Contents/MacOS/sender-media" "$FW"/*.dylib; do
	otool -l "$f" | awk '/minos/ {print $2}'
done | sort -t. -k1,1n -k2,2n | tail -1)
echo "lowest macOS: $minos"

# ---- icon ----
ICONSET="$DIST/AppIcon.iconset"
rm -rf "$ICONSET"
mkdir -p "$ICONSET"
for s in 16 32 128 256 512; do
	sips -z $s $s logo/fast_video_SRT.png --out "$ICONSET/icon_${s}x${s}.png" >/dev/null
	d=$((s * 2))
	sips -z $d $d logo/fast_video_SRT.png --out "$ICONSET/icon_${s}x${s}@2x.png" >/dev/null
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
	<key>NSAppSleepDisabled</key>
	<true/>
	<key>NSHumanReadableCopyright</key>
	<string>Copyright © 2026 Peter Aellig. 0BSD. libsrt: MPL-2.0. FFmpeg: LGPL. OMT: MIT. Opus: BSD. See licenses.</string>
	<key>NSAppTransportSecurity</key>
	<dict>
		<key>NSAllowsLocalNetworking</key>
		<true/>
	</dict>
	<key>NSMicrophoneUsageDescription</key>
	<string>The microphone is for the talkback between control room and studio.</string>
	<key>NSLocalNetworkUsageDescription</key>
	<string>fastvideo SRT sender sends SRT video streams to devices on your network and finds OMT and NDI sources.</string>
	<key>NSBonjourServices</key>
	<array>
		<string>_ndi._tcp</string>
		<string>_omt._tcp</string>
	</array>
</dict>
</plist>
PLIST
printf 'APPL????' > "$APP/Contents/PkgInfo"
plutil -lint "$APP/Contents/Info.plist" >/dev/null

# ---- signing: libraries first, then the media process, then the app ----
if [ "$IDENTITY" = "-" ]; then
	SIGN="codesign --force --sign -" # ad hoc: no hardened runtime, it would refuse libraries without a Team ID
	echo "signing ad-hoc"
else
	SIGN="codesign --force --sign \"$IDENTITY\" --timestamp --options runtime"
	echo "signing as $IDENTITY with the hardened runtime"
fi
# The media process loads the NDI runtime of NDI Tools and the DeckLink API of Desktop Video (other vendors' signatures).
ENT="$DIST/media-entitlements.plist"
cat > "$ENT" <<'PLIST'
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
for f in "$FW"/*.dylib; do eval "$SIGN \"\$f\""; done
eval "$SIGN --entitlements \"\$ENT\" \"\$APP/Contents/MacOS/sender-media\""
eval "$SIGN --entitlements \"\$APPENT\" \"\$APP\""
codesign --verify --deep --strict "$APP"
rm -f "$ENT" "$APPENT"
echo "built: $APP"

# ---- to pass on ----
ZIPFILE="$DIST/fastvideo-SRT-sender-$VERSION-macOS.zip"
make_zip() { rm -f "$ZIPFILE"; ditto -c -k --keepParent "$APP" "$ZIPFILE"; echo "zip: $ZIPFILE"; }
[ "$ZIP" = 1 ] && make_zip
if [ "$NOTARIZE" = 1 ]; then
	# Once: xcrun notarytool store-credentials fastvideo-notary --apple-id <id> --team-id <TEAMID>
	xcrun notarytool submit "$ZIPFILE" --keychain-profile "$NOTARY_PROFILE" --wait
	xcrun stapler staple "$APP"
	make_zip
fi
if [ "$DMG" = 1 ]; then
	DMGFILE="$DIST/fastvideo-SRT-sender-$VERSION-macOS.dmg"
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
