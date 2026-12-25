#!/usr/bin/env bash
# Prepares an Ubuntu runner of CI, which is thrown away after the job. Usage: ci-podman.sh [binder] [podman]
# podman: rootful Podman with the settings of host/ in place of Docker. binder: the kernel's module a phone needs.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../host/root" && pwd)"
[ "${GITHUB_ACTIONS:-}" = true ] || { echo "ci-podman: only for a runner of CI: it removes Docker" >&2; exit 1; }
[ "$(id -u)" = 0 ] || exec sudo GITHUB_ACTIONS=true bash "$0" "$@"
export DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=a
want=" $* "

while read -r module; do
	modprobe "$module" || echo "ci-podman: no module $module"
done <"$root/etc/modules-load.d/popcan.conf"

if [ "${want#* binder }" != "$want" ]; then
	modprobe binder_linux 2>/dev/null || {
		apt-get update -qq
		apt-get install -y -qq "linux-modules-extra-$(uname -r)" >/dev/null
		modprobe binder_linux
	}
	grep -wE '(rust_)?binder' /proc/devices
fi
[ "${want#* podman }" != "$want" ] || exit 0

systemctl disable --now docker.service docker.socket
apt-get purge -y -qq docker-ce docker-ce-cli docker-buildx-plugin docker-compose-plugin containerd.io >/dev/null
iptables -P FORWARD ACCEPT
rm -f /var/run/docker.sock
apt-get update -qq
apt-get install -y -qq podman podman-docker catatonit runc >/dev/null
cp -R "$root/etc/containers/." /etc/containers/
# Ubuntu has AppArmor, whose profile of crun keeps the processes of a container from ending each other. Alpine has none.
sed -i 's/^runtime = .*/runtime = "runc"/' /etc/containers/containers.conf.d/popcan-engine.conf
: >/etc/containers/nodocker
getent group docker >/dev/null || groupadd --system docker
systemctl enable --now podman.socket
systemctl try-restart podman.service
systemd-run -q --unit=popcan-podman-sock "$root/usr/local/sbin/popcan-podman-sock"
for _ in $(seq 1 15); do
	if [ -S /var/run/docker.sock ] && docker info >/dev/null 2>&1; then
		podman info --format 'Podman {{.Version.Version}}, {{.Host.OCIRuntime.Name}}'
		exit
	fi
	sleep 2
done
echo "ci-podman: Podman does not answer" >&2
exit 1
