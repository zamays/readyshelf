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
curl -fsS -o "$work/home.html" "http://localhost:$port/"
grep -q "viewer#wikipedia_cr_all_nopic" "$work/home.html" || fail "the home page does not list Wikipedia"
# One search over everything, through ReadyShelf.
curl -fsS -o "$work/raw.xml" "http://localhost:$((port + 1))/search?books.name=wikipedia_cr_all_nopic&pattern=a&format=xml"
grep -q "<opensearch:totalResults>" "$work/raw.xml" || fail "the reader's answer has changed"
curl -fsS -o "$work/all.html" "http://localhost:$port/search?q=a"
grep -q "Everything in 1 download" "$work/all.html" || { cat "$work/all.html"; fail "the search did not look inside the download"; }
if grep -q "<item>" "$work/raw.xml"; then
	link=$(grep -oE "http://localhost:$((port + 1))/viewer#wikipedia_cr_all_nopic/[^\"]+" "$work/all.html" | head -n 1)
	[ -n "$link" ] || { cat "$work/all.html"; fail "the search shows no result"; }
	curl -fsS -o /dev/null "${link/viewer#//content/}" || fail "a search result does not open: $link"
else
	fail "nothing in the test Wikipedia matches; choose another word"
fi
curl -fsS -o "$work/search.html" "http://localhost:$((port + 1))/search?books.name=wikipedia_cr_all_nopic&pattern=a"
grep -qi "result" "$work/search.html" || fail "search"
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

step "one damaged file, repaired from the web pages while the library is open"
open "$lib" "$work/web.log"
# post PATH ORIGIN FIELD...: send a form and print the status code.
post() {
	local path=$1 origin=$2; shift 2
	local args=() field
	for field in "$@"; do args+=(--data-urlencode "$field"); done
	curl -s -o /dev/null -w '%{http_code}' -H "Origin: $origin" "${args[@]}" "http://localhost:$port$path"
}
ui="http://localhost:$port"
finish() { # wait for a download or check
	for _ in $(seq 120); do
		curl -fsS "$ui/status.json" | grep -q '"running":false' && break
		sleep 1
	done
	curl -fsS "$ui/status.json"
	curl -fsS "$ui/status.json" | grep -q '"error"' && fail "not finished"
	return 0
}
article() {
	curl -fsS -o /dev/null --retry 15 --retry-delay 1 --retry-all-errors -L "$ui/content/wikipedia_cr_all_nopic" || fail "$1"
}
article "the library does not open"
token=$(curl -fsS "$ui/" | grep -oE 'name="token" value="[^"]+"' | head -n 1 | cut -d'"' -f4)
# The reader has the file open here, which on Windows blocks replacing it.
[ "$(post /repair "$ui" "token=$token" item=wikipedia_cr_all_nopic)" = 303 ] || fail "repair"
finish
article "the repaired file does not open"
stop
echo rot >"$file"
open "$lib" "$work/rot.log"
for _ in $(seq 20); do curl -fsS "$ui/" | grep -q "may be damaged" && break; sleep 1; done
curl -fsS "$ui/" | grep -q "may be damaged" || { cat "$work/rot.log"; fail "no warning about the damaged file"; }
token=$(curl -fsS "$ui/" | grep -oE 'name="token" value="[^"]+"' | head -n 1 | cut -d'"' -f4)
[ "$(post /repair "$ui" "token=$token" item=wikipedia_cr_all_nopic)" = 303 ] || fail "repair"
finish
article "the repaired file does not open"

step "remove and add again from the web pages"
curl -fsS "$ui/remove?item=wikipedia_cr_all_nopic" >"$work/remove.html"
token=$(grep -oE 'name="token" value="[^"]+"' "$work/remove.html" | head -n 1 | cut -d'"' -f4)
[ "$(post /remove "http://localhost:$((port + 1))" "token=$token" item=wikipedia_cr_all_nopic)" = 403 ] ||
	fail "downloaded content could remove an item"
[ "$(post /remove "$ui" "token=$token" item=wikipedia_cr_all_nopic)" = 303 ] || fail "remove"
[ -z "$(ls "$lib"/*.zim 2>/dev/null)" ] || fail "file still there"
[ "$(post /download "$ui" "token=$token" item=wikipedia_cr_all_nopic)" = 303 ] || fail "download"
finish
article "the new download does not open"
stop

step "remove"
"$rs" --dir "$lib" remove cr
[ -z "$(ls "$lib"/*.zim 2>/dev/null)" ] || fail "file still there"

step "PASSED on $platform"
