#!/usr/bin/env bash
# Live end-to-end test with the real Kiwix reader and a tiny real Wikipedia
# (Cree, about 0.2 MB). Usage: scripts/smoke.sh PLATFORM, for example
# linux-x86_64, linux-aarch64, macos-arm64, macos-x86_64 or win-x86_64.
set -euo pipefail
platform=$1
reader=4.0.0
root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
port=8123
export no_proxy=localhost,127.0.0.1 NO_PROXY=localhost,127.0.0.1
step() { printf '\n== %s\n' "$*"; }
fail() { echo "FAILED: $*"; exit 1; }

step "build and unpack reader $reader for $platform"
exe=readyshelf; ext=tar.gz
case $platform in win-*) exe=readyshelf.exe; ext=zip ;; esac
(cd "$root" && go build -o "$work/$exe" .)
curl -fsSL --retry 3 -o "$work/reader.$ext" \
	"https://download.kiwix.org/release/kiwix-tools/kiwix-tools_$platform-$reader.$ext"
if [ $ext != zip ]; then
	tar xzf "$work/reader.tar.gz" -C "$work"
elif command -v unzip >/dev/null; then
	unzip -q "$work/reader.zip" -d "$work"
else # Git Bash on Windows may have only 7-Zip
	7z x -y -o"$work" "$work/reader.zip" >/dev/null
fi
rs="$work/$exe"

stop() {
	[ -n "${pid:-}" ] && kill "$pid" 2>/dev/null || true
	# The reader can outlive a ReadyShelf that was killed, so stop it too.
	case $platform in
	win-*) taskkill //F //IM kiwix-serve.exe >/dev/null 2>&1 || true ;;
	*) pkill -f "$work/kiwix-tools" 2>/dev/null || true ;;
	esac
	pid=
	sleep 1
	return 0
}
trap stop EXIT

# open DIR LOG [VAR=VALUE...]: start ReadyShelf and wait until it serves.
open() {
	local dir=$1 log=$2; shift 2
	env "$@" "$rs" --dir "$dir" --port $port --no-browser </dev/null >"$log" 2>&1 &
	pid=$!
	for _ in $(seq 60); do
		curl -fs -o /dev/null "http://localhost:$port/" && return 0
		sleep 1
	done
	cat "$log"; fail "the library did not open"
}

step "install, verify, household plan"
lib="$work/lib"
"$rs" --dir "$lib" install cr
"$rs" --dir "$lib" verify | tee "$work/verify.txt"
grep -q "All files are intact" "$work/verify.txt" || fail verify
"$rs" --dir "$lib" plan
"$rs" --dir "$lib" checklist --save || echo "note: the government site did not answer"

step "open with the internet unavailable"
open "$lib" "$work/offline.log" HTTPS_PROXY=http://127.0.0.1:9 HTTP_PROXY=http://127.0.0.1:9
curl -fsSL -o "$work/page.html" "http://localhost:$port/content/wikipedia_cr_all_nopic"
[ "$(wc -c <"$work/page.html")" -gt 1000 ] || fail "the article page is empty"
sleep 3
cat "$work/offline.log"
grep -q "still works offline" "$work/offline.log" || fail "no offline message"
stop

step "damaged file is found and repaired after a yes"
file=$(ls "$lib"/*.zim)
echo rot >"$file"
printf 'y\n' | "$rs" --dir "$lib" verify
"$rs" --dir "$lib" verify | grep -q "All files are intact" || fail repair

step "update from an older real version"
older=$(curl -fsSL --retry 3 https://dumps.wikimedia.org/kiwix/zim/wikipedia/ |
	grep -oE 'wikipedia_cr_all_nopic_[0-9]{4}-[0-9]{2}\.zim' | sort -u | head -n 1 || true)
current=$(basename "$file")
if [ -n "$older" ] && [ "$older" != "$current" ]; then
	up="$work/update"
	mkdir -p "$up"
	curl -fsSL --retry 3 -o "$up/$older" "https://dumps.wikimedia.org/kiwix/zim/wikipedia/$older"
	version=${older%.zim}; version=${version##*_}
	printf '{"books":[{"name":"wikipedia_cr_all","edition":"nopic","version":"%s","file":"%s","size":1}]}' \
		"$version" "$older" >"$up/library.json"
	"$rs" --dir "$up" update
	[ -f "$up/$current" ] && [ ! -f "$up/$older" ] || fail "update did not replace $older"
else
	echo "note: no older version is published right now; skipped"
fi

step "remove"
"$rs" --dir "$lib" remove cr
[ -z "$(ls "$lib"/*.zim 2>/dev/null)" ] || fail "file still there"

step "PASSED on $platform"
