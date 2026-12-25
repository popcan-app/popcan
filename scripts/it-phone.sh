#!/usr/bin/env bash
# Runs every integration test that boots a phone, on a Linux host with binder and Docker that runs no Popcan. The tests run
# on the host itself, which has an address in the phone's closed network with Docker and none with Podman. Builds this checkout's image and the probe app of the device repository unless
# POPCAN_IT_SIDECAR_IMAGE and POPCAN_IT_PROBE_APK name them; the probe app builds on amd64 or with its emulation (qemu-user). Usage: scripts/it-phone.sh [pattern of tests]
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
names='Conformance BootAndDrive StartAfterTheBinderMajorMoved DeviceScreens RoutedApp RunsQueueOnOneApp CheckpointRepairAndResume AgentProfilesTraffic'
phone="TestIT(${names// /|})"
tests="${1:-^$phone\$}"
device="${DEVICE_DIR:-../device}"
export POPCAN_IT_DOCKER_SOCKET="${POPCAN_IT_DOCKER_SOCKET:-/var/run/docker.sock}"
export POPCAN_IT_OUTSIDE_ADDR="${POPCAN_IT_OUTSIDE_ADDR:-198.51.100.77}"
link=popcan-it-out
made=""
port_start=""

fail() { echo "it-phone: $*" >&2; exit 1; }
as_root() { if [ "$(id -u)" = 0 ]; then "$@"; else sudo "$@"; fi; }

passed() {
	local log="$1" name
	shift
	for name; do
		grep -q -- "^--- PASS: TestIT$name " "$log" || fail "TestIT$name did not run or did not pass"
	done
}
if [ "${1:-}" = --passed ]; then
	shift
	passed "$@"
	exit
fi

[ "$(uname -s)" = Linux ] || fail "run it on a Linux host: the tests reach the phone at its address on Docker's network"
grep -qwE '(rust_)?binder' /proc/devices || fail "no binder here; on Ubuntu run: sudo modprobe binder_linux"
if [ -n "$(docker ps -aq --filter 'name=^popcan$')$(docker ps -aq --filter label=app.popcan.device)$(docker volume ls -q --filter label=app.popcan.device)" ]; then
	fail "this host has a Popcan or a phone's data, and the tests use and remove a phone of the same name; use another host"
fi

work="$(mktemp -d)"
cleanup() {
	docker ps -aq --filter label=app.popcan.role=sidecar | xargs -r docker rm -f -v >/dev/null || true
	docker ps -aq --filter label=app.popcan.device | xargs -r docker rm -f -v >/dev/null || true
	docker volume ls -q --filter label=app.popcan.device | xargs -r docker volume rm >/dev/null || true
	docker network rm popcan-it popcan-it-uplink >/dev/null 2>&1 || true
	[ -z "$port_start" ] || as_root sysctl -q -w "net.ipv4.ip_unprivileged_port_start=$port_start" || true
	[ -z "$made" ] || as_root ip link del "$link" || true
	rm -rf "$work"
}
trap cleanup EXIT

arch="$(docker version -f '{{.Server.Arch}}')"
if [ -z "${POPCAN_IT_SIDECAR_IMAGE:-}" ]; then
	export POPCAN_IT_SIDECAR_IMAGE=popcan:it
	docker buildx build --load -f images/popcan/Dockerfile --cache-from "type=registry,ref=ghcr.io/popcan-app/popcan:cache-$arch" -t "$POPCAN_IT_SIDECAR_IMAGE" .
fi
if [ -z "${POPCAN_IT_PROBE_APK:-}" ]; then
	[ -f "$device/apps/probe/AndroidManifest.xml" ] || fail "no checkout of popcan-app/device at $device; clone it, set DEVICE_DIR or set POPCAN_IT_PROBE_APK"
	docker buildx build --target probe --cache-from "type=registry,ref=ghcr.io/popcan-app/device:cache-16-$arch" -o "$work" "$device"
	export POPCAN_IT_PROBE_APK="$work/probe.apk"
fi
if ! ip -o addr show to "$POPCAN_IT_OUTSIDE_ADDR" | grep -q .; then
	as_root ip link add "$link" type dummy
	made=1
	as_root ip addr add "$POPCAN_IT_OUTSIDE_ADDR/32" dev "$link"
	as_root ip link set "$link" up
fi
if [ "$(id -u)" != 0 ] && [ "$(sysctl -n net.ipv4.ip_unprivileged_port_start)" -gt 443 ]; then
	port_start="$(sysctl -n net.ipv4.ip_unprivileged_port_start)"
	as_root sysctl -q -w net.ipv4.ip_unprivileged_port_start=443
fi

status=0
"${GO:-go}" test -tags 'it network' -count=1 -p 1 -v -timeout 60m -run "$tests" ./internal/devices/docker ./internal/app 2>&1 | tee "$work/log" || status=$?
if grep -E -- "^--- SKIP: $phone " "$work/log"; then
	fail "a test of the phone was skipped"
fi
if [ "$status" = 0 ] && [ $# = 0 ]; then
	# shellcheck disable=SC2086
	passed "$work/log" $names
fi
exit $status
