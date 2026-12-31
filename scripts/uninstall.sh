#!/bin/bash
# Removes ReadyShelf from a Mac or Linux computer, and, if you ask, what it
# downloaded. On Windows, use Settings > Apps instead.
#
#   scripts/uninstall.sh              ask before removing anything
#   scripts/uninstall.sh --keep-data  remove the program only
#   scripts/uninstall.sh --data       remove the program and the downloads
#   scripts/uninstall.sh --dir PATH   library folder, if you used --dir
#   scripts/uninstall.sh --dry-run    say what would happen, and do nothing
#   scripts/uninstall.sh --yes        do not ask (keeps downloads without --data)
#
# Only files that ReadyShelf made are deleted, so other things in a library
# folder stay. So do your own manuals, and the household plan, which you may
# have filled in.
set -euo pipefail

usage() { sed -n '2,/^set /s/^# \{0,1\}//p' "$0"; }
die() { echo "uninstall: $*" >&2; exit 1; }

data="" yes="" dry="" dir=""
while [ $# -gt 0 ]; do
	case $1 in
	--data) data=yes ;;
	--keep-data) data=no ;;
	--dir) [ $# -gt 1 ] || die "--dir needs a folder"; dir=$2; shift ;;
	--yes | -y) yes=yes ;;
	--dry-run) dry=yes ;;
	--help | -h) usage; exit 0 ;;
	*) die "unknown option $1 (see --help)" ;;
	esac
	shift
done

# For testing: look for the installed program under this folder instead of /,
# and leave running programs, services and packages alone.
root=${UNINSTALL_ROOT:-}
os=$(uname -s)
case $os in
Darwin | Linux) ;;
*) die "this script is for Mac and Linux; on Windows use Settings > Apps" ;;
esac
# Under sudo, the home folder would be the wrong one.
[ "$(id -u)" != 0 ] || [ -z "${SUDO_USER:-}" ] || die "run without sudo; it asks for your password if needed"

run() {
	if [ -n "$dry" ]; then echo "  would run: $*"; else "$@"; fi
}
admin() {
	if [ "$(id -u)" = 0 ]; then run "$@"; else run sudo "$@"; fi
}

# ask QUESTION: only a typed yes counts.
ask() {
	local answer=""
	read -r -p "$1 [y/N] " answer || true
	case $answer in [Yy]*) return 0 ;; *) return 1 ;; esac
}

# The library folder: as given, or as the Linux service was told, or the usual.
override=$root/etc/systemd/system
if [ -z "$dir" ]; then
	dir=${READYSHELF_DIR:-}
	if [ -z "$dir" ] && [ "$os" = Linux ]; then
		dir=$(cat "$override"/readyshelf@*.service.d/*.conf 2>/dev/null |
			sed -n 's/^Environment="\{0,1\}READYSHELF_DIR=\([^"]*\)"\{0,1\}$/\1/p' | tail -n 1)
	fi
	dir=${dir:-$HOME/ReadyShelf}
fi
dir=${dir%/}
[ -n "$dir" ] || die "the library folder cannot be /"

# The program.
apps=""
package=""
if [ "$os" = Darwin ]; then
	for app in "$root/Applications/ReadyShelf.app" "$HOME/Applications/ReadyShelf.app"; do
		[ ! -d "$app" ] || apps+="$app"$'\n'
		# Kept beside it by "Update now": the version before, and a download.
		for kept in "${app%/*}"/.ReadyShelf-{previous,previous-old,update,update-swap}; do
			[ ! -d "$kept" ] || apps+="$kept"$'\n'
		done
	done
elif [ -z "$root" ] && command -v dpkg-query >/dev/null &&
	dpkg-query -W -f='${Status}' readyshelf 2>/dev/null | grep -q 'install ok installed'; then
	package=yes
fi

# ReadyShelf's own records say what it downloaded, and where. They are JSON
# written one item to a line, so sed can read them.
json=$dir/library.json
unquote() { sed -e 's/\\u0026/\&/g' -e 's/\\u003c/</g' -e 's/\\u003e/>/g' -e 's/\\"/"/g' -e 's/\\\\/\\/g'; }

folders() {
	echo "$dir"
	[ -f "$json" ] || return 0
	sed -n '/^  "folders": {/,/^  }/s/^    "[0-9a-f]\{16\}": "\(.*\)",\{0,1\}$/\1/p' "$json" | unquote
}

names() {
	echo digital-disruption-checklist.pdf
	[ -f "$json" ] || return 0
	sed -nE 's/^ *"file": "([^"/]*\.(zim|pdf))",?$/\1/p' "$json"
	# Old versions still waiting to be deleted.
	sed -nE '/^  "obsolete": \[/,/^  \]/s/^    "([^"]*\.(zim|pdf))",?$/\1/p' "$json" | sed 's|.*/||'
}

