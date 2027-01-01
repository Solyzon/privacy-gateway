#!/bin/bash
# Compile le lecteur d'images universel que la passerelle embarque, et l'empreinte de ses sources, sur un Mac.
set -euo pipefail

cd "$(dirname "$0")"
work=$(mktemp -d)
trap 'rm -r "$work"' EXIT
for arch in arm64 x86_64; do
	swiftc -O -parse-as-library -target "$arch-apple-macos14" -file-prefix-map "$PWD=." ./Reader.swift -o "$work/$arch" &
done
wait
lipo -create "$work/arm64" "$work/x86_64" -output "$work/reader"
strip -S "$work/reader"
codesign --force --sign - --identifier com.solyzon.privacy-gateway.reader "$work/reader"
gzip -9nc "$work/reader" > reader-darwin-universal.gz
LC_ALL=C shasum -a 256 build.sh Reader.swift reader-darwin-universal.gz > sources.sha256
echo "compilé   reader-darwin-universal.gz ($(lipo -archs "$work/reader"), $(stat -f %z reader-darwin-universal.gz) octets)"
