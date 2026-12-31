#!/bin/sh
# Builds "SRT Bridge.app" for macOS: the bridge, libsrt and every library libsrt needs that is not part of
# macOS, so the app runs on Macs without Homebrew. Writes dist/SRT Bridge.app and, on request, a .zip / .dmg.
#
#   ./build-app.sh                      ad-hoc signed app (runs on this Mac and, after a right-click > Open,
#                                       on others)
#   ./build-app.sh --zip --dmg          also dist/SRT-Bridge-<version>-macOS.zip / .dmg to pass on
#   ./build-app.sh --install            also puts it to /Applications in place of the old one, link on the desktop
#   ./build-app.sh --identity "Developer ID Application: Name (TEAMID)" --zip --notarize
#                                       signed with a Developer ID and the hardened runtime, notarized by Apple
#
# libsrt: third_party/srt-macos (third_party/build-srt-macos.sh: mbedTLS built in, macOS 12+, can be
# universal) when it is there, else Homebrew's (brew install srt: OpenSSL is bundled as well, and the app
# needs the macOS version Homebrew built for). SRT_LIB=/path/to/libsrt.dylib picks another one.
#
# Bridge Output (OMT, NDI; ../srt_bridge_output/build.sh) goes into Contents/MacOS/output, where the tab «Outputs»
# finds it; its libraries libomt and libvmx into Contents/Frameworks. OUTPUT=0 leaves it out.
# The WHIP input (../srt_bridge_whip/build.sh: srt-bridge-whip and srt_bridge_aac) goes into Contents/MacOS/whip,
# where Setup › WHIP input finds it. WHIP=0 leaves it out.
#
# Environment: ARCHS ("arm64", "x86_64" or "arm64 x86_64"; default: what the libsrt contains),
# MACOS_MIN (default 13.0), DIST (output folder, default dist), SIGN_IDENTITY (same as --identity), NOTARY_PROFILE (keychain profile of
# "xcrun notarytool store-credentials", default srt-bridge-notary), NOTARY_KEYCHAIN (the keychain that profile is in,
# default the login keychain).
set -eu

APP_NAME="SRT Bridge"
BUNDLE_ID="ch.fastvideo.srt-bridge"
EXE="srt-bridge"
MACOS_MIN=${MACOS_MIN:-13.0} # Go 1.27 itself needs macOS 13
IDENTITY=${SIGN_IDENTITY:--}
NOTARY_PROFILE=${NOTARY_PROFILE:-srt-bridge-notary}
NOTARY_KEYCHAIN=${NOTARY_KEYCHAIN:-$HOME/Library/Keychains/login.keychain-db}
ZIP=0 DMG=0 NOTARIZE=0 INSTALL=0
while [ $# -gt 0 ]; do
	case "$1" in
	--identity) IDENTITY="$2"; shift ;;
	--zip) ZIP=1 ;;
	--dmg) DMG=1 ;;
	--install) INSTALL=1 ;;
	--notarize) NOTARIZE=1; ZIP=1 ;;
	-h|--help) sed -n '2,21p' "$0"; exit 0 ;;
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
VERSION=$(sed -n 's/^const version = "\(.*\)"/\1/p' main.go)

# ---- libsrt ----
if [ -z "${SRT_LIB:-}" ]; then
	if [ -f third_party/srt-macos/lib/libsrt.1.5.dylib ]; then
		SRT_LIB="$HERE/third_party/srt-macos/lib/libsrt.1.5.dylib"
	elif command -v brew >/dev/null 2>&1 && [ -f "$(brew --prefix srt)/lib/libsrt.1.5.dylib" ]; then
		SRT_LIB="$(brew --prefix srt)/lib/libsrt.1.5.dylib"
		echo "note: Homebrew's libsrt; for a portable app run third_party/build-srt-macos.sh first" >&2
	else
		echo "no libsrt: run third_party/build-srt-macos.sh or brew install srt" >&2
		exit 1
	fi
fi
SRT_LIB=$(python3 -c 'import os,sys; print(os.path.realpath(sys.argv[1]))' "$SRT_LIB")
# A libsrt with its fork handler (Homebrew's) can hang every program the bridge starts (firewall check,
# shutdown, browser) and leave it holding the bridge's ports: see third_party/build-srt-macos.sh.
if nm -u "$SRT_LIB" | grep -q pthread_atfork && [ "${ALLOW_FORK_HANDLER:-0}" != 1 ]; then
	echo "error: $SRT_LIB registers a fork handler that can hang the bridge." >&2
	echo "       Build libsrt with third_party/build-srt-macos.sh (or set ALLOW_FORK_HANDLER=1 to test anyway)." >&2
	exit 1
fi
ARCHS=${ARCHS:-$(lipo -archs "$SRT_LIB")}
echo "libsrt: $SRT_LIB ($ARCHS)"

