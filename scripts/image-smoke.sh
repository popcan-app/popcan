#!/usr/bin/env bash
# Runs the server image locked down as popcan-server of host/ does and checks it serves the panel, keeps its data
# across a restart and carries every licence the THIRD-PARTY lists name: image-smoke.sh <image> [version] [revision]
set -euo pipefail

image="$1"
version="${2:-}"
revision="${3:-}"
name="popcan-smoke-$$"
volume="$name-data"
port="${SMOKE_PORT:-18080}"
pages_port="${SMOKE_PAGES_PORT:-18081}"
url="http://127.0.0.1:$port"
work="$(mktemp -d)"
trap 'docker rm -f "$name" >/dev/null 2>&1; docker volume rm "$volume" >/dev/null 2>&1; rm -rf "$work"' EXIT

fail() { echo "image-smoke: $*" >&2; docker logs --tail 40 "$name" >&2 2>/dev/null || true; exit 1; }

start() {
	docker run -d --name "$name" -p "127.0.0.1:$port:8080" -p "127.0.0.1:$pages_port:8081" \
		--cap-drop ALL --security-opt no-new-privileges --read-only --tmpfs /tmp:rw,noexec,nosuid,nodev,size=64m \
		--group-add "$(stat -c %g /var/run/docker.sock)" \
		-v /var/run/docker.sock:/run/podman/podman.sock -v "$volume:/data" "$image" >/dev/null
	for _ in $(seq 1 60); do
		curl -fsS "$url/api/v1/session" -o "$work/session.json" 2>/dev/null && return
		sleep 1
	done
	fail "no answer on $url"
}

start
[ "$(docker inspect -f '{{.Config.User}}' "$name")" = "nonroot:nonroot" ] || fail "the server does not run as nonroot"
[ -z "$version" ] || [ "$(docker exec "$name" popcan version)" = "$version" ] || fail "popcan version is not $version"
[ -z "$version" ] || [ "$(docker exec "$name" popcan release | jq -r .version)" = "$version" ] || fail "popcan release does not know the version $version"
[ -z "$revision" ] || [ "$(docker inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$name")" = "$revision" ] || fail "the revision label is not $revision"
[[ "$(curl -fsS "$url/")" == *'<div id="root"'* ]] || fail "the panel is not served"
[ "$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$pages_port/")" = 404 ] || fail "the port for pages does not answer 404"
jq -e '.hasOwner == false' "$work/session.json" >/dev/null || fail "a fresh server has an owner"
link="$(docker logs "$name" 2>&1 | grep -Eo '/setup#[A-Za-z0-9_-]+' | tail -n1)"
[ -n "$link" ] || fail "no setup link in the log"
docker exec "$name" popcan doctor || true
[[ "$(docker exec "$name" restic version)" == 'restic 0.20.0 '* ]] || fail "restic does not run or is another version"
[[ "$(docker exec "$name" rsync --version)" == 'rsync  version 3.5.2 '* ]] || fail "rsync does not run or is another version"

jq -n --arg t "${link#*#}" '{token: $t, name: "Smoke Owner", password: "smoke-password-0123456789"}' |
	curl -fsS -H 'Content-Type: application/json' -d @- "$url/api/v1/session/setup" -o /dev/null || fail "owner setup failed"
docker restart "$name" >/dev/null
for _ in $(seq 1 60); do
	curl -fsS "$url/api/v1/session" -o "$work/session.json" 2>/dev/null && break
	sleep 1
done
jq -e '.hasOwner == true' "$work/session.json" >/dev/null || fail "the owner did not survive a restart"

docker cp "$name:/usr/share/doc/popcan" "$work/doc"
doc="$work/doc"
for f in LICENSE NOTICE THIRD-PARTY-go THIRD-PARTY-web licenses/go/LICENSE licenses/web.md licenses/openvpn/openvpn/COPYING licenses/restic/LICENSE licenses/rsync/rsync/COPYING LICENSES/Apache-2.0.txt LICENSES/MIT-musl.txt LICENSES/OFL-1.1.txt; do
	[ -s "$doc/$f" ] || fail "missing $f"
done
for a in openvpn lzo lz4 libcap-ng rsync acl attr; do
	ls "$doc"/sources/"$a"-*.tar.gz >/dev/null 2>&1 || fail "no $a source archive"
done
go_dirs=0
while read -r mod ver _; do
	if [ -d "$doc/licenses/go/$mod@$ver" ]; then
		go_dirs=$((go_dirs + 1))
	fi
done <"$doc/THIRD-PARTY-go"
[ "$go_dirs" -gt 0 ] || fail "no Go module licences"
[ "$go_dirs" = "$(find "$doc/licenses/go" -mindepth 1 -type d -name '*@*' | wc -l)" ] || fail "Go licences that THIRD-PARTY-go does not list"
while read -r pkg ver _; do
	grep -qF "## $pkg - $ver " "$doc/licenses/web.md" || fail "web.md lacks $pkg $ver"
done <"$doc/THIRD-PARTY-web"
echo "image-smoke: $image serves the panel, keeps its owner across a restart and carries $go_dirs Go module and $(wc -l <"$doc/THIRD-PARTY-web") npm licences"
