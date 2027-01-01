#!/bin/bash
# Builds the installers, with Kiwix's reader inside, into dist/.
#
#   packaging/build.sh linux      .deb and .tar.gz for PCs and Raspberry Pi
#   packaging/build.sh windows    setup program (needs NSIS; run on Windows)
#   packaging/build.sh macos      disk image for this Mac's chip (run on a Mac)
#
# VERSION sets the version number. Without it the build is a test build, which
# calls itself "dev" and does not look for newer releases.
set -euo pipefail
cd "$(dirname "$0")/.."
VERSION=${VERSION:-0.0.0}
shown=$VERSION # package formats need a number, but the program need not
[ "$VERSION" != 0.0.0 ] || shown=dev
READER=4.0.0
cache=${READER_CACHE:-dist/cache}
work=dist/work
rm -rf "$work"
mkdir -p "$cache" "$work" dist

sha256() { if command -v sha256sum >/dev/null; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d' ' -f1; }

# fetch FILE: download from Kiwix and check against the checksum saved here.
fetch() {
	local want
	want=$(awk -v f="$1" '$2 == f { print $1 }' packaging/reader.sha256)
	[ -n "$want" ] || { echo "no checksum for $1"; exit 1; }
	if [ ! -f "$cache/$1" ] || [ "$(sha256 "$cache/$1")" != "$want" ]; then
		curl -fsSL --retry 3 -o "$cache/$1" "https://download.kiwix.org/release/kiwix-tools/$1"
	fi
	[ "$(sha256 "$cache/$1")" = "$want" ] || { echo "wrong checksum: $1"; exit 1; }
}

# reader PLATFORM: unpack it and print the folder holding kiwix-serve.
reader() {
	local name=kiwix-tools_$1-$READER
	mkdir -p "$work/reader"
	if [[ $1 == win-* ]]; then
		fetch "$name.zip"
		if command -v unzip >/dev/null; then unzip -oq "$cache/$name.zip" -d "$work/reader"
		else 7z x -y -o"$work/reader" "$cache/$name.zip" >/dev/null; fi
	else
		fetch "$name.tar.gz"
		tar xzf "$cache/$name.tar.gz" -C "$work/reader"
	fi
	# The Windows zip has its files at the top level or in one folder.
	dirname "$(find "$work/reader" -name 'kiwix-serve*' -path "*$1*" -o -name 'kiwix-serve.exe' | head -n 1)"
}

# licences DIR: what must travel with the reader.
licences() {
	fetch "kiwix-tools-$READER.tar.xz"
	tar xJf "$cache/kiwix-tools-$READER.tar.xz" -C "$work" "kiwix-tools-$READER/COPYING"
	cp "$work/kiwix-tools-$READER/COPYING" "$1/KIWIX-LICENSE.txt"
	cp packaging/NOTICE.txt LICENSE "$1/"
}

# program GOOS GOARCH OUTPUT
program() {
	CGO_ENABLED=0 GOOS=$1 GOARCH=$2 GOARM=6 go build -trimpath -ldflags "-s -w -X main.version=$shown" -o "$3" .
}

case ${1:-} in
linux)
	# Debian architecture, Go architecture, Kiwix platform
	for t in "amd64 amd64 linux-x86_64" "arm64 arm64 linux-aarch64" "armhf arm linux-armv6"; do
		read -r deb goarch platform <<<"$t"
		from=$(reader "$platform")
		root=$work/deb-$deb
		mkdir -p "$root/DEBIAN" "$root/usr/bin" "$root/usr/lib/readyshelf" "$root/usr/lib/systemd/system" \
			"$root/usr/share/applications" "$root/usr/share/doc/readyshelf" \
			"$root/usr/share/icons/hicolor/scalable/apps"
		program linux "$goarch" "$root/usr/bin/readyshelf"
		cp "$from/kiwix-serve" "$root/usr/lib/readyshelf/"
		cp packaging/readyshelf.service "$root/usr/lib/systemd/system/readyshelf@.service"
		cp packaging/readyshelf.desktop "$root/usr/share/applications/"
		cp web/icon.svg "$root/usr/share/icons/hicolor/scalable/apps/readyshelf.svg"
		licences "$root/usr/share/doc/readyshelf"
		chmod -R u=rwX,go=rX "$root"
		cat >"$root/DEBIAN/control" <<-END
			Package: readyshelf
			Version: $VERSION
			Architecture: $deb
			Maintainer: ReadyShelf <noreply@github.com>
			Section: web
			Priority: optional
			Homepage: https://github.com/zamays/readyshelf
			Description: Wikipedia and emergency references that work offline
			 Includes the Kiwix reader, so nothing else needs installing.
		END
		dpkg-deb --root-owner-group -Zxz --build "$root" "dist/readyshelf_${VERSION}_$deb.deb"

		# The same files for Linux systems that do not use .deb.
		dir=readyshelf-$VERSION-linux-$deb
		mkdir -p "$work/$dir"
		cp "$root/usr/bin/readyshelf" "$from/kiwix-serve" "$work/$dir/"
		licences "$work/$dir"
		tar czf "dist/$dir.tar.gz" -C "$work" "$dir"
	done
	;;
