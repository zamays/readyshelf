#!/bin/bash
# Checks an installed ReadyShelf: it must find its own reader, download and
# serve a tiny Wikipedia, notice a second start, and close from its button.
# Usage: packaging/check.sh PATH_TO_PROGRAM
set -euo pipefail
rs=$1
dir=$(mktemp -d)
port=8137
export no_proxy=localhost,127.0.0.1 NO_PROXY=localhost,127.0.0.1
unset READYSHELF_KIWIX_SERVE
fail() { echo "FAILED: $*"; cat "$dir/log" 2>/dev/null; exit 1; }
"$rs" --version
"$rs" --dir "$dir/lib" install cr
# A display-less Linux opens no browser but still offers the Close button.
env -u DISPLAY -u WAYLAND_DISPLAY "$rs" --dir "$dir/lib" --port $port >"$dir/log" 2>&1 &
pid=$!
trap 'kill $pid 2>/dev/null || true' EXIT
curl -fsL -o "$dir/page" --retry 30 --retry-delay 1 --retry-all-errors "http://localhost:$port/content/wikipedia_cr_all_nopic" ||
	fail "the article did not open"
[ "$(wc -c <"$dir/page")" -gt 1000 ] || fail "the article is empty"
env -u DISPLAY -u WAYLAND_DISPLAY "$rs" --dir "$dir/lib" --port $port --no-browser | grep -q "already open" || fail "second start"
token=$(curl -fsS "http://localhost:$port/" | grep -oE 'name="token" value="[^"]+"' | head -n 1 | cut -d'"' -f4)
curl -fsS -o /dev/null -H "Origin: http://localhost:$port" --data-urlencode "token=$token" "http://localhost:$port/quit" || fail quit
for _ in $(seq 20); do kill -0 $pid 2>/dev/null || break; sleep 1; done
kill -0 $pid 2>/dev/null && fail "still running after Close"
echo "PASSED: $rs"
