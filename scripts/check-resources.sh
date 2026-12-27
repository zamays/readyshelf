#!/usr/bin/env bash
# Release check: every suggested resource, and the world map, is still in the
# Kiwix catalog, publishes a checksum, and can be downloaded. Reads only the
# first four bytes of each file.
set -euo pipefail
cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
curl -fsSL --retry 3 -o "$work/catalog" "https://opds.library.kiwix.org/catalog/v2/entries?count=-1"
# Name and edition of each suggestion, from resources.go.
{ grep -oE '\{"[^"]+", "[^"]*", ' resources.go | cut -d'"' -f2,4 | tr '"' ' '; echo maps_en_all; } >"$work/want"
failed=0
while read -r name edition; do
	key=$name${edition:+_$edition}
	url=$(grep -oE "https://[^\"]*/${key}_[0-9]{4}-[0-9]{2}[a-z]?\.zim(\.meta4)?\"" "$work/catalog" | tr -d '"' | sed 's/\.meta4$//' | sort | tail -n 1 || true)
	[ -z "$url" ] || url=$url.meta4
	if [ -z "$url" ]; then echo "MISSING   $key"; failed=1; continue; fi
	meta=$(curl -fsSL --retry 3 "$url" || true)
	grep -q 'type="sha-256"' <<<"$meta" || { echo "NO SHA256 $key"; failed=1; continue; }
	got=$(curl -fsSL --retry 3 --max-time 60 -r 0-3 "${url%.meta4}" | head -c 3 || true)
	[ "$got" = ZIM ] || { echo "NO FILE   $key"; failed=1; continue; }
	file=${url##*/}
	echo "ok        ${file%.meta4}"
done <"$work/want"
exit $failed
