#!/bin/bash
# Remakes the icon files from web/icon.svg. Run on a Mac after changing the
# drawing, and commit the results: the installers use them as they are.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# png FILE SIZE [VIEWBOX [CORNER]]
png() {
	sed -e "1s/width=\"128\" height=\"128\" viewBox=\"[^\"]*\"/width=\"$2\" height=\"$2\" viewBox=\"${3:-0 0 128 128}\"/" \
		-e "s/rx=\"28\"/rx=\"${4:-28}\"/" web/icon.svg >"$tmp/in.svg"
	sips -s format png "$tmp/in.svg" --out "$1" >/dev/null
}

# macOS icons keep a clear margin around the tile.
set=$tmp/readyshelf.iconset
mkdir "$set"
for size in 16 32 128 256 512; do
	png "$set/icon_${size}x$size.png" $size "-15.5 -15.5 159 159"
	png "$set/icon_${size}x$size@2x.png" $((size * 2)) "-15.5 -15.5 159 159"
done
iconutil -c icns -o packaging/readyshelf.icns "$set"

# Windows: PNG pictures inside one .ico file.
for size in 16 24 32 48 64 256; do png "$tmp/$size.png" $size; done
python3 - "$tmp" packaging/readyshelf.ico <<'END'
import struct, sys
sizes = [16, 24, 32, 48, 64, 256]
data = [open(f"{sys.argv[1]}/{s}.png", "rb").read() for s in sizes]
offset = 6 + 16 * len(sizes)
head = struct.pack("<HHH", 0, 1, len(sizes))
for size, png in zip(sizes, data):
    head += struct.pack("<BBBBHHII", size % 256, size % 256, 0, 0, 1, 32, len(png), offset)
    offset += len(png)
open(sys.argv[2], "wb").write(head + b"".join(data))
END

# Phones round the corners themselves, so this one has square ones.
png web/apple-touch-icon.png 180 "0 0 128 128" 0
