#!/bin/bash
# Compile l'app de la barre des menus et l'installe pour ce compte. Usage : install.sh [app déjà compilée]
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
label=com.solyzon.gateway-bar
app="$HOME/Applications/Passerelle Solyzon.app"
plist="$HOME/Library/LaunchAgents/$label.plist"
domain="gui/$(id -u)"
built=${1:-}

if [ -z "$built" ]; then
	built="$here/../dist/Passerelle Solyzon.app"
	mkdir -p "$built/Contents/MacOS"
	swiftc -O -parse-as-library -target "$(uname -m)-apple-macos14" "$here/GatewayBar.swift" -o "$built/Contents/MacOS/GatewayBar"
	cat > "$built/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleExecutable</key><string>GatewayBar</string>
	<key>CFBundleIdentifier</key><string>$label</string>
	<key>CFBundleName</key><string>Passerelle Solyzon</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleShortVersionString</key><string>$(sed -n 's/^var version = "\(.*\)"$/\1/p' "$here/../cmd/privacy-gateway/main.go")</string>
	<key>LSMinimumSystemVersion</key><string>14.0</string>
	<key>LSUIElement</key><true/>
	<key>NSAppTransportSecurity</key><dict><key>NSAllowsLocalNetworking</key><true/></dict>
</dict>
</plist>
PLIST
	codesign --force --sign - "$built"
	echo "compilée   $built"
fi

if launchctl print "$domain/$label" >/dev/null 2>&1; then
	launchctl bootout "$domain/$label"
	while launchctl print "$domain/$label" >/dev/null 2>&1; do sleep 0.2; done
fi
mkdir -p "$HOME/Applications" "$HOME/Library/LaunchAgents"
ditto "$built" "$app"
cat > "$plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>$label</string>
	<key>ProgramArguments</key><array><string>$app/Contents/MacOS/GatewayBar</string></array>
	<key>RunAtLoad</key><true/>
	<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
	<key>LimitLoadToSessionType</key><string>Aqua</string>
</dict>
</plist>
PLIST
launchctl bootstrap "$domain" "$plist"
echo "installée  $app"
