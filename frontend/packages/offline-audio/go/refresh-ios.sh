#!/bin/sh
# Builds go/ioslib as static libraries for the Apple app and wraps them in
# <out>/EveyOfflineAudioGo.xcframework (default ../ios/build): one slice for
# the device, one for the simulator. The podspec runs this when the framework
# is missing. On macOS the compiler and SDKs come from Xcode; elsewhere give a
# clang that targets Apple platforms as IOS_CC, with IOS_SDK and
# IOS_SIMULATOR_SDK. The Go toolchain is pinned like refresh-android.sh.
set -eu
cd "$(dirname "$0")"
out=${1:-$(pwd)/../ios/build}
min=16.4
export GOTOOLCHAIN=go1.27.0

command -v go >/dev/null || { echo "refresh-ios: go not in PATH (any >= 1.21, pins itself to $GOTOOLCHAIN)" >&2; exit 2; }
if command -v xcrun >/dev/null 2>&1; then
  : "${IOS_CC:=$(xcrun --sdk iphoneos --find clang)}"
  : "${IOS_SDK:=$(xcrun --sdk iphoneos --show-sdk-path)}"
  : "${IOS_SIMULATOR_SDK:=$(xcrun --sdk iphonesimulator --show-sdk-path)}"
fi
: "${IOS_CC:?refresh-ios: no xcrun here, set IOS_CC}"
: "${IOS_SDK:?refresh-ios: no xcrun here, set IOS_SDK}"
: "${IOS_SIMULATOR_SDK:?refresh-ios: no xcrun here, set IOS_SIMULATOR_SDK}"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# build <slice> <goarch> <clang target> <sdk>
build() {
  cc="$tmp/cc-$1-$2"
  printf '#!/bin/sh\nexec "%s" -target %s -isysroot "%s" -Wno-unused-command-line-argument %s "$@"\n' \
    "$IOS_CC" "$3" "$4" "${IOS_CC_FLAGS:-}" > "$cc"
  chmod +x "$cc"
  mkdir -p "$tmp/$1"
  GOOS=ios GOARCH=$2 CGO_ENABLED=1 CC="$cc" \
    go build -tags ios -trimpath -buildmode=c-archive -ldflags=-s \
    -o "$tmp/$1/$2.a" ./ioslib
}

build ios-arm64 arm64 "arm64-apple-ios$min" "$IOS_SDK"
mv "$tmp/ios-arm64/arm64.a" "$tmp/ios-arm64/libeveyofflineaudio.a"

build sim arm64 "arm64-apple-ios$min-simulator" "$IOS_SIMULATOR_SDK"
sim=ios-arm64-simulator
simarchs='<string>arm64</string>'
if command -v lipo >/dev/null 2>&1; then
  # An Intel Mac runs the simulator as x86_64: one fat library for both.
  build sim amd64 "x86_64-apple-ios$min-simulator" "$IOS_SIMULATOR_SDK"
  sim=ios-arm64_x86_64-simulator
  simarchs='<string>arm64</string><string>x86_64</string>'
  mkdir -p "$tmp/$sim"
  lipo -create "$tmp/sim/arm64.a" "$tmp/sim/amd64.a" -output "$tmp/$sim/libeveyofflineaudio.a"
else
  mkdir -p "$tmp/$sim"
  mv "$tmp/sim/arm64.a" "$tmp/$sim/libeveyofflineaudio.a"
fi

fw="$out/EveyOfflineAudioGo.xcframework"
rm -rf "$fw"
mkdir -p "$fw"
cp -r "$tmp/ios-arm64" "$fw/ios-arm64"
cp -r "$tmp/$sim" "$fw/$sim"
rm -f "$fw"/*/*.h
cat > "$fw/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>AvailableLibraries</key>
  <array>
    <dict>
      <key>LibraryIdentifier</key><string>ios-arm64</string>
      <key>LibraryPath</key><string>libeveyofflineaudio.a</string>
      <key>SupportedArchitectures</key><array><string>arm64</string></array>
      <key>SupportedPlatform</key><string>ios</string>
    </dict>
    <dict>
      <key>LibraryIdentifier</key><string>$sim</string>
      <key>LibraryPath</key><string>libeveyofflineaudio.a</string>
      <key>SupportedArchitectures</key><array>$simarchs</array>
      <key>SupportedPlatform</key><string>ios</string>
      <key>SupportedPlatformVariant</key><string>simulator</string>
    </dict>
  </array>
  <key>CFBundlePackageType</key><string>XFWK</string>
  <key>XCFrameworkFormatVersion</key><string>1.0</string>
</dict>
</plist>
EOF
echo "refreshed: $fw ($sim + ios-arm64)"