# ---- the program ----
DIST=${DIST:-$HERE/dist}
APP="$DIST/$APP_NAME.app"
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Frameworks" "$APP/Contents/Resources/licenses"
export CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET="$MACOS_MIN"
# in the flags as well: they are part of Go's build cache key, the environment variable is not
export CGO_CFLAGS="-O2 -mmacosx-version-min=$MACOS_MIN" CGO_LDFLAGS="-mmacosx-version-min=$MACOS_MIN"
go vet ./...
parts=""
for a in $ARCHS; do
	case "$a" in arm64) goarch=arm64 ;; x86_64) goarch=amd64 ;; *) echo "unknown arch $a" >&2; exit 1 ;; esac
	GOARCH=$goarch go build -trimpath -ldflags '-s -w' -o "$DIST/$EXE-$a" .
	parts="$parts $DIST/$EXE-$a"
done
# shellcheck disable=SC2086
lipo -create $parts -output "$APP/Contents/MacOS/$EXE"
# shellcheck disable=SC2086
rm -f $parts

# ---- libraries: copy libsrt and what it needs, point them at each other ----
FW="$APP/Contents/Frameworks"
LICENSES="$APP/Contents/Resources/licenses"
is_system() { case "$1" in /usr/lib/*|/System/*) return 0 ;; *) return 1 ;; esac; }
deps() { otool -L "$1" | awk '/^\t/ {print $1}' | sort -u; }
# licenses of a Homebrew formula: the files at the top of its keg
brew_licenses() {
	keg=$(dirname "$(dirname "$1")")
	case "$keg" in */Cellar/*|*/opt/*) ;; *) return 0 ;; esac
	name=$(basename "$(dirname "$keg")")
	[ "$name" = "opt" ] && name=$(basename "$keg")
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
		src=$(python3 -c 'import os,sys; print(os.path.realpath(sys.argv[1]))' "$src")
		bundle_lib "$src" "$base"
		install_name_tool -change "$d" "@loader_path/$base" "$dst" 2>/dev/null
	done
}
bundle_lib "$SRT_LIB" libsrt.1.5.dylib
for f in "$(dirname "$(dirname "$SRT_LIB")")"/LICENSE*.txt; do [ -f "$f" ] && cp "$f" "$LICENSES/"; done
cp "$HERE/../LICENSE" "$LICENSES/LICENSE-srt-bridge-0BSD.txt"

# ---- Bridge Output ----
OUTDIR="$APP/Contents/MacOS/output"
if [ "${OUTPUT:-1}" = 1 ] && [ -x "$HERE/../srt_bridge_output/build.sh" ]; then
	ARCHS="$ARCHS" MACOS_MIN="$MACOS_MIN" "$HERE/../srt_bridge_output/build.sh" >/dev/null
	ob="$HERE/../srt_bridge_output/bin"
	mkdir -p "$OUTDIR"
	cp "$ob/srt-bridge-output" "$ob/srt_bridge_decoder" "$OUTDIR/"
	cp "$ob/libomt.dylib" "$ob/libvmx.dylib" "$FW/"
	cp "$HERE/../srt_bridge_output/engine/third_party/omt/LICENSE.txt" "$LICENSES/LICENSE-omt-MIT.txt"
	echo "Bridge Output: $OUTDIR"
fi

# ---- WHIP input ----
WHIPDIR="$APP/Contents/MacOS/whip"
if [ "${WHIP:-1}" = 1 ] && [ -x "$HERE/../srt_bridge_whip/build.sh" ]; then
	ARCHS="$ARCHS" MACOS_MIN="$MACOS_MIN" "$HERE/../srt_bridge_whip/build.sh" >/dev/null
	wb="$HERE/../srt_bridge_whip/bin"
	mkdir -p "$WHIPDIR"
	cp "$wb/srt-bridge-whip" "$wb/srt_bridge_aac" "$WHIPDIR/"
	cp "$wb/third_party_licenses.txt" "$LICENSES/LICENSES-whip-go-modules.txt"
	cp "$HERE/../srt_bridge_whip/engine/third_party/opus/COPYING" "$LICENSES/LICENSE-opus-BSD.txt"
	echo "WHIP input: $WHIPDIR"
fi

# nothing may point outside macOS and the bundle any more
bad=0
for f in "$APP/Contents/MacOS/$EXE" "$OUTDIR/srt-bridge-output" "$OUTDIR/srt_bridge_decoder" "$WHIPDIR/srt-bridge-whip" "$WHIPDIR/srt_bridge_aac" "$FW"/*.dylib; do
	[ -f "$f" ] || continue
	for d in $(deps "$f"); do
		case "$d" in /usr/lib/*|/System/*|@rpath/*|@loader_path/*|@executable_path/*) ;;
		*) echo "error: $(basename "$f") still needs $d" >&2; bad=1 ;; esac
	done
	for a in $ARCHS; do
		lipo "$f" -verify_arch "$a" || { echo "error: $(basename "$f") lacks $a" >&2; bad=1; }
	done
done
[ "$bad" = 0 ] || exit 1

# the lowest macOS: the highest minos of all parts
minos=$(for f in "$APP/Contents/MacOS/$EXE" "$OUTDIR/srt-bridge-output" "$OUTDIR/srt_bridge_decoder" "$WHIPDIR/srt-bridge-whip" "$WHIPDIR/srt_bridge_aac" "$FW"/*.dylib; do
	[ -f "$f" ] || continue
	otool -l "$f" | awk '/minos/ {print $2}'
done | sort -t. -k1,1n -k2,2n | tail -1)
echo "lowest macOS: $minos"

# ---- icon ----
ICONSET="$DIST/AppIcon.iconset"
rm -rf "$ICONSET"
mkdir -p "$ICONSET"
for s in 16 32 128 256 512; do
	sips -z $s $s logo/srt_bridge_logo.png --out "$ICONSET/icon_${s}x${s}.png" >/dev/null
	d=$((s * 2))
	sips -z $d $d logo/srt_bridge_logo.png --out "$ICONSET/icon_${s}x${s}@2x.png" >/dev/null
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
	<string>Copyright © 2026 Peter Aellig. 0BSD. libsrt: MPL-2.0. OMT: MIT.</string>
	<key>NSAppleEventsUsageDescription</key>
	<string>SRT Bridge asks System Events to shut down this Mac when you choose «Shut down this computer» in its interface.</string>
	<key>NSAppTransportSecurity</key>
	<dict>
		<key>NSAllowsLocalNetworking</key>
		<true/>
	</dict>
	<key>NSLocalNetworkUsageDescription</key>
	<string>SRT Bridge sends and receives SRT video streams to and from devices on your network.</string>
</dict>
</plist>
PLIST
printf 'APPL????' > "$APP/Contents/PkgInfo"
plutil -lint "$APP/Contents/Info.plist" >/dev/null

# ---- signing: libraries first, then the app ----
ENT="$DIST/entitlements.plist"
cat > "$ENT" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>com.apple.security.automation.apple-events</key>
	<true/>
</dict>
</plist>
PLIST
if [ "$IDENTITY" = "-" ]; then
	# Ad-hoc: no hardened runtime, it would refuse libraries without a Team ID.
	SIGN="codesign --force --sign -"
	echo "signing ad-hoc"
else
	SIGN="codesign --force --sign \"$IDENTITY\" --timestamp --options runtime"
	echo "signing as $IDENTITY with the hardened runtime"
fi
# The decoder loads the NDI runtime of NDI Tools (another vendor's signature): it may load foreign libraries.
DECENT="$DIST/decoder-entitlements.plist"
cat > "$DECENT" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>com.apple.security.cs.disable-library-validation</key>
	<true/>
</dict>
</plist>
PLIST
for f in "$FW"/*.dylib; do eval "$SIGN \"\$f\""; done
if [ -d "$OUTDIR" ]; then
	eval "$SIGN --entitlements \"\$DECENT\" \"\$OUTDIR/srt_bridge_decoder\""
	eval "$SIGN \"\$OUTDIR/srt-bridge-output\""
fi
if [ -d "$WHIPDIR" ]; then
	eval "$SIGN \"\$WHIPDIR/srt_bridge_aac\""
	eval "$SIGN \"\$WHIPDIR/srt-bridge-whip\""
fi
eval "$SIGN --entitlements \"\$ENT\" \"\$APP\""
codesign --verify --deep --strict "$APP"
rm -f "$ENT" "$DECENT"
echo "built: $APP"

# ---- to pass on ----
ZIPFILE="$DIST/SRT-Bridge-$VERSION-macOS.zip"
make_zip() { rm -f "$ZIPFILE"; ditto -c -k --keepParent "$APP" "$ZIPFILE"; echo "zip: $ZIPFILE"; }
[ "$ZIP" = 1 ] && make_zip
if [ "$NOTARIZE" = 1 ]; then
	# Once: xcrun notarytool store-credentials srt-bridge-notary --apple-id <id> --team-id <TEAMID> \
	#   --keychain ~/Library/Keychains/login.keychain-db  (without --keychain the profile went missing mid-build)
	xcrun notarytool submit "$ZIPFILE" --keychain-profile "$NOTARY_PROFILE" --keychain "$NOTARY_KEYCHAIN" --wait
	xcrun stapler staple "$APP"
	make_zip # again, with the ticket stapled to the app
fi
if [ "$DMG" = 1 ]; then
	DMGFILE="$DIST/SRT-Bridge-$VERSION-macOS.dmg"
	STAGE="$DIST/dmg"
	rm -rf "$STAGE" "$DMGFILE"
	mkdir -p "$STAGE"
	ditto "$APP" "$STAGE/$APP_NAME.app"
	ln -s /Applications "$STAGE/Applications"
	hdiutil create -volname "$APP_NAME $VERSION" -srcfolder "$STAGE" -ov -format UDZO "$DMGFILE" >/dev/null
	rm -rf "$STAGE"
	[ "$IDENTITY" != "-" ] && codesign --force --sign "$IDENTITY" --timestamp "$DMGFILE"
	if [ "$NOTARIZE" = 1 ]; then
		xcrun notarytool submit "$DMGFILE" --keychain-profile "$NOTARY_PROFILE" --keychain "$NOTARY_KEYCHAIN" --wait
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
