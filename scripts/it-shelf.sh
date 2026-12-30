#!/usr/bin/env bash
# Tests the apps of internal/serverapps/shelf one after another on a machine made like Popcan's: its Alpine, its packages,
# the scripts and settings of host/, and the whole server on it. The host lends its kernel alone, and must be amd64 or arm64
# as the apps are to be tested. Needs Docker or rootful Podman.
# Usage: scripts/it-shelf.sh [--newer] [app...], or --more app... for apps of the public list that nobody checked, which are
# only installed, opened, started again and removed, or --setup app... for those an agent of a script sets up, which has to
# know the app, or --own app... for checked ones that Popcan sets up without any call of a model. With --newer it takes the
# newest images instead and updates to them from the file on the shelf; an app that has the newest ones is passed over.
# Exit 75: a registry gave no more images, so not all was tested, and nothing failed.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
go="${GO:-go}"
newer=
more=
kind=
case "${1:-}" in
--newer) newer=1; shift ;;
--more | --setup | --own)
	more=1 kind=More
	[ "$1" != --setup ] || kind=Setup
	[ "$1" != --own ] || kind=Own
	shift
	[ $# -gt 0 ] || { echo "it-shelf: --more, --setup and --own need the names of apps" >&2; exit 2; }
	;;
esac
shelf=internal/serverapps/shelf/apps
apps=("$@")
[ ${#apps[@]} -gt 0 ] || for d in "$shelf"/*/; do apps+=("$(basename "$d")"); done
work="$(mktemp -d)"
name="popcan-it-shelf-$$"
root=()
docker info >/dev/null 2>&1 || root=(sudo)
"${root[@]}" docker info >/dev/null
profile="abi <abi/4.0>,
profile $name flags=(attach_disconnected,mediate_deleted) { allow all, }"
confined=()
end() {
	"${root[@]}" docker rm -f -v "$name" "$name-server" >/dev/null 2>&1 || true
	"${root[@]}" docker rmi -f "$name" "$name-server" >/dev/null 2>&1 || true
	[ ${#confined[@]} = 0 ] || sudo apparmor_parser -R <<<"$profile" || true
	rm -rf "$work"
}
trap end EXIT

sum() { sha256sum | cut -d' ' -f1; }
results=()
failed=0
limited=0
say() { results+=("$1: $2"); }

# earlier writes the newest file of ours before the one on the shelf, which only the history still has.
earlier() {
	want="$(jq -r '.earlier[0] // empty' "$shelf/$1/app.json")"
	[ -n "$want" ] || return 0
	while read -r c; do
		[ "$(git show "$c:$shelf/$1/compose.yaml" 2>/dev/null | sum)" = "$want" ] || continue
		git show "$c:$shelf/$1/compose.yaml" >"$work/before/$1.yaml"
		return 0
	done < <(git log --format=%H -- "$shelf/$1/compose.yaml")
	echo "it-shelf: the history has no file of $1 with the checksum $want" >&2
	return 1
}

mkdir -p "$work/before" "$work/new"
tested=()
overlay='{"Replace":{}}'
[ -z "$newer" ] || CGO_ENABLED=0 "$go" test -tags it -c -o "$work/newer.test" ./internal/serverapps
for a in "${apps[@]}"; do
	if [ -n "$more" ]; then tested+=("$a"); continue; fi
	[ -f "$shelf/$a/compose.yaml" ] || { echo "it-shelf: no app $a on the shelf" >&2; exit 2; }
	if [ -z "$newer" ]; then
		if earlier "$a"; then tested+=("$a"); else say "$a" "FAILED, no earlier file"; failed=1; fi
		continue
	fi
	mkdir "$work/new/$a"
	if ! "$work/newer.test" -test.v -test.run '^TestITShelfNewer$' -app "$a" -out "$work/new/$a" >"$work/newer.log" 2>&1; then
		cat "$work/newer.log"
		say "$a" "not tested, its registry did not say what is newer"
		limited=1
	elif [ -f "$work/new/$a/compose.yaml" ]; then
		grep -E ': .*, now ' "$work/newer.log"
		cp "$shelf/$a/compose.yaml" "$work/before/$a.yaml"
		for f in compose.yaml app.json; do
			overlay="$(jq -c --arg at "$PWD/$shelf/$a/$f" --arg by "$work/new/$a/$f" '.Replace[$at] = $by' <<<"$overlay")"
		done
		tested+=("$a")
	else
		say "$a" "has the newest images"
	fi
done
report() {
	printf '\n'
	printf '%s\n' "${results[@]}"
	[ -z "${GITHUB_STEP_SUMMARY:-}" ] || printf -- '- %s\n' "${results[@]}" >>"$GITHUB_STEP_SUMMARY"
	[ "$failed" = 0 ] || exit 1
	[ "$limited" = 0 ] || exit 75
	exit 0
}
[ ${#tested[@]} -gt 0 ] || report

printf '%s' "$overlay" >"$work/overlay.json"
CGO_ENABLED=0 "$go" build -overlay "$work/overlay.json" -o "$work/" ./cmd/popcan ./cmd/popcan-pipe
CGO_ENABLED=0 "$go" test -tags it -overlay "$work/overlay.json" -c -o "$work/shelf.test" ./internal/serverapps/shelf
cp -R host/root host/packages host/popcan.conf "$work/"
scripts/build-again.sh "${root[@]}" docker build -q --target restic -t "$name-server" -f images/popcan/Dockerfile images/popcan >/dev/null
"${root[@]}" docker create --name "$name-server" "$name-server" true >/dev/null
"${root[@]}" docker cp "$name-server:/out/restic" - | tar -xf - -C "$work"
"${root[@]}" docker rm "$name-server" >/dev/null

cat >"$work/rc-service" <<'SH'
#!/bin/sh
# Stands in for OpenRC, for the one service popcan-wishes starts and stops.
pid=/run/popcan-apps-engine.pid
runs() { [ -f "$pid" ] && kill -0 "$(cat "$pid")" 2>/dev/null; }
[ "$1 $2" = "-q popcan-apps" ] || exit 1
case "$3" in
status) runs ;;
start)
	runs || {
		popcan-apps ground && popcan-apps memory && popcan-apps fence || exit 1
		popcan-apps engine >>/var/log/popcan-apps.log 2>&1 &
		echo $! >"$pid"
	}
	;;
stop)
	popcan-apps rest
	! runs || kill "$(cat "$pid")"
	rm -f "$pid"
	popcan-apps kill
	;;
restart) "$0" -q popcan-apps stop; "$0" -q popcan-apps start ;;
*) exit 1 ;;
esac
SH
cat >"$work/boot" <<'SH'
#!/bin/sh
set -eu
# A group with processes of its own hands no limits down, and here the first one holds this script.
mkdir /sys/fs/cgroup/inside
while read -r p; do echo "$p" >/sys/fs/cgroup/inside/cgroup.procs || true; done </sys/fs/cgroup/cgroup.procs
mount --make-rshared /
popcan-apps ground
mkdir -p /run/podman
podman system service --time 0 unix:///run/podman/podman.sock >/var/log/podman.log 2>&1 &
popcan-podman-sock &
popcan-wishes >/var/log/popcan-wishes.log 2>&1 &
podman load -q -i /it/server.tar
echo ready
wait
SH
cat >"$work/test" <<'SH'
#!/bin/sh
before=
[ ! -f "/it/before/$1.yaml" ] || before="/it/before/$1.yaml"
first="$(ip -4 route get 192.0.2.1 | sed -n 's/.* src \([0-9.]*\).*/\1/p')"
code=0
/it/shelf.test -test.v -test.timeout 60m -test.run "^TestIT${2:-Shelf}\$" -app "$1" -before "$before" -first "$first" -second "${first%.*}.$((254 - ${first##*.} % 100))" || code=$?
[ "$code" = 0 ] || {
	podman logs --tail 60 popcan
	tail -n 20 /var/log/popcan-apps.log /var/log/popcan-wishes.log
}
exit "$code"
SH
chmod 0755 "$work"/{rc-service,boot,test}
cat >"$work/Containerfile" <<'BOX'
FROM docker.io/library/alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS machine
COPY packages /it/packages
RUN grep -v '^linux-' /it/packages | xargs apk add --no-cache rsync && addgroup -S docker && mkdir -p /etc/containers && : >/etc/containers/nodocker
RUN for f in /usr/bin/rsync $(ldd /usr/bin/rsync | grep -o '/[^ ]*' | sort -u); do install -D "$f" "/it/rsync$f"; done
COPY root /
ARG NAME
COPY popcan.conf /etc/conf.d/popcan
RUN printf '%s\n' "IMAGE=localhost/$NAME:latest" PAGES_PORT= CALL_PORT= MACHINES_PORT= APP_LINK=off >>/etc/conf.d/popcan
COPY rc-service /usr/local/bin/

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab AS server
COPY popcan popcan-pipe restic /usr/local/bin/
COPY --from=machine /it/rsync /
ENV POPCAN_DATA=/data SQLITE_TMPDIR=/data
ENTRYPOINT ["/usr/local/bin/popcan"]
CMD ["server"]

FROM machine
COPY boot test shelf.test server.tar /it/
COPY before /it/before
BOX
: >"$work/server.tar"

# The profiles of the host's AppArmor go by the path of a program and would hold those in the container too. Under a
# profile that allows everything and is handed on, they do not.
if [ "$(cat /sys/module/apparmor/parameters/enabled 2>/dev/null)" = Y ] && command -v apparmor_parser >/dev/null; then
	sudo apparmor_parser -r <<<"$profile"
	confined=(--security-opt "apparmor=$name")
fi

scripts/build-again.sh "${root[@]}" docker build -q --build-arg "NAME=$name" --target server -t "localhost/$name:latest" -f "$work/Containerfile" "$work" >/dev/null
"${root[@]}" docker save "localhost/$name:latest" >"$work/server.tar"
"${root[@]}" docker rmi "localhost/$name:latest" >/dev/null
scripts/build-again.sh "${root[@]}" docker build -q --build-arg "NAME=$name" -t "$name" -f "$work/Containerfile" "$work" >/dev/null

for a in "${tested[@]}"; do
	echo "== $a"
	# A machine of its own for each: what one app leaves behind does not help or hinder the next.
	"${root[@]}" docker run -d --name "$name" --privileged --cgroupns private "${confined[@]}" --tmpfs /run:exec --tmpfs /tmp:exec --tmpfs /var/tmp \
		-v /var/lib/containers -v /var/lib/popcan-apps -v /var/lib/popcan "$name" /it/boot >/dev/null
	# Nothing enters the container before it is ready: a process in its first group would keep that from handing limits down.
	ready=
	for _ in $(seq 1 120); do
		ready="$("${root[@]}" docker logs "$name" 2>/dev/null | grep -x ready || true)"
		[ -z "$ready" ] || break
		sleep 1
	done
	code=0
	if [ -n "$ready" ]; then
		"${root[@]}" docker exec "$name" /it/test "$a" $kind || code=$?
	else
		"${root[@]}" docker logs "$name"
		code=1
	fi
	"${root[@]}" docker rm -f -v "$name" >/dev/null
	case "$code" in
	0) say "$a" "passed${newer:+ with the newest images}" ;;
	75) say "$a" "not tested, a registry gave no more images"; limited=1 ;;
	*) say "$a" "FAILED${newer:+ with the newest images}"; failed=1 ;;
	esac
done
report
