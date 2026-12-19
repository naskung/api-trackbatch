#!/usr/bin/env bash
set -euo pipefail
dest=/var/backups/trackbatch
db=/opt/trackbatch/data/trackbatch.db
[ -f "$db" ] || exit 0
file="$dest/trackbatch-$(date +%Y%m%d-%H%M).db"
sqlite3 "$db" ".backup '$file'"
gzip -f "$file"
find "$dest" -name 'trackbatch-*.db.gz' -mtime +30 -delete
