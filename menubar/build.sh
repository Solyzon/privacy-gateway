#!/bin/bash
# Compile l'app universelle de la barre des menus, son zip et l'empreinte de ses sources, sur un Mac.
set -euo pipefail

cd "$(dirname "$0")"
zip=privacy-gateway-menubar-darwin-universal.zip
name="Passerelle Solyzon.app"
version=$(sed -n 's/^var version = "\(.*\)"$/\1/p' ../cmd/privacy-gateway/main.go)
[ -n "$version" ] || { echo "version introuvable dans cmd/privacy-gateway/main.go" >&2; exit 1; }

work=$(mktemp -d)
trap 'rm -r "$work"' EXIT
app="$work/$name"
mkdir -p "$app/Contents/MacOS"
for arch in arm64 x86_64; do
	swiftc -O -parse-as-library -target "$arch-apple-macos14" -file-prefix-map "$PWD=." ./*.swift -o "$work/$arch"
done
lipo -create "$work/arm64" "$work/x86_64" -output "$app/Contents/MacOS/GatewayBar"
strip -S "$app/Contents/MacOS/GatewayBar"
cat > "$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleExecutable</key><string>GatewayBar</string>
	<key>CFBundleIdentifier</key><string>com.solyzon.gateway-bar</string>
	<key>CFBundleName</key><string>Passerelle Solyzon</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleShortVersionString</key><string>$version</string>
	<key>LSMinimumSystemVersion</key><string>14.0</string>
	<key>LSUIElement</key><true/>
	<key>NSAppTransportSecurity</key><dict><key>NSAllowsLocalNetworking</key><true/></dict>
</dict>
</plist>
PLIST
codesign --force --sign - "$app"
ditto -c -k --norsrc --noextattr --keepParent "$app" "$work/$zip"
cp "$work/$zip" "$zip"
LC_ALL=C shasum -a 256 build.sh ./*.swift | sed 's|  \./|  |' > sources.sha256
echo "compilée   $zip ($(lipo -archs "$app/Contents/MacOS/GatewayBar"))"