downloads() {
	local folder name part
	# The radio guide is a copy of a built-in page, saved only in the library.
	[ ! -f "$dir/radio-guide.html" ] || echo "$dir/radio-guide.html"
	folders | while IFS= read -r folder; do
		[ -d "$folder" ] || continue
		names | sort -u | while IFS= read -r name; do
			[ ! -f "$folder/$name" ] || echo "$folder/$name"
		done
		# Unfinished downloads.
		for part in "$folder"/*_[0-9][0-9][0-9][0-9]-[0-9][0-9]*.zim.part \
			"$folder"/guide-*.pdf.part; do
			[ ! -f "$part" ] || echo "$part"
		done
	done
}

found=$(downloads)
echo "ReadyShelf program:"
if [ -n "$apps" ]; then printf '%s' "$apps" | sed 's/^/  /'
elif [ -n "$package" ]; then echo "  the readyshelf package"
else echo "  not found (if you unpacked a .tar.gz, delete that folder yourself)"; fi
echo "Downloads:"
if [ -n "$found" ]; then
	printf '%s\n' "$found" | while IFS= read -r file; do
		echo "  $(du -h "$file" | cut -f1 | tr -d ' ')  $file"
	done
else
	echo "  none found in $dir"
fi
folders | while IFS= read -r folder; do
	[ -d "$folder" ] || [ "$folder" = "$dir" ] ||
		echo "  Not connected, so anything there stays: $folder"
done

if [ -z "$yes" ] && [ -z "$dry" ]; then
	ask "Remove ReadyShelf?" || { echo "Nothing was removed."; exit 0; }
	if [ -z "$data" ] && [ -d "$dir" ]; then
		if ask "Also permanently delete the downloads and ReadyShelf's records?"; then data=yes; fi
	fi
fi

# Close it, and the reader it started.
running() {
	if [ "$os" = Darwin ]; then
		pgrep -f '/ReadyShelf\.app/Contents/MacOS/' || true
	else
		pgrep -x readyshelf || true
		pgrep -f '^/usr/lib/readyshelf/kiwix-serve' || true
	fi
}
if [ -z "$root" ]; then
	if [ "$os" = Linux ] && command -v systemctl >/dev/null; then
		for link in "$override"/multi-user.target.wants/readyshelf@?*.service; do
			[ ! -L "$link" ] || admin systemctl disable --now "${link##*/}"
		done
	fi
	pids=$(running)
	if [ -n "$pids" ]; then
		echo "Closing ReadyShelf"
		run kill $pids || true
		if [ -z "$dry" ]; then
			for _ in 1 2 3 4 5 6 7 8 9 10; do
				[ -n "$(running)" ] || break
				sleep 1
			done
			[ -z "$(running)" ] || die "ReadyShelf is still running; close it and try again"
		fi
	fi
fi

printf '%s' "$apps" | while IFS= read -r app; do
	run rm -rf "$app"
done
if [ -n "$package" ]; then admin apt-get remove -y readyshelf; fi
for extra in "$override"/readyshelf@*.service.d; do
	[ ! -d "$extra" ] || admin rm -rf "$extra"
done

# remove_if_empty FOLDER: a Mac's .DS_Store does not count as contents.
remove_if_empty() {
	[ -d "$1" ] || return 0
	[ "$(ls -A "$1")" != .DS_Store ] || rm -f "$1/.DS_Store"
	rmdir "$1" 2>/dev/null || true
}

if [ "$data" = yes ]; then
	# Read the list of folders before deleting the record of them.
	list=$(folders)
	if [ -n "$found" ]; then
		printf '%s\n' "$found" | while IFS= read -r file; do
			run rm -f "$file"
		done
	fi
	printf '%s\n' "$list" | while IFS= read -r folder; do
		[ -d "$folder" ] || continue
		# Keep the folder's own list if it still describes files that stay.
		if [ -z "$(find "$folder" -maxdepth 1 \( -name '*.zim' -o -name 'guide-*.pdf' \) 2>/dev/null)" ] || [ -n "$dry" ]; then
			run rm -f "$folder/readyshelf-folder.json" "$folder/readyshelf-folder.json.tmp"
		fi
		[ "$folder" != "$dir" ] || run rm -f "$dir/library.json" "$dir/library.json.tmp" "$dir/admin.json" "$dir/.lock" \
			"$dir/settings.json" "$dir/settings.json.tmp" "$dir/update.json" "$dir/previous.json"
		# A Linux package downloaded by ReadyShelf.
		[ "$folder" != "$dir" ] || [ ! -d "$dir/updates" ] || run rm -rf "$dir/updates"
		if [ "$folder" = "$dir" ] && [ -d "$dir/search-index" ]; then
			# The text ReadyShelf read for searching: folders named by 16 letters and numbers.
			find "$dir/search-index" -mindepth 1 -maxdepth 1 -type d | grep -E '/[0-9a-f]{16}$' | while IFS= read -r part; do
				run rm -rf "$part"
			done
			run rm -f "$dir/search-index/.lock"
			[ -n "$dry" ] || remove_if_empty "$dir/search-index"
		fi
		[ -n "$dry" ] || [ "$folder" != "$dir" ] || remove_if_empty "$dir/manuals"
		[ -n "$dry" ] || remove_if_empty "$folder"
	done
	if [ -z "$dry" ] && [ -f "$dir/household-plan.html" ]; then
		echo "Kept your household plan: $dir/household-plan.html"
	fi
	if [ -z "$dry" ] && [ -d "$dir/manuals" ]; then
		echo "Kept your manuals: $dir/manuals"
	fi
elif [ -d "$dir" ]; then
	echo "Kept your downloads in $dir"
fi

if [ -n "$dry" ]; then echo "Nothing was changed."; else echo "ReadyShelf has been removed."; fi
