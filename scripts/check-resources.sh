#!/usr/bin/env bash
# Release check: every suggested resource, and the world map, is still in the
# Kiwix catalog, publishes a checksum, and can be downloaded. Reads only the
# first four bytes of each of those. PDF guides are downloaded whole.
set -euo pipefail
cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
curl -fsSL --retry 3 -o "$work/catalog" "https://opds.library.kiwix.org/catalog/v2/entries?count=-1"
# Name and edition of each suggestion, from resources.go.
{ grep -oE '\{"[^"]+", "[^"]*", ' resources.go | cut -d'"' -f2,4 | tr '"' ' ' | grep -v '^guide-'; echo maps_en_all; } >"$work/want"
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
# Guides have no published checksum, so compare each with the pinned one.
if command -v sha256sum >/dev/null; then sum=sha256sum; else sum="shasum -a 256"; fi
paste -d' ' <(sed -n 's/^[[:space:]]*URL: *"\(.*\)",$/\1/p' guides.go) \
	<(sed -n 's/^[[:space:]]*SHA256: *"\(.*\)",$/\1/p' guides.go) >"$work/guides"
while read -r url want; do
	# A publisher's server can be slow, so carry on where a try left off.
	rm -f "$work/pdf"
	got=""
	for _ in 1 2 3 4 5; do
		if curl -fsSL -C - --max-time 600 -A readyshelf -o "$work/pdf" "$url"; then
			got=$($sum "$work/pdf" | cut -d' ' -f1)
			break
		fi
		sleep 5
	done
	if [ "$got" = "$want" ]; then echo "ok        ${url##*/}"
	elif [ -z "$got" ]; then echo "NO FILE   $url"; failed=1
	else echo "CHANGED   $url"; failed=1; fi
done <"$work/guides"
exit $failed
