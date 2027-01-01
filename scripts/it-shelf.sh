#!/usr/bin/env bash
# Tests the server apps of the packs one after another on a machine made like Popcan's: its Alpine, its packages, the scripts
# and settings of host/, and the whole server on it. The host lends its kernel alone, and must be amd64 or arm64 as the apps
# are to be tested. Needs Docker or rootful Podman.
# Usage: scripts/it-shelf.sh [--packs DIR] [--before DIR] [--newer] [app...]. DIR has a folder for each pack; without --packs
# they are those in the binary. --before has the packs as they were: an app begins there, on a server that has them, and is
# updated once the new server runs. Without it the history of the copy in the binary is asked. An app whose file did not
# change is not updated. With --newer it takes the newest images and updates to them from the pack; an app that has the newest
# ones is passed over. An app with parts gets a second machine, where they are switched on and off one after another.
# In place of --newer: --more app... for apps of the public list that nobody checked, which are only installed, opened,
# started again and removed; --setup app... for those an agent of a script sets up, which has to know the app; --own app...
# for those of packs that Popcan sets up without any call of a model; --storage app... for one that can keep its files in a
# bucket, which is moved, backed up and removed (needs versitygw of mise.toml in PATH); --signin app... for those that sign
# everybody in with Popcan: a new one with two people, one the owner had before, and one whose sign-in is the owner's own; where
# Popcan makes the accounts, the first two; --posts app... for those that write messages or mail to Popcan, which have to arrive
# and to be read by nobody else.
# Exit 75: a registry gave no more images, so not all was tested, and nothing failed.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
go="${GO:-go}"
vendored=internal/packs/first/community/packs
packs=$vendored
before=
newer=
more=
kind=
while [ $# -gt 0 ]; do
	case "$1" in
	--packs) packs="${2:?}"; shift 2 ;;
	--before) before="${2:?}"; shift 2 ;;
	--newer) newer=1; shift ;;
	--more | --setup | --own | --storage | --signin | --posts)
		more=1 kind=More
		[ "$1" != --setup ] || kind=Setup
		[ "$1" != --own ] || kind=Own
		[ "$1" != --storage ] || kind=Storage
		[ "$1" != --signin ] || kind=SignIn
		[ "$1" != --posts ] || kind=Posts
		shift
		[ $# -gt 0 ] || { echo "it-shelf: --more, --setup, --own, --storage, --signin and --posts need the names of apps" >&2; exit 2; }
		;;
	-*) echo "it-shelf: $1 is not known" >&2; exit 2 ;;
	*) break ;;
	esac
