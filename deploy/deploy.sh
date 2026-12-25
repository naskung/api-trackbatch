#!/usr/bin/env bash
set -euo pipefail
host="${1:?usage: deploy/deploy.sh root@SERVER_IP [env]}"
mode="${2:-all}"
api="$(cd "$(dirname "$0")/.." && pwd)"
app="$(cd "$api/../trackbatch" && pwd)"
envfile="$api/.env.production"
[ -f "$envfile" ] || { echo "missing $envfile" >&2; exit 1; }

if [ "$mode" != env ]; then
	version="${SITE_VERSION:-$(TZ=Asia/Bangkok date +%Y.%m.%d-%H%M)}"
	[[ "$version" =~ ^[0-9A-Za-z.-]+$ ]] || { echo "bad SITE_VERSION" >&2; exit 1; }
	echo "version $version"
	flutter_bin="$app/.fvm/flutter_sdk/bin/flutter"
	[ -x "$flutter_bin" ] || flutter_bin=flutter
	(cd "$app" && "$flutter_bin" build web --release --base-href /track/ --no-web-resources-cdn --csp --pwa-strategy=none --dart-define=APP_VERSION="$version")
	(cd "$api" && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-X main.version=$version" -o bin/linux/server ./cmd/server)
	(cd "$api" && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o bin/linux/admin ./cmd/admin)
	rsync -az --delete "$app/build/web/" "$host:/opt/trackbatch/web/"
	rsync -az "$api/bin/linux/server" "$api/bin/linux/admin" "$api/deploy/backup.sh" "$host:/opt/trackbatch/"
	ssh "$host" 'chown -R root:root /opt/trackbatch/web /opt/trackbatch/server /opt/trackbatch/admin /opt/trackbatch/backup.sh && chmod 755 /opt/trackbatch/server /opt/trackbatch/admin /opt/trackbatch/backup.sh'
fi

ssh "$host" 'umask 027 && cat > /opt/trackbatch/.env.new && chown root:trackbatch /opt/trackbatch/.env.new && mv /opt/trackbatch/.env.new /opt/trackbatch/.env' < "$envfile"
ssh "$host" 'systemctl restart trackbatch && sleep 2 && systemctl is-active trackbatch && curl -fsS -o /dev/null -w "local health %{http_code}\n" http://127.0.0.1:8080/healthz'