windows)
	from=$(reader win-x86_64)
	app=$work/app
	mkdir -p "$app"
	program windows amd64 "$app/readyshelf.exe"
	cp "$from/kiwix-serve.exe" "$from"/*.dll "$app/"
	# The reader needs Microsoft's C++ runtime, which not every PC has.
	# Microsoft allows these files to be shipped beside a program.
	crt=$(ls -d "/c/Program Files/Microsoft Visual Studio"/*/*/VC/Redist/MSVC/*/x64/Microsoft.VC*.CRT | tail -n 1)
	for dll in msvcp140.dll vcruntime140.dll vcruntime140_1.dll; do cp "$crt/$dll" "$app/"; done
	licences "$app"
	cp packaging/readyshelf.ico "$app/"
	makensis=$(command -v makensis || echo "/c/Program Files (x86)/NSIS/makensis.exe")
	# MSYS would rewrite NSIS's /D options as file paths.
	MSYS_NO_PATHCONV=1 "$makensis" /V2 "/DVERSION=$VERSION" "/DAPP=$(cygpath -w "$PWD/$app")" \
		"/DOUT=$(cygpath -w "$PWD/dist/readyshelf-$VERSION-windows-setup.exe")" "$(cygpath -w "$PWD/packaging/windows.nsi")"
	;;
macos)
	case $(uname -m) in
	arm64) goarch=arm64 platform=macos-arm64 chip=apple ;;
	*) goarch=amd64 platform=macos-x86_64 chip=intel ;;
	esac
	from=$(reader "$platform")
	bundle=$work/image/ReadyShelf.app/Contents
	mkdir -p "$bundle/MacOS" "$bundle/Resources"
	program darwin "$goarch" "$bundle/MacOS/ReadyShelf"
	cp "$from/kiwix-serve" "$bundle/MacOS/"
	licences "$bundle/Resources"
	cp packaging/readyshelf.icns "$bundle/Resources/"
	sed "s/@VERSION@/$VERSION/" packaging/Info.plist >"$bundle/Info.plist"
	# The menu bar icon is an app of its own inside. clang comes with Xcode's
	# command line tools.
	menu=$bundle/Helpers/ReadyShelfMenu.app/Contents
	mkdir -p "$menu/MacOS" "$menu/Resources"
	clang -fobjc-arc -Os -Wall -Werror -mmacosx-version-min=11.0 -framework Cocoa \
		-o "$menu/MacOS/ReadyShelfMenu" packaging/menubar.m
	strip "$menu/MacOS/ReadyShelfMenu"
	cp packaging/readyshelf.icns "$menu/Resources/"
	sed "s/@VERSION@/$VERSION/" packaging/Menu-Info.plist >"$menu/Info.plist"
	# Signed "ad hoc": this is not a Developer ID, so macOS still warns.
	codesign --force --deep --sign - "$work/image/ReadyShelf.app"
	ln -s /Applications "$work/image/Applications"
	hdiutil create -quiet -ov -volname ReadyShelf -srcfolder "$work/image" -format UDZO "dist/readyshelf-$VERSION-mac-$chip.dmg"
	;;
*)
	echo "usage: $0 linux|windows|macos"
	exit 1
	;;
esac
rm -rf "$work"
ls -l dist
