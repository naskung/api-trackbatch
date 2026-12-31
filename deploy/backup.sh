#!/usr/bin/env bash
set -euo pipefail
db="${1:-/opt/trackbatch/data/trackbatch.db}"
dest="${2:-/var/backups/trackbatch}"
[ -f "$db" ] || exit 0
file="$dest/trackbatch-$(date +%Y%m%d-%H%M).db"
trap 'rm -f "$file" "$file-wal" "$file-shm"' EXIT
sqlite3 "$db" ".backup '$file'"
if [ "$(sqlite3 "$file" "SELECT COUNT(*) FROM pragma_table_info('member_sessions') WHERE name = 'picture'")" = 1 ]; then
	sqlite3 "$file" "UPDATE member_sessions SET name = '', picture_key = '', picture_type = '', picture = NULL; VACUUM;"
fi
gzip -f "$file"
find "$dest" -name 'trackbatch-*.db.gz' -mtime +30 -delete
