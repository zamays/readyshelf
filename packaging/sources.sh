#!/bin/bash
# Collects the source code of the included reader into one file, to be
# published beside the installers as the reader's licence (GPL) requires.
#   packaging/sources.sh            build dist/readyshelf-reader-source-4.0.0.tar
#   packaging/sources.sh --pin      download and record new checksums
set -euo pipefail
cd "$(dirname "$0")/.."
list=packaging/reader-sources.txt
out=dist/readyshelf-reader-source-4.0.0
rm -rf "$out"
mkdir -p "$out"
pinned=$(mktemp)
while read -r want name url; do
	curl -fsSL --retry 5 --retry-all-errors -o "$out/$name" "$url" || { echo "could not download $url"; exit 1; }
	got=$( (sha256sum "$out/$name" 2>/dev/null || shasum -a 256 "$out/$name") | cut -d' ' -f1)
	if [ "${1:-}" != --pin ] && [ "$got" != "$want" ]; then
		echo "wrong checksum: $name"
		exit 1
	fi
	echo "$got $name $url" >>"$pinned"
done <"$list"
if [ "${1:-}" = --pin ]; then cp "$pinned" "$list"; fi
rm "$pinned"
cp packaging/NOTICE.txt "$list" "$out/"
tar cf "$out.tar" -C dist "$(basename "$out")"
rm -rf "$out"
ls -l "$out.tar"
