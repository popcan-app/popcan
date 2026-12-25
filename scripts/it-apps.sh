#!/usr/bin/env bash
# Runs the integration tests of the engine for server apps on this host: a runner of CI, after ci-podman.sh podman. It
# uses the scripts and settings of host/ as they are. Usage: scripts/it-apps.sh [pattern of tests]
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
[ "${GITHUB_ACTIONS:-}" = true ] || { echo "it-apps: only for a runner of CI: it adds a user, a fence and an engine" >&2; exit 1; }
tests="${1:-^TestITServerApps}"
work="$(mktemp -d)"
chmod 0755 "$work"

CGO_ENABLED=0 "${GO:-go}" build -o "$work/popcan" ./cmd/popcan
CGO_ENABLED=0 "${GO:-go}" test -c -o "$work/folders.test" ./internal/serverapps/folders
CGO_ENABLED=0 "${GO:-go}" test -tags it -c -o "$work/apps.test" ./internal/serverapps/run/podman
cat >"$work/Containerfile" <<'BOX'
FROM scratch
COPY popcan /usr/local/bin/popcan
ENTRYPOINT ["/usr/local/bin/popcan"]
BOX
cat >"$work/su-exec" <<'SH'
#!/bin/sh
user="$1"
shift
exec setpriv --reuid "$user" --regid "$user" --init-groups "$@"
SH

sudo apt-get install -y -qq crun passt uidmap nftables >/dev/null
sudo install -m 0755 "$work/su-exec" /usr/local/sbin/su-exec
sudo install -m 0755 host/root/usr/local/sbin/popcan-apps /usr/local/sbin/popcan-apps
sudo install -D -m 0644 host/root/etc/popcan/apps.conf /etc/popcan/apps.conf
echo "DATA=$work/data" | sudo tee /etc/conf.popcan >/dev/null
sudo groupadd --system --gid 2100 popcan-apps
sudo useradd --system --no-create-home --home-dir /var/lib/popcan-apps --shell /usr/sbin/nologin --uid 2100 --gid 2100 popcan-apps
for step in ground fence memory; do sudo popcan-apps "$step" /etc/conf.popcan; done
sudo systemd-run -q --unit=popcan-apps -p Delegate=yes /usr/local/sbin/popcan-apps engine /etc/conf.popcan
for _ in $(seq 1 30); do [ "$(sudo stat -c %a /run/popcan-apps/podman.sock 2>/dev/null)" != 660 ] || break; sleep 1; done

sudo podman build -q -t localhost/popcan-apps-it "$work"
sudo podman save --format oci-archive -o "$work/image.tar" localhost/popcan-apps-it
image="$(sudo podman image inspect -f '{{.Id}}' localhost/popcan-apps-it)"
sudo "$work/folders.test" -test.v
sudo env POPCAN_IT_APPS_IMAGE="$work/image.tar $image" "$work/apps.test" -test.v -test.timeout 20m -test.run "$tests" || {
	sudo journalctl -u popcan-apps --no-pager | tail -50
	exit 1
}
