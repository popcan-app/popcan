#!/usr/bin/env bash
# Runs the integration tests of the engine for server apps in a container that is made like Popcan's machine: its Alpine,
# its packages, the scripts and settings of host/, no AppArmor. The host lends its kernel alone.
# Needs Docker or rootful Podman, and versitygw of mise.toml in PATH.
# POPCAN_IT_APPS_SEATED=1 lays the apps of the tests on the second disk.
# Usage: scripts/it-apps.sh [pattern of tests] [pattern of tests left out]
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
tests="${1:-^TestITServerApps}"
skip="${2:-}"
work="$(mktemp -d)"
name="popcan-it-apps-$$"
root=()
docker info >/dev/null 2>&1 || root=(sudo)
"${root[@]}" docker info >/dev/null
profile="abi <abi/4.0>,
profile $name flags=(attach_disconnected,mediate_deleted) { allow all, }"
confined=()
# The kernel is the host's. Only a runner of CI gets more of it than it has.
[ "${GITHUB_ACTIONS:-}" != true ] || sudo modprobe -a loop btrfs
end() {
	"${root[@]}" docker rm -f -v "$name" "$name-restic" >/dev/null 2>&1 || true
	"${root[@]}" docker rmi -f "$name" "$name-restic" >/dev/null 2>&1 || true
	[ ${#confined[@]} = 0 ] || sudo apparmor_parser -R <<<"$profile" || true
	rm -rf "$work"
}
trap end EXIT

CGO_ENABLED=0 "${GO:-go}" build -o "$work/" ./cmd/popcan ./cmd/popcan-pipe
CGO_ENABLED=0 "${GO:-go}" test -c -o "$work/folders.test" ./internal/serverapps/folders
CGO_ENABLED=0 "${GO:-go}" test -c -o "$work/carry.test" ./internal/serverapps/carry
CGO_ENABLED=0 "${GO:-go}" test -tags it -c -o "$work/apps.test" ./internal/serverapps/run/podman
cp -R host/root "$work/root"
cp "$(command -v versitygw)" "$work/versitygw"
grep -v '^linux-' host/packages >"$work/packages"
scripts/build-again.sh "${root[@]}" docker build -q --target restic -t "$name-restic" -f images/popcan/Dockerfile images/popcan >/dev/null
"${root[@]}" docker create --name "$name-restic" "$name-restic" true >/dev/null
"${root[@]}" docker cp "$name-restic:/out/restic" - | tar -xf - -C "$work"
cat >"$work/own" <<'BOX'
FROM scratch
COPY popcan popcan-pipe restic /usr/local/bin/
COPY rsync /
ENTRYPOINT ["/usr/local/bin/popcan"]
BOX
cat >"$work/inside" <<'SH'
#!/bin/sh
set -eu
# A group with processes of its own hands no limits down, and here the first one holds this script.
mkdir /sys/fs/cgroup/inside
while read -r p; do echo "$p" >/sys/fs/cgroup/inside/cgroup.procs || true; done </sys/fs/cgroup/cgroup.procs
mount --make-rshared /
# A second disk is a file system in a file, laid out as popcan-disks does it. Without one the tests about it are skipped.
disk=''
if [ -d /sys/module/loop ] && grep -qw btrfs /proc/filesystems; then
	popcan-disks ground
	id="$(cat /proc/sys/kernel/random/uuid)" at=/var/lib/popcan-disks
	truncate -s 40G /var/lib/popcan-apps.disk
	dev="$(losetup -f)"
	[ -b "$dev" ] || mknod "$dev" b 7 "${dev#/dev/loop}"
	losetup "$dev" /var/lib/popcan-apps.disk
	trap 'umount "$at/$id" 2>/dev/null; losetup -d "$dev"' EXIT
	mkfs.btrfs -q -U "$id" "$dev"
	mount -o remount,rw "$at" && mkdir "$at/$id" && mount -o remount,ro "$at"
	mount -t btrfs -o nosuid,nodev,noatime "$dev" "$at/$id"
	mkdir -m 0711 "$at/$id/apps" && mkdir -m 0700 "$at/$id/cards" "$at/$id/apps/data" "$at/$id/apps/shared"
	chown -R 2100:2100 "$at/$id/apps"
	printf 'popcan-disk 1\nid %s\n' "$id" >"$at/$id/.popcan-disk"
	disk="$id $dev"
fi
# "kill" is what turning server apps off does last, and the engine after it must start apps again.
for step in ground kill fence memory; do popcan-apps "$step" /etc/conf.d/popcan; done
# Podman run by hand as this user leaves a process that knows one user only. An engine that joins it starts no app.
su-exec popcan-apps env USER=root HOME=/var/lib/popcan-apps XDG_RUNTIME_DIR=/run/popcan-apps/user CONTAINERS_CONF_OVERRIDE=/etc/popcan/apps.conf \
	sh -c 'umask 077; cd /; mkdir -p "$XDG_RUNTIME_DIR"; podman --root "$HOME/storage" --runroot "$XDG_RUNTIME_DIR/containers" ps' >/dev/null 2>&1
popcan-apps engine /etc/conf.d/popcan >/tmp/engine.log 2>&1 &
for _ in $(seq 1 30); do [ "$(stat -c %a /run/popcan-apps/podman.sock 2>/dev/null)" != 660 ] || break; sleep 1; done
# The engine of a second machine: the same script with folders and a cgroup of its own.
sed -e 's|^home=.*|home=/var/lib/popcan-apps/attic|' -e 's|^run=.*|run=/run/popcan-attic|' \
	-e 's|^cgroup=.*|cgroup=/sys/fs/cgroup/popcan-attic|' "$(command -v popcan-apps)" >/tmp/attic
sh /tmp/attic ground /etc/conf.d/popcan
install -d -m 2750 -o 2100 -g 65532 /run/popcan-attic-doors
sh /tmp/attic engine /etc/conf.d/popcan >/tmp/attic.log 2>&1 &
for _ in $(seq 1 30); do [ "$(stat -c %a /run/popcan-attic/podman.sock 2>/dev/null)" != 660 ] || break; sleep 1; done
for f in /usr/bin/rsync $(ldd /usr/bin/rsync | grep -o '/[^ ]*' | sort -u); do install -D "$f" "/it/rsync$f"; done
podman version -f 'Podman {{.Client.Version}}'
podman build -q -t localhost/popcan-apps-it -f /it/own /it
podman save -q --format oci-archive -o /tmp/image.tar localhost/popcan-apps-it
image="$(podman image inspect -f '{{.Id}}' localhost/popcan-apps-it)"
/it/folders.test -test.v
/it/carry.test -test.v -test.timeout 5m
POPCAN_IT_APPS_DISK="$disk" POPCAN_IT_APPS_IMAGE="/tmp/image.tar $image" /it/apps.test -test.v -test.timeout 30m -test.run "$1" -test.skip "$2" || {
	tail -50 /tmp/engine.log /tmp/attic.log
	exit 1
}
SH
chmod 0755 "$work/inside"
cat >"$work/Containerfile" <<'BOX'
FROM docker.io/library/alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e
COPY packages /it/packages
RUN xargs apk add --no-cache rsync </it/packages
COPY root /
RUN echo DATA=/var/lib/popcan >/etc/conf.d/popcan
COPY restic versitygw /usr/local/bin/
COPY own restic popcan popcan-pipe folders.test carry.test apps.test inside /it/
BOX

# The profiles of the host's AppArmor go by the path of a program and would hold those in the container too. Under a
# profile that allows everything and is handed on, they do not.
if [ "$(cat /sys/module/apparmor/parameters/enabled 2>/dev/null)" = Y ] && command -v apparmor_parser >/dev/null; then
	sudo apparmor_parser -r <<<"$profile"
	confined=(--security-opt "apparmor=$name")
fi

scripts/build-again.sh "${root[@]}" docker build -q -t "$name" -f "$work/Containerfile" "$work"
"${root[@]}" docker run --name "$name" -e POPCAN_IT_APPS_SEATED --privileged --cgroupns private "${confined[@]}" --tmpfs /run:exec --tmpfs /tmp:exec --tmpfs /var/tmp \
	-v /var/lib/containers -v /var/lib/popcan-apps "$name" /it/inside "$tests" "$skip"
