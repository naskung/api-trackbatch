#!/usr/bin/env bash
set -euo pipefail
host="${1:?usage: deploy/pull-backups.sh root@SERVER_IP [LOCAL_DIR]}"
dest="${2:-$HOME/trackbatch-backups}"
mkdir -p "$dest"
chmod 700 "$dest"
rsync -az "$host:/var/backups/trackbatch/" "$dest/"
ls -lt "$dest" | head -5
