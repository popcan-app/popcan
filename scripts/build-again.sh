#!/usr/bin/env bash
# Runs a build of an image, and again after 10, 30 and 60 seconds when only a registry was at fault: it answered 5xx or not in
# time. A step of the build that fails ends it at once. Usage: scripts/build-again.sh <command and arguments>
set -euo pipefail
said="$(mktemp)"
trap 'rm -f "$said"' EXIT

registry() {
	local lines
	! grep -qiE 'did not complete successfully|while running runtime|building at STEP "RUN|executor failed running|returned a non-zero code' "$said" || return 1
	# What a step says stands after its number and seconds.
	lines="$(grep -vE '^(#[0-9]+ )?[0-9]+\.[0-9]+ ' "$said" | grep -iE 'error|failed' | grep -iE 'https://|docker://|registry|manifest|blob|failed to (solve|resolve|copy)' || true)"
	grep -qiE '\b5[0-9]{2} (bad gateway|service unavailable|gateway time-?out|internal server error)|\b(status|code)( code)?:? 5[0-9]{2}\b|i/o timeout|handshake timeout|deadline ?exceeded|client\.timeout exceeded|connection (reset by peer|timed out)' <<<"$lines"
}

for pause in 10 30 60 ""; do
	status=0
	{ "$@" 2>&1 >&3 | tee "$said" >&2; } 3>&1 || status=$?
	[ "$status" != 0 ] || exit 0
	if [ -z "$pause" ] || ! registry; then
		exit "$status"
	fi
	echo "build-again: a registry did not answer as it should; the build begins again in $pause s" >&2
	sleep "$pause"
done
