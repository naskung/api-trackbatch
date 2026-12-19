#!/usr/bin/env bash
set -euo pipefail
host="${1:?usage: deploy/first-setup.sh root@SERVER_IP DOMAIN}"
domain="${2:?usage: deploy/first-setup.sh root@SERVER_IP DOMAIN}"
here="$(cd "$(dirname "$0")" && pwd)"
ssh "$host" 'install -d -m 755 /opt/trackbatch/setup'
rsync -a "$here/setup-server.sh" "$here/Caddyfile" "$here/trackbatch.service" "$here/trackbatch-backup.service" "$here/trackbatch-backup.timer" "$host:/opt/trackbatch/setup/"
ssh "$host" "bash /opt/trackbatch/setup/setup-server.sh '$domain'"
