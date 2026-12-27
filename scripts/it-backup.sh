#!/usr/bin/env bash
# Runs the tests of the containers that make backups and move the phone on this host's rootful Podman, in a container that stands for the
# server: its user, its /data, its rights. Needs versitygw of mise.toml in PATH. Usage: scripts/it-backup.sh [pattern of tests]
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
tests="${1:-^TestIT(Backup|Restic|AHelper|Move)}"
work="$(mktemp -d)"
far=/var/lib/popcan-it-far
engine=""
second=(sudo podman --root "$far/root" --runroot "$far/run" --tmpdir "$far/tmp" --network-config-dir "$far/networks" --storage-opt additionalimagestore=/var/lib/containers/storage)
end() {
	if [ -n "$engine" ]; then
		"${second[@]}" rm -af -t 0 >/dev/null || true
		sudo kill "$engine" || true
		wait "$engine" || true
		sudo umount "$far/root/overlay" 2>/dev/null || true
		sudo rm -rf "$far"
	fi
	sudo rm -rf "$work"
}
trap end EXIT

CGO_ENABLED=0 "${GO:-go}" test -tags it -c -o "$work/docker.test" ./internal/devices/docker
CGO_ENABLED=0 "${GO:-go}" test -tags it -c -o "$work/app.test" ./internal/app
CGO_ENABLED=0 "${GO:-go}" build -o "$work/popcan" ./cmd/popcan
cp "$(command -v versitygw)" "$work/versitygw"
cat >"$work/phone" <<'SH'
#!/bin/sh
[ "$1" != list ] || exec find /held ! -type c -exec stat -c '%n %F %a %u:%g %h %s %Y' {} +
trap 'exit 0' TERM
if [ ! -d /data/data/busy ]; then
	mkdir -p /data/data/busy
	chown 1000:1000 /data
	chmod 0771 /data
	truncate -s 200M /data/data/busy/hole
fi
while :; do echo row >>/data/data/busy/log; echo "$$" >"/data/data/busy/log-$(($(date +%s) % 5))"; sleep 0.1; done
SH
runtime="$(sed -n 's/^ARG RUNTIME_IMAGE=//p' images/popcan/Dockerfile)"
cat >"$work/Containerfile" <<BOX
FROM localhost/popcan-it-restic AS restic
FROM docker.io/library/alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf AS server
RUN apk add --no-cache openssh-sftp-server busybox-static
COPY --chmod=0755 versitygw /usr/local/bin/versitygw
COPY --chmod=0755 docker.test app.test /
FROM docker.io/library/alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS rsync
RUN apk add --no-cache rsync && for f in /usr/bin/rsync \$(ldd /usr/bin/rsync | grep -o '/[^ ]*' | sort -u); do install -D "\$f" "/out\$f"; done
FROM docker.io/library/alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf AS phone
COPY --chmod=0755 phone /phone
ENTRYPOINT ["/phone"]
FROM $runtime AS image
COPY --from=rsync /out /
COPY --from=restic /out/restic /usr/local/bin/restic
COPY --chmod=0755 popcan /usr/local/bin/popcan
COPY --from=server /bin/busybox.static /bin/sh
ENTRYPOINT ["/usr/local/bin/popcan"]
BOX

sudo podman info --format 'Podman {{.Version.Version}}, {{.Host.OCIRuntime.Name}}'
scripts/build-again.sh sudo podman build -q --target restic -t localhost/popcan-it-restic -f images/popcan/Dockerfile .
scripts/build-again.sh sudo podman build -q --target image -t localhost/popcan-it-backup "$work"
scripts/build-again.sh sudo podman build -q --target phone -t localhost/popcan-it-phone "$work"
scripts/build-again.sh sudo podman build -q --target server -t localhost/popcan-it-server "$work"
mkdir "$work/data"
sudo chown 65532:65532 "$work/data"
sudo chmod 0700 "$work/data"
socket=/run/podman/podman.sock
# The engine of a second machine, with folders of its own.
[ ! -e "$far" ] || { echo "it-backup: $far is there, another run goes on" >&2; exit 1; }
sudo install -d -m 0755 "$far" "$far/share"
sudo install -d -m 0700 -o 65532 -g 65532 "$far/share/data"
"${second[@]}" system service --time 0 "unix://$far/share/podman.sock" &
engine=$!
for _ in $(seq 1 100); do ! sudo test -S "$far/share/podman.sock" || break; sleep 0.1; done
sudo chown 0:65532 "$far/share/podman.sock"
sudo chmod 0660 "$far/share/podman.sock"
run() {
	sudo podman run --rm --user 65532:65532 --cap-drop ALL --security-opt no-new-privileges --security-opt label=disable --read-only --tmpfs /tmp \
		--group-add "$(sudo stat -c %g "$socket")" -v /run/podman:/run/podman -v "$work/data:/data" -v "$far/share:$far/share" \
		-e POPCAN_IT_BACKUP=1 -e POPCAN_IT_SIDECAR_IMAGE=localhost/popcan-it-backup -e POPCAN_IT_PHONE_IMAGE=localhost/popcan-it-phone \
		-e "POPCAN_IT_FAR=$far/share" localhost/popcan-it-server "$1" -test.v -test.timeout 10m -test.run "$tests"
}
run /docker.test
run /app.test
