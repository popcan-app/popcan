#!/usr/bin/env bash
# Runs the tests of the container that makes backups on this host's rootful Podman, in a container that stands for the
# server: its user, its /data, its rights. Needs versitygw of mise.toml in PATH. Usage: scripts/it-backup.sh [pattern of tests]
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
tests="${1:-^TestIT(Backup|Restic|AHelper)}"
work="$(mktemp -d)"
trap 'sudo rm -rf "$work"' EXIT

CGO_ENABLED=0 "${GO:-go}" test -tags it -c -o "$work/docker.test" ./internal/devices/docker
CGO_ENABLED=0 "${GO:-go}" build -o "$work/popcan" ./cmd/popcan
cp "$(command -v versitygw)" "$work/versitygw"
runtime="$(sed -n 's/^ARG RUNTIME_IMAGE=//p' images/popcan/Dockerfile)"
cat >"$work/Containerfile" <<BOX
FROM localhost/popcan-it-restic AS restic
FROM docker.io/library/alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf AS server
RUN apk add --no-cache openssh-sftp-server busybox-static
COPY --chmod=0755 versitygw /usr/local/bin/versitygw
COPY --chmod=0755 docker.test /docker.test
FROM $runtime AS image
COPY --from=restic /out/restic /usr/local/bin/restic
COPY --chmod=0755 popcan /usr/local/bin/popcan
COPY --from=server /bin/busybox.static /bin/sh
ENTRYPOINT ["/usr/local/bin/popcan"]
BOX

sudo podman info --format 'Podman {{.Version.Version}}, {{.Host.OCIRuntime.Name}}'
sudo podman build -q --target restic -t localhost/popcan-it-restic -f images/popcan/Dockerfile .
sudo podman build -q --target image -t localhost/popcan-it-backup "$work"
sudo podman build -q --target server -t localhost/popcan-it-server "$work"
mkdir "$work/data"
sudo chown 65532:65532 "$work/data"
sudo chmod 0700 "$work/data"
socket=/run/podman/podman.sock
sudo podman run --rm --user 65532:65532 --cap-drop ALL --security-opt no-new-privileges --security-opt label=disable --read-only --tmpfs /tmp \
	--group-add "$(sudo stat -c %g "$socket")" -v /run/podman:/run/podman -v "$work/data:/data" \
	-e POPCAN_IT_BACKUP=1 -e POPCAN_IT_SIDECAR_IMAGE=localhost/popcan-it-backup localhost/popcan-it-server \
	/docker.test -test.v -test.timeout 10m -test.run "$tests"
