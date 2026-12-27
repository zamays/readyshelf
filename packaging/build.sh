#!/bin/sh
# Builds test copies for every supported system into dist/. Needs Go and zip.
set -eu
cd "$(dirname "$0")/.."
rm -rf dist
build() { # label, GOOS, GOARCH, program name
	mkdir -p "dist/readyshelf-$1"
	CGO_ENABLED=0 GOOS=$2 GOARCH=$3 GOARM=6 go build -trimpath -ldflags "-s -w" -o "dist/readyshelf-$1/$4" .
	cp LICENSE packaging/TRY-ME.txt "dist/readyshelf-$1/"
	(cd dist && zip -qr "readyshelf-$1.zip" "readyshelf-$1" && rm -r "readyshelf-$1")
}
build windows windows amd64 readyshelf.exe
build mac-apple darwin arm64 readyshelf
build mac-intel darwin amd64 readyshelf
build linux linux amd64 readyshelf
build raspberry-pi-64bit linux arm64 readyshelf
build raspberry-pi-32bit linux arm readyshelf
