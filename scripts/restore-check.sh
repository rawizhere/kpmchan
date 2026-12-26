#!/bin/sh
# Usage: scripts/restore-check.sh <snapshot>. Restores the database into a temporary container
# and checks that every file it mentions is in the snapshot and intact. The running site is not touched.
set -eu
export LC_ALL=C

snapshot=${1:?usage: scripts/restore-check.sh <snapshot>}
db=kpmchan-restore-check-$$
work=$(mktemp -d)
trap 'docker rm -fv "$db" > /dev/null 2>&1; rm -rf "$work"' EXIT
trap 'exit 1' HUP INT TERM

query() { docker exec "$db" psql -U chan -d chan -v ON_ERROR_STOP=1 -AtF ' ' -c "$1"; }

docker run -d --name "$db" -e POSTGRES_USER=chan -e POSTGRES_DB=chan -e POSTGRES_PASSWORD=check postgres:18-alpine > /dev/null
# The first start runs a private server for setup, and only the real one listens on TCP.
tries=0
until docker exec "$db" pg_isready -q -h 127.0.0.1 -U chan; do
	tries=$((tries + 1))
	[ "$tries" -lt 60 ] || { echo "restore-check: PostgreSQL did not start" >&2; exit 1; }
	sleep 1
done
docker exec -i "$db" pg_restore -U chan -d chan --exit-on-error < "$snapshot/db.dump"

query "SELECT 'media/' || left(sha256, 2) || '/' || sha256 || '.' || ext FROM files
	UNION ALL SELECT 'thumb/' || left(sha256, 2) || '/' || sha256 || '.' || thumb_ext FROM files WHERE thumb_ext <> ''" > "$work/files"
bad=0
while read -r f; do
	path="$snapshot/data/$f"
	if [ ! -s "$path" ]; then
		echo "missing: $f" >&2
		bad=$((bad + 1))
		continue
	fi
	# The name of an original is the hash of its contents.
	case $f in media/*)
		sum=$(openssl dgst -sha256 -r "$path")
		name=${f##*/}
		if [ "${sum%% *}" != "${name%%.*}" ]; then
			echo "damaged: $f" >&2
			bad=$((bad + 1))
		fi ;;
	esac
done < "$work/files"

query "SELECT 'boards ' || count(*) FROM boards UNION ALL SELECT 'threads ' || count(*) FROM threads
	UNION ALL SELECT 'posts ' || count(*) FROM posts UNION ALL SELECT 'files ' || count(*) FROM files"
if [ "$bad" -gt 0 ]; then
	echo "restore-check: $bad files are missing or damaged" >&2
	exit 1
fi
echo "restore-check: ok"
