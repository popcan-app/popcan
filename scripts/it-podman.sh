#!/usr/bin/env bash
# Runs integration tests of external agents on this host's rootful Podman. They run in a container, as the server does:
# Podman gives an internal network no address on the host. Usage: scripts/it-podman.sh [pattern of tests]
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
tests="${1:-^TestIT(Shell|WorkspaceIsData)}"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

CGO_ENABLED=0 "${GO:-go}" test -tags it -c -o "$work/app.test" ./internal/app
cat >"$work/docker" <<'SH'
#!/bin/sh
exec podman-remote --url unix:///var/run/docker.sock "$@"
SH
cat >"$work/Containerfile" <<'BOX'
FROM docker.io/library/alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf
RUN apk add --no-cache ca-certificates git podman-remote tzdata
COPY --chmod=0755 docker /usr/local/bin/docker
COPY --chmod=0755 app.test /app.test
WORKDIR /src/internal/app
BOX

sudo podman info --format 'Podman {{.Version.Version}}, {{.Host.OCIRuntime.Name}}, AppArmor {{.Host.Security.AppArmorEnabled}}'
scripts/build-again.sh sudo podman build -q -t localhost/popcan-it "$work"
sudo podman run --rm --security-opt label=disable -v /run/podman/podman.sock:/var/run/docker.sock -v /run/podman:/run/podman \
	-e POPCAN_IT_AGENTS=1 localhost/popcan-it /app.test -test.v -test.timeout 20m -test.run "$tests"