done
apps=("$@")
[ ${#apps[@]} -gt 0 ] || for d in "$packs"/*/compose.yaml; do apps+=("$(basename "$(dirname "$d")")"); done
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

results=()
failed=0
limited=0
say() { results+=("$1: $2"); }

versionof() { sed -n 's/^version: //p' "$1/pack.yaml"; }

# earlier writes the last version of a pack before this one, which only the history still has.
earlier() {
	local c is
	is="$(versionof "$work/now/packs/$1")"
	while read -r c; do
		rm -rf "$work/then"
		mkdir "$work/then"
		git archive "$c" "$vendored/$1" 2>/dev/null | tar -xf - -C "$work/then" 2>/dev/null || continue
		[ -f "$work/then/$vendored/$1/compose.yaml" ] || continue
		[ "$(versionof "$work/then/$vendored/$1")" -lt "$is" ] || continue
		cp -R "$work/then/$vendored/$1" "$work/before/packs/"
		return 0
	done < <(git log --format=%H -- "$vendored/$1/pack.yaml")
}

# overlay has the packs of a folder in place of those in the binary.
overlay() {
	{
		find "$vendored" -type f | jq -R --arg root "$PWD" '{key: ($root + "/" + .), value: ""}'
		(cd "$1" && find packs -type f) | jq -R --arg at "$PWD/$(dirname "$vendored")" --arg by "$1" '{key: ($at + "/" + .), value: ($by + "/" + .)}'
	} | jq -s '{Replace: from_entries}'
}

mkdir -p "$work/before/packs" "$work/now/packs" "$work/new"
cp -R "$packs"/. "$work/now/packs/"
tested=()
[ -z "$newer" ] || CGO_ENABLED=0 "$go" test -tags it -c -o "$work/newer.test" ./internal/serverapps
for a in "${apps[@]}"; do
	if [ "$kind" = More ] || [ "$kind" = Setup ]; then tested+=("$a"); continue; fi
	[ -f "$packs/$a/compose.yaml" ] || { echo "it-shelf: no pack has the app $a" >&2; exit 2; }
	if [ -n "$more" ] && [ "$kind" != SignIn ]; then tested+=("$a"); continue; fi
	if [ -z "$newer" ]; then
		if [ -z "$before" ]; then
			earlier "$a"
		elif [ -d "$before/$a" ]; then
			cp -R "$before/$a" "$work/before/packs/"
		fi
		tested+=("$a")
		continue
	fi
	cp -R "$packs/$a" "$work/new/$a"
	if ! "$work/newer.test" -test.v -test.run '^TestITShelfNewer$' -app "$a" -packs "$work/now" -out "$work/new/$a" >"$work/newer.log" 2>&1; then
		cat "$work/newer.log"
		say "$a" "not tested, its registry did not say what is newer"
		limited=1
	elif ! cmp -s "$packs/$a/pack.yaml" "$work/new/$a/pack.yaml"; then
		grep -E ': .*, now ' "$work/newer.log"
		cp -R "$packs/$a" "$work/before/packs/"
		tested+=("$a")
	else
		say "$a" "has the newest images"
	fi
done
if [ -n "$newer" ]; then
	for a in "${tested[@]}"; do
		rm -r "$work/now/packs/$a"
		cp -R "$work/new/$a" "$work/now/packs/"
	done
fi
report() {
	printf '\n'
	printf '%s\n' "${results[@]}"
	[ -z "${GITHUB_STEP_SUMMARY:-}" ] || printf -- '- %s\n' "${results[@]}" >>"$GITHUB_STEP_SUMMARY"
	[ "$failed" = 0 ] || exit 1
	[ "$limited" = 0 ] || exit 75
	exit 0
}
[ ${#tested[@]} -gt 0 ] || report

mkdir "$work/old"
overlay "$work/now" >"$work/overlay.json"
CGO_ENABLED=0 "$go" build -overlay "$work/overlay.json" -o "$work/" ./cmd/popcan ./cmd/popcan-pipe
servers=(latest)
if [ -n "$(ls "$work/before/packs")" ]; then
	overlay "$work/before" >"$work/old.json"
	CGO_ENABLED=0 "$go" build -overlay "$work/old.json" -o "$work/old/" ./cmd/popcan
	servers+=(before)
fi
CGO_ENABLED=0 "$go" test -tags it -c -o "$work/shelf.test" ./internal/serverapps/shelf
: >"$work/versitygw"
[ "$kind" != Storage ] || install -m 0755 "$(command -v versitygw)" "$work/versitygw"
cp -R host/root host/packages host/popcan.conf "$work/"
# After five minutes the server would take the packs of today from the internet in place of the ones to test.
case "$kind" in More | Setup) ;; *)
	sed -i 's/--name popcan-new /&--add-host github.com:127.0.0.1 /' "$work/root/usr/local/sbin/popcan-server"
	grep -q -- '--add-host github.com' "$work/root/usr/local/sbin/popcan-server"
	;;
esac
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
for i in /it/servers/*.tar; do podman load -q -i "$i"; done
echo ready
wait
SH
cat >"$work/test" <<'SH'
#!/bin/sh
first="$(ip -4 route get 192.0.2.1 | sed -n 's/.* src \([0-9.]*\).*/\1/p')"
code=0
/it/shelf.test -test.v -test.timeout 100m -test.run "^TestIT${2:-Shelf}\$" -app "$1" -packs /it/now -before /it/before -first "$first" -second "${first%.*}.$((254 - ${first##*.} % 100))" || code=$?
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
ARG AT=.
COPY popcan-pipe restic /usr/local/bin/
COPY $AT/popcan /usr/local/bin/
COPY --from=machine /it/rsync /
ENV POPCAN_DATA=/data SQLITE_TMPDIR=/data
ENTRYPOINT ["/usr/local/bin/popcan"]
CMD ["server"]

FROM machine
COPY boot test shelf.test versitygw /it/
COPY servers /it/servers
COPY before /it/before
COPY now /it/now
BOX
mkdir "$work/servers"

# The profiles of the host's AppArmor go by the path of a program and would hold those in the container too. Under a
# profile that allows everything and is handed on, they do not.
if [ "$(cat /sys/module/apparmor/parameters/enabled 2>/dev/null)" = Y ] && command -v apparmor_parser >/dev/null; then
	sudo apparmor_parser -r <<<"$profile"
	confined=(--security-opt "apparmor=$name")
fi

# One file for each: of an archive with two images Podman makes images of another form, whose id does not last.
for tag in "${servers[@]}"; do
	from=.
	[ "$tag" = latest ] || from=old
	scripts/build-again.sh "${root[@]}" docker build -q --build-arg "NAME=$name" --build-arg "AT=$from" --target server -t "localhost/$name:$tag" -f "$work/Containerfile" "$work" >/dev/null
	"${root[@]}" docker save "localhost/$name:$tag" >"$work/servers/$tag.tar"
	"${root[@]}" docker rmi "localhost/$name:$tag" >/dev/null
done
scripts/build-again.sh "${root[@]}" docker build -q --build-arg "NAME=$name" -t "$name" -f "$work/Containerfile" "$work" >/dev/null

runs=()
for a in "${tested[@]}"; do
	parts=("$kind")
	[ "$kind" != SignIn ] || parts=(SignIn SignInUpdate SignInOwn)
	if [ "$kind" = SignIn ] && grep -qE '^ +way: accounts' "$work/now/packs/$a/setup.yaml"; then parts=(Accounts AccountsUpdate); fi
	for part in "${parts[@]}"; do runs+=("$a $part"); done
	if [ -z "$kind" ] && grep -qE '^ +parts:' "$work/now/packs/$a/compose.yaml"; then runs+=("$a ShelfParts"); fi
done
for x in "${runs[@]}"; do
	read -r a part <<<"$x"
	[ "$kind" = SignIn ] || [ "$part" = ShelfParts ] || x="$a"
	echo "== $x"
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
		"${root[@]}" docker exec "$name" /it/test "$a" "$part" || code=$?
	else
		"${root[@]}" docker logs "$name"
		code=1
	fi
	"${root[@]}" docker rm -f -v "$name" >/dev/null
	case "$code" in
	0) say "$x" "passed${newer:+ with the newest images}" ;;
	75) say "$x" "not tested, a registry gave no more images"; limited=1 ;;
	*) say "$x" "FAILED${newer:+ with the newest images}"; failed=1 ;;
	esac
done
report
