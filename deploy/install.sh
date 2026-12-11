#!/usr/bin/env bash
# Installs, upgrades or removes Popcan on a Debian or Ubuntu host: sudo bash install.sh [install|uninstall [--purge]]
set -euo pipefail

IMAGE="${POPCAN_IMAGE:-ghcr.io/popcan-app/popcan:latest}"
DEVICE_IMAGE="ghcr.io/popcan-app/device:16"
DATA="${POPCAN_DATA:-/var/lib/popcan}"
LISTEN="${POPCAN_LISTEN:-:8080}"
NAME=popcan
UID_NONROOT=65532

say() { printf 'popcan: %s\n' "$*"; }
die() { printf 'popcan: %s\n' "$*" >&2; exit 1; }

[ "$(id -u)" = 0 ] || die "run as root (sudo bash install.sh)"

install_docker() {
	command -v docker >/dev/null 2>&1 && return
	command -v apt-get >/dev/null 2>&1 || die "Docker is missing and this is not a Debian or Ubuntu host; install Docker 24 or newer first"
	say "installing Docker from the distribution"
	export DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=a
	apt-get update -qq >/dev/null
	apt-get install -y -qq docker.io >/dev/null 2>&1 || die "installing docker.io failed"
	systemctl enable --now docker >/dev/null 2>&1 || true
}

load_modules() {
	cat >/etc/modprobe.d/popcan.conf <<'CONF'
options binder_linux devices=binder,hwbinder,vndbinder
options mac80211_hwsim radios=0
CONF
	printf 'binder_linux\nmac80211_hwsim\nnft_tproxy\n' >/etc/modules-load.d/popcan.conf
	if ! modprobe binder_linux 2>/dev/null && command -v apt-get >/dev/null 2>&1; then
		say "installing linux-modules-extra-$(uname -r) for binder"
		DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=a apt-get install -y -qq "linux-modules-extra-$(uname -r)" >/dev/null 2>&1 || true
	fi
	modprobe binder_linux 2>/dev/null || grep -qw binder /proc/devices ||
		die "this kernel has no binder; Android needs it (CONFIG_ANDROID_BINDER_IPC or binder_linux)"
	modprobe mac80211_hwsim 2>/dev/null || say "mac80211_hwsim is missing: devices get Ethernet instead of the simulated Wi-Fi"
	modprobe nft_tproxy 2>/dev/null || say "nft_tproxy is missing: UDP routes are off"
}

publish_flag() {
	case "$LISTEN" in
	:*) printf '%s:8080' "${LISTEN#:}" ;;
	*:*) printf '%s:8080' "$LISTEN" ;;
	*) die "POPCAN_LISTEN must look like :8080 or 127.0.0.1:8080" ;;
	esac
}

setup_link() {
	local link host
	for _ in $(seq 1 60); do
		link="$(docker logs "$NAME" 2>&1 | grep -Eo 'https?://[^ ]+/setup#[A-Za-z0-9_-]+' | tail -n1 || true)"
		[ -n "$link" ] && break
		sleep 1
	done
	if [ -z "$link" ]; then
		if docker logs "$NAME" 2>&1 | grep -q listening; then
			say "the owner exists already; sign in, or run: docker exec $NAME popcan recover-link"
			return
		fi
		docker logs --tail 30 "$NAME" >&2 || true
		die "the server did not start"
	fi
	host="${LISTEN%:*}"
	if [ -z "$host" ] || [ "$host" = 0.0.0.0 ]; then
		host="$(hostname -I 2>/dev/null | awk '{print $1}')"
	fi
	[ -n "$host" ] && link="$(printf '%s' "$link" | sed -E "s#^http://[^/]+#http://${host}:${LISTEN##*:}#")"
	say "open this link within 24 hours to create the owner:"
	printf '  %s\n' "$link"
}

install() {
	install_docker
	load_modules
	local publish gid
	publish="$(publish_flag)"
	gid="$(stat -c %g /var/run/docker.sock)"
	mkdir -p "$DATA"
	chown "$UID_NONROOT:$UID_NONROOT" "$DATA"
	chmod 0700 "$DATA"
	say "pulling $IMAGE"
	docker pull -q "$IMAGE" >/dev/null 2>&1 || docker image inspect "$IMAGE" >/dev/null 2>&1 || die "cannot pull $IMAGE"
	if docker container inspect "$NAME" >/dev/null 2>&1; then
		say "replacing the running server (data in $DATA stays)"
		docker rm -f "$NAME" >/dev/null
	fi
	local tls=()
	[ "${POPCAN_TLS:-0}" = 1 ] && tls=(-p 443:443)
	docker run -d --name "$NAME" --restart unless-stopped \
		-p "$publish" "${tls[@]}" \
		--group-add "$gid" \
		-v /var/run/docker.sock:/var/run/docker.sock \
		-v "$DATA:/data" \
		"$IMAGE" >/dev/null
	setup_link
	docker exec "$NAME" popcan doctor || true
	if ! docker image inspect "$DEVICE_IMAGE" >/dev/null 2>&1; then
		say "pulling $DEVICE_IMAGE in the background so the first device starts sooner"
		nohup docker pull -q "$DEVICE_IMAGE" >/dev/null 2>&1 &
	fi
}

uninstall() {
	local purge="${1:-}"
	docker rm -f "$NAME" >/dev/null 2>&1 || true
	docker ps -aq --filter label=app.popcan.device | xargs -r docker rm -f -v >/dev/null
	docker ps -aq --filter label=app.popcan.agent | xargs -r docker rm -f -v >/dev/null
	if [ "$purge" = --purge ]; then
		docker volume ls -q --filter label=app.popcan.device | xargs -r docker volume rm >/dev/null
		docker volume ls -q --filter label=app.popcan.agent | xargs -r docker volume rm >/dev/null
		docker network rm popcan-devices popcan-uplink popcan-agents >/dev/null 2>&1 || true
		docker image rm "$IMAGE" "$DEVICE_IMAGE" >/dev/null 2>&1 || true
		rm -rf "$DATA" /etc/modprobe.d/popcan.conf /etc/modules-load.d/popcan.conf
		say "removed the server, every device with its data, external agents with their sign-in, $DATA and the module settings"
	else
		say "removed the server and the device and agent containers; $DATA, the devices' data volumes and the agents' sign-in stay (uninstall --purge removes them)"
	fi
}

case "${1:-install}" in
install) install ;;
uninstall) uninstall "${2:-}" ;;
*) die "usage: install.sh [install|uninstall [--purge]]" ;;
esac
