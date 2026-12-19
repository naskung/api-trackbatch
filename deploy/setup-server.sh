#!/usr/bin/env bash
set -euo pipefail
domain="${1:?usage: setup-server.sh DOMAIN}"
src=/opt/trackbatch/setup
export DEBIAN_FRONTEND=noninteractive

apt-get update
apt-get -y upgrade
apt-get install -y debian-keyring debian-archive-keyring apt-transport-https ca-certificates curl gnupg ufw sqlite3 rsync unattended-upgrades
if [ ! -f /usr/share/keyrings/caddy-stable-archive-keyring.gpg ]; then
	curl -1sLf https://dl.cloudsmith.io/public/caddy/stable/gpg.key | gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
	curl -1sLf https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt -o /etc/apt/sources.list.d/caddy-stable.list
	chmod o+r /usr/share/keyrings/caddy-stable-archive-keyring.gpg /etc/apt/sources.list.d/caddy-stable.list
	apt-get update
fi
apt-get install -y caddy
timedatectl set-timezone Asia/Bangkok

id trackbatch >/dev/null 2>&1 || useradd --system --home-dir /opt/trackbatch --no-create-home --shell /usr/sbin/nologin trackbatch
install -d -o root -g root -m 755 /opt/trackbatch /opt/trackbatch/web
install -d -o trackbatch -g trackbatch -m 750 /opt/trackbatch/data
install -d -o trackbatch -g trackbatch -m 700 /var/backups/trackbatch

install -m 644 "$src/trackbatch.service" "$src/trackbatch-backup.service" "$src/trackbatch-backup.timer" /etc/systemd/system/
sed "s/__DOMAIN__/$domain/g" "$src/Caddyfile" > /etc/caddy/Caddyfile
caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile

printf 'PasswordAuthentication no\nKbdInteractiveAuthentication no\nPermitRootLogin prohibit-password\n' > /etc/ssh/sshd_config.d/10-trackbatch.conf
sshd -t
systemctl try-reload-or-restart ssh

ufw allow OpenSSH
ufw allow 80/tcp
ufw allow 443/tcp
ufw allow 443/udp
ufw --force enable

systemctl daemon-reload
systemctl enable trackbatch.service
systemctl enable --now trackbatch-backup.timer
systemctl reload-or-restart caddy
echo "setup done for $domain"
