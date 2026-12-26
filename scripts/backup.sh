#!/bin/sh
# Usage: scripts/backup.sh [directory]. Run it from the folder with compose.yaml while the site is up.
# Every snapshot is complete. Files that have not changed are hard links, so they take no extra space.
set -eu
umask 077
export LC_ALL=C

mkdir -p "${1:-backups}"
dir=$(cd "${1:-backups}" && pwd)
keep=${KEEP:-14}
name=$(date -u +%Y%m%dT%H%M%SZ)
new="$dir/.$name.part"
trap 'rm -rf "$new"' EXIT
trap 'exit 1' HUP INT TERM

snapshots() { find "$dir" -mindepth 1 -maxdepth 1 -type d -name '2*Z' | sort; }
in_app() { docker compose exec -T app "$@"; }
stored() { (cd "$new/data" && find . -type f | sort); }

mkdir "$new"
previous=$(snapshots | tail -n 1)
if [ -n "$previous" ]; then
	cp -pRl "$previous/data" "$new/data"
else
	mkdir "$new/data"
fi

# The database goes first, so a post that arrives during the backup cannot lack its files.
docker compose exec -T db pg_dump -U chan -Fc chan > "$new/db.dump"

# The site may delete a file while it is being copied, hence the second and third try.
complete=
for _ in 1 2 3; do
	in_app sh -c 'cd /data && find . -type f ! -path "./tmp/*"' < /dev/null > "$new/list"
	sort -o "$new/list" "$new/list"
	stored > "$new/have"
	comm -13 "$new/list" "$new/have" | while read -r f; do rm "$new/data/$f"; done
	comm -23 "$new/list" "$new/have" > "$new/want"
	if [ ! -s "$new/want" ]; then
		complete=yes
		break
	fi
	in_app tar -C /data -cf - -T /dev/stdin < "$new/want" | tar -C "$new/data" -xf - || true
	if stored | cmp -s - "$new/list"; then
		complete=yes
		break
	fi
done
if [ -z "$complete" ]; then
	echo "backup: could not copy all files" >&2
	exit 1
fi
rm -f "$new/list" "$new/have" "$new/want"
mv "$new" "$dir/$name"

snapshots | sort -r | tail -n "+$((keep + 1))" | while read -r old; do rm -rf "$old"; done
echo "$dir/$name"
