#!/usr/bin/env sh
set -eu

REPO=ghcr.io/popcan-app/popcan
IMAGE="${POPCAN_IMAGE:-}"
DEVICE_IMAGE="ghcr.io/popcan-app/device:16"
AGENTS_IMAGE="ghcr.io/popcan-app/agents@sha256:5ffd3c0ffa03b6d9f1a963c1d12afcff4e1ad2940b39a3fffebb2e1cb3327720"
SHELL_IMAGE="ghcr.io/popcan-app/agents@sha256:781fa53ec18e63ea54235d5c7d61b02a6c1b2d97398231f7d0559923fa2f389b"
PINNED=localhost/popcan/pinned
DATA="${POPCAN_DATA:-/var/lib/popcan}"
LISTEN="${POPCAN_LISTEN:-:8080}"
ENGINE="${POPCAN_ENGINE:-auto}"
ZRAM_MODE="${POPCAN_ZRAM:-auto}"
ZRAM_PERCENT="${POPCAN_ZRAM_PERCENT:-150}"
SWAPFILE_SIZE="${POPCAN_SWAPFILE:-0}"
SWAPFILE_PATH="${POPCAN_SWAPFILE_PATH:-/var/lib/popcan-swapfile}"
SWAPFILE_FORCE="${POPCAN_SWAPFILE_FORCE:-0}"
NAME=popcan
BEFORE=popcan-before
CALL_PORT=20000
PAGES_PORT=8081
PROC_NET=/proc/net
USAGE="usage: install.sh [install [--git-port <port>|off] [--call-port <port>|off] [--pages-port <port>|off]|modules|uninstall [--purge]]"
UID_NONROOT=65532

LOG_MAX_SIZE=512k
LOG_MAX_FILE=2

say() { printf 'popcan: %s\n' "$*"; }
die() { printf 'popcan: %s\n' "$*" >&2; exit 1; }

wait_socket() {
	i=0
	while [ "$i" -lt 15 ]; do
		[ -S /var/run/docker.sock ] && docker info >/dev/null 2>&1 && return 0
		i=$((i + 1))
		sleep 2
	done
	return 1
}

configure_podman_common() {
	etc="${1:-/etc/containers}"
	mkdir -p "$etc/registries.conf.d"
	: >"$etc/nodocker"
	[ -f "$etc/registries.conf.d/popcan.conf" ] || cat >"$etc/registries.conf.d/popcan.conf" <<'CONF'
unqualified-search-registries = ["docker.io"]
short-name-mode = "permissive"
CONF
	write_podman_engine "$etc/containers.conf.d" "$(podman_runtime "${2:-}")"
	write_podman_log_caps "$etc/containers.conf.d"
}

# podman_runtime is runc under AppArmor: with no-new-privileges Debian's and Ubuntu's profile of crun stacks on the one of the container, and no process may signal another.
podman_runtime() {
	if [ "$(cat "${1:-/sys/module/apparmor/parameters/enabled}" 2>/dev/null)" = Y ]; then
		echo runc
	else
		echo crun
	fi
}

crun_under_apparmor() {
	engine_is_podman && [ "$(podman_runtime)" = runc ] && [ "$(podman info --format '{{.Host.OCIRuntime.Name}}' 2>/dev/null)" = crun ]
}

write_podman_engine() {
	mkdir -p "$1"
	cat >"$1/popcan-engine.conf" <<CONF
[containers]
log_driver = "k8s-file"
netns = "bridge"

[engine]
runtime = "$2"
events_logger = "file"
num_locks = 2048
force_port_listen = true

[network]
network_backend = "netavark"
firewall_driver = "nftables"
CONF
}

write_podman_log_caps() {
	mkdir -p "$1"
	cat >"$1/popcan-logs.conf" <<'CONF'
[containers]
log_size_max = 1048576

[engine]
events_logfile_max_size = "1m"
CONF
}

# merge_daemon_json adds capped json-file defaults to a daemon.json, keeping every other key; it returns 1 when it left the owner's settings alone and 2 when they are Popcan's already.
merge_daemon_json() {
	f="$1"
	want="\"log-driver\": \"json-file\", \"log-opts\": {\"max-size\": \"$LOG_MAX_SIZE\", \"max-file\": \"$LOG_MAX_FILE\"}"
	flat=""
	[ -f "$f" ] && flat="$(tr -d ' \t\r\n' <"$f")"
	if [ -z "$flat" ] || [ "$flat" = "{}" ]; then
		mkdir -p "$(dirname "$f")"
		printf '{\n  %s\n}\n' "$want" >"$f"
		return 0
	fi
	case "$flat" in
	"{"*"}") ;;
	*) return 1 ;;
	esac
	case "$flat" in
	*"$(printf '%s' "$want" | tr -d ' ')"*) return 2 ;;
	esac
	grep -Eq '"log-(driver|opts)"' "$f" && return 1
	awk -v want="$want" 'done != 1 { i = index($0, "{"); if (i > 0) { r = substr($0, i + 1); $0 = substr($0, 1, i) "\n  " want "," (r ~ /^[ \t]*$/ ? "" : "\n" r); done = 1 } } { print }' "$f" >"$f.popcan" || {
		rm -f "$f.popcan"
		return 1
	}
	cat "$f.popcan" >"$f"
	rm -f "$f.popcan"
}

write_journald_caps() {
	mkdir -p "$1"
	cat >"$1/popcan.conf" <<'CONF'
[Journal]
SystemMaxUse=3M
SystemMaxFileSize=1M
RuntimeMaxUse=3M
RuntimeMaxFileSize=1M
MaxRetentionSec=3day
CONF
}

# cap_busybox_syslog makes busybox syslogd rotate at 200 KiB with one old file, unless its options already set a size; it returns 1 when it left the file alone.
cap_busybox_syslog() {
	f="$1"
	if [ ! -f "$f" ] || ! grep -q '^SYSLOGD_OPTS=' "$f"; then
		mkdir -p "$(dirname "$f")"
		printf 'SYSLOGD_OPTS="-t -s 200 -b 1"\n' >>"$f"
		return 0
	fi
	grep -Eq "^SYSLOGD_OPTS=(.*[[:space:]\"'])?-s[[:space:]]*[0-9]" "$f" && return 1
	awk '/^SYSLOGD_OPTS=/ {
		v = substr($0, 14)
		q = substr(v, 1, 1)
		if (q == "\"" || q == "\047") {
			v = substr(v, 2)
			i = index(v, q)
			if (i > 0) v = substr(v, 1, i - 1)
		} else {
			sub(/[[:space:]].*/, "", v)
		}
		add = (v ~ /(^|[[:space:]])-b/) ? "-s 200" : "-s 200 -b 1"
		$0 = "SYSLOGD_OPTS=\"" (v == "" ? "" : v " ") add "\""
	} { print }' "$f" >"$f.popcan" || {
		rm -f "$f.popcan"
		return 1
	}
	cat "$f.popcan" >"$f"
	rm -f "$f.popcan"
}

engine_is_podman() {
	docker version 2>/dev/null | grep -qi podman
}

has_systemd() {
	[ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1
}

has_openrc_syslog() {
	[ -x /etc/init.d/syslog ] && command -v rc-service >/dev/null 2>&1
}

dockerd_line() {
	for p in $(pidof dockerd 2>/dev/null); do
		[ -r "/proc/$p/cmdline" ] || continue
		printf '%s %s\n' "$(readlink "/proc/$p/exe" 2>/dev/null)" "$(tr '\0' ' ' <"/proc/$p/cmdline")"
		return 0
	done
	return 1
}

validate_daemon_json() {
	command -v dockerd >/dev/null 2>&1 && dockerd --help 2>&1 | grep -q -- '--validate' || return 0
	dockerd --validate --config-file "$1" >/dev/null 2>&1
}

# restart_docker returns 2 when no service manager it knows runs Docker.
restart_docker() {
	if has_systemd; then
		systemctl restart docker >/dev/null 2>&1 || return 1
	elif command -v rc-service >/dev/null 2>&1 && [ -x /etc/init.d/docker ]; then
		rc-service docker restart >/dev/null 2>&1 || return 1
	else
		return 2
	fi
	wait_socket
}

restore_daemon_json() {
	if [ -f "$1.popcan-old" ]; then
		mv -f "$1.popcan-old" "$1"
	else
		rm -f "$1"
	fi
}

cap_docker_logs() {
	f="${1:-/etc/docker/daemon.json}"
	if ! line="$(dockerd_line)"; then
		say "no local dockerd; Popcan caps the logs of its own containers"
		return 0
	fi
	case " $line " in
	*/snap/*)
		say "Docker from snap keeps its own log settings; Popcan caps the logs of its own containers"
		return 0
		;;
	*" --log-driver"* | *" --log-opt"* | *" --config-file"*)
		say "dockerd's flags set its logs or its configuration file; Popcan caps the logs of its own containers"
		return 0
		;;
	esac
	rm -f "$f.popcan-old"
	[ -f "$f" ] && cp -p "$f" "$f.popcan-old"
	rc=0
	merge_daemon_json "$f" || rc=$?
	if [ "$rc" != 0 ]; then
		rm -f "$f.popcan-old"
		[ "$rc" = 1 ] && say "kept the owner's log settings in $f; Popcan caps the logs of its own containers"
		return 0
	fi
	if ! validate_daemon_json "$f"; then
		restore_daemon_json "$f"
		say "Docker refused capped log defaults in $f; it stays as it was"
		return 0
	fi
	if [ -n "$(docker ps -q 2>/dev/null)" ]; then
		rm -f "$f.popcan-old"
		say "capped Docker's default logs in $f; they apply after Docker's next restart"
		return 0
	fi
	rc=0
	restart_docker || rc=$?
	case "$rc" in
	0) rm -f "$f.popcan-old" ;;
	2)
		rm -f "$f.popcan-old"
		say "capped Docker's default logs in $f; they apply at Docker's next start"
		;;
	*)
		restore_daemon_json "$f"
		restart_docker || die "docker did not come back after capping its logs, nor with $f as it was"
		say "Docker did not start with capped log defaults; $f stays as it was"
		;;
	esac
}

write_kernel_log_script() {
	cat >"$1" <<'KERNEL'
#!/bin/sh
set -eu
umask 077
dir="${1:-/var/log/popcan}"
boot="$(tr -d '-' <"${2:-/proc/sys/kernel/random/boot_id}")"
max=262144
head=65536
now="$dir/kernel.log"
earlier="$dir/kernel.previous.log"
mkdir -p "$dir"
exec 9>"$dir/lock"
flock 9 2>/dev/null || true
take() {
	journalctl -q -k -b "$1" -o short-iso --cursor-file="$dir/cursor" >>"$2" 2>/dev/null || true
	[ "$(wc -c <"$2")" -gt "$max" ] || return 0
	{
		head -c "$head" "$2"
		printf '\n-- cut by popcan-kernel-log --\n'
		tail -c $((max - head - 64)) "$2"
	} >"$2.cut"
	mv "$2.cut" "$2"
}
was="$(cat "$dir/boot" 2>/dev/null || true)"
if [ "$was" != "$boot" ]; then
	if [ -n "$was" ]; then
		take "$was" "$now"
		mv "$now" "$earlier"
	else
		take -1 "$earlier"
	fi
	rm -f "$dir/cursor"
	echo "$boot" >"$dir/boot"
fi
take "$boot" "$now"
KERNEL
	chmod 0755 "$1"
}

write_kernel_log_unit() {
	cat >"$1" <<'UNIT'
[Unit]
Description=Keep the kernel's log of this boot and the one before for Popcan
After=systemd-journal-flush.service

[Service]
Type=oneshot
ExecStart=/usr/local/sbin/popcan-kernel-log

[Install]
WantedBy=multi-user.target
UNIT
}

keep_kernel_log() {
	mkdir -p /usr/local/sbin
	write_kernel_log_script /usr/local/sbin/popcan-kernel-log
	write_kernel_log_unit /etc/systemd/system/popcan-kernel-log.service
	systemctl daemon-reload >/dev/null 2>&1 || true
	systemctl enable popcan-kernel-log.service >/dev/null 2>&1 || true
	/usr/local/sbin/popcan-kernel-log || say "could not keep the kernel's log"
}

cap_journald() {
	keep_kernel_log
	write_journald_caps /etc/systemd/journald.conf.d
	systemctl restart systemd-journald >/dev/null 2>&1 || true
	journalctl --vacuum-size=3M --vacuum-time=3d >/dev/null 2>&1 || true
}

cap_openrc_syslog() {
	cap_busybox_syslog /etc/conf.d/syslog && rc-service syslog restart >/dev/null 2>&1 || true
}

cap_logs() {
	if engine_is_podman; then
		write_podman_log_caps /etc/containers/containers.conf.d
	else
		cap_docker_logs
	fi
	if has_systemd; then
		cap_journald
	fi
	if has_openrc_syslog; then
		cap_openrc_syslog
	fi
}

# write_server_unit starts the server at boot on Podman with systemd: podman-restart.service is off on Debian and Ubuntu and knows only the policy "always".
write_server_unit() {
	cat >"$1" <<'UNIT'
[Unit]
Description=Start Popcan's server on Podman
Wants=network-online.target podman.socket
After=network-online.target podman.socket podman-restart.service popcan-binder.service popcan-memory.service
StartLimitIntervalSec=0

[Service]
Type=oneshot
RemainAfterExit=yes
ExecCondition=/bin/sh -c '/usr/bin/podman container exists popcan || [ $$? -ne 1 ]'
ExecStart=/usr/bin/podman start popcan
ExecStop=-/usr/bin/podman stop popcan
Restart=on-failure
RestartSec=10

[Install]
WantedBy=multi-user.target
UNIT
}

server_unit=/etc/systemd/system/popcan-server.service

start_at_boot() {
	has_systemd || return 0
	if ! engine_is_podman; then
		drop_server_unit
		return 0
	fi
	write_server_unit "$server_unit"
	systemctl daemon-reload >/dev/null 2>&1 || true
	systemctl enable popcan-server.service >/dev/null 2>&1 || say "could not enable popcan-server.service: Popcan will not start after a reboot"
}

drop_server_unit() {
	[ -f "$server_unit" ] || return 0
	systemctl disable popcan-server.service >/dev/null 2>&1 || true
	rm -f "$server_unit"
	systemctl daemon-reload >/dev/null 2>&1 || true
}

has_podman_sock_service() {
	[ -f /etc/init.d/podman-sock ]
}

write_podman_sock() {
	cat >"$1" <<'INIT'
#!/sbin/openrc-run
description="Keep Podman's Docker-compatible socket open to the docker group"
supervisor=supervise-daemon
command=/usr/local/sbin/popcan-podman-sock
depend() {
	after podman
}
INIT
	chmod 0755 "$1"
}

write_podman_sock_watch() {
	cat >"$1" <<'SOCK'
#!/bin/sh
dir="${1:-/run/podman}"
link="${2:-/var/run/docker.sock}"
group="${3:-docker}"
sock="$dir/podman.sock"
while :; do
	if [ -S "$sock" ]; then
		chgrp "$group" "$dir" "$sock" && chmod 2755 "$dir" && chmod 0660 "$sock"
		[ "$(readlink "$link")" = "$sock" ] || ln -sfn "$sock" "$link"
	fi
	sleep 2
done
SOCK
	chmod 0755 "$1"
}

install_podman_sock() {
	mkdir -p /usr/local/sbin
	write_podman_sock_watch /usr/local/sbin/popcan-podman-sock
	write_podman_sock /etc/init.d/podman-sock
}

setup_podman_alpine() {
	say "installing Podman from Alpine"
	sed -i 's|^#\(https\?://.*/community\)|\1|' /etc/apk/repositories
	if [ -f /etc/rc.conf ]; then
		if grep -q '^rc_cgroup_mode=' /etc/rc.conf; then
			sed -i 's/^rc_cgroup_mode=.*/rc_cgroup_mode="unified"/' /etc/rc.conf
		else
			printf '\nrc_cgroup_mode="unified"\n' >> /etc/rc.conf
		fi
	fi
	apk add --no-cache podman podman-openrc podman-docker catatonit netavark aardvark-dns iproute2 nftables e2fsprogs-extra util-linux-misc "$(podman_runtime)" >/dev/null 2>&1 || die "installing podman failed"
	rm -rf /var/cache/apk/*
	addgroup -S docker >/dev/null 2>&1 || true
	mkdir -p /etc/conf.d
	configure_podman_common
	cat >/etc/conf.d/podman <<'CONF'
podman_opts="--time 0"
podman_uri="unix:///run/podman/podman.sock"
podman_user="root"
CONF
	install_podman_sock
	rc-update add cgroups boot >/dev/null 2>&1 || true
	rc-update add podman default >/dev/null 2>&1 || true
	rc-update add podman-sock default >/dev/null 2>&1 || true
	mkdir -p /usr/local/bin
	cat >/usr/local/bin/docker <<'WRAP'
#!/bin/sh
set -eu
out_dir=""
if [ "${1:-}" = buildx ]; then
	shift
	if [ "${1:-}" = build ]; then
		shift
		set -- build "$@"
	else
		set -- buildx "$@"
	fi
fi
if [ "${1:-}" = build ]; then
	n=$#
	i=0
	prev=""
	while [ "$i" -lt "$n" ]; do
		arg="$1"
		shift
		i=$((i + 1))
		if [ "$prev" = "--cache-from" ]; then
			case "$arg" in
			*type=*|*:*|*@*) ;;
			*) set -- "$@" --cache-from "$arg" ;;
			esac
			prev=""
			continue
		fi
		if [ "$prev" = "-o" ]; then
			case "$arg" in
			*=*)
				case "$arg" in
				*dest=*)
					d="${arg#*dest=}"
					out_dir="${d%%,*}"
					;;
				esac
				set -- "$@" -o "$arg"
				;;
			*)
				out_dir="$arg"
				set -- "$@" -o "type=local,dest=$arg"
				;;
			esac
			prev=""
			continue
		fi
		case "$arg" in
		--cache-from) prev="--cache-from" ;;
		-o|--output) prev="-o" ;;
		--load) ;;
		*) set -- "$@" "$arg" ;;
		esac
	done
	if [ "$(id -u)" != 0 ] && command -v sudo >/dev/null 2>&1 && sudo -n true >/dev/null 2>&1; then
		sudo -n /usr/bin/podman "$@"
		if [ -n "$out_dir" ] && [ -e "$out_dir" ]; then
			sudo -n chown -R "$(id -u):$(id -g)" "$out_dir"
		fi
		exit 0
	fi
fi
if [ "$(id -u)" != 0 ]; then
	exec /usr/bin/podman --url unix:///var/run/docker.sock --remote "$@"
fi
exec /usr/bin/podman "$@"
WRAP
	chmod 0755 /usr/local/bin/docker
	rc-service cgroups start >/dev/null 2>&1 || true
	rc-service podman start >/dev/null 2>&1 || true
	rc-service podman-sock start >/dev/null 2>&1 || true
	wait_socket || die "podman api did not start"
}

setup_docker_alpine() {
	say "installing Docker from Alpine"
	sed -i 's|^#\(https\?://.*/community\)|\1|' /etc/apk/repositories
	if [ -f /etc/rc.conf ]; then
		if grep -q '^rc_cgroup_mode=' /etc/rc.conf; then
			sed -i 's/^rc_cgroup_mode=.*/rc_cgroup_mode="unified"/' /etc/rc.conf
		else
			printf '\nrc_cgroup_mode="unified"\n' >> /etc/rc.conf
		fi
	fi
	apk add --no-cache docker docker-cli-compose iproute2 nftables e2fsprogs-extra util-linux-misc >/dev/null 2>&1 || die "installing docker failed"
	rm -rf /var/cache/apk/*
	rc-update add cgroups boot >/dev/null 2>&1 || true
	rc-update add docker default >/dev/null 2>&1 || true
	rc-service cgroups start >/dev/null 2>&1 || true
	rc-service docker start >/dev/null 2>&1 || true
	wait_socket || die "docker daemon did not start"
}

# mend_podman_alpine names no runtime that is not installed, because Podman would then start no container.
mend_podman_alpine() {
	install_podman_sock
	want="$(podman_runtime)"
	if command -v "$want" >/dev/null 2>&1 || apk add --no-cache "$want" >/dev/null 2>&1; then
		configure_podman_common
	else
		say "$want could not be installed; the settings of Podman stay as they are"
	fi
}

podman_engine_conf=/etc/containers/containers.conf.d/popcan-engine.conf

# apt_add installs what is missing of the named packages, also when a package source is broken.
apt_add() {
	for p in "$@"; do
		shift
		[ "$(dpkg-query -W -f='${db:Status-Status}' "$p" 2>/dev/null)" = installed ] || set -- "$@" "$p"
	done
	[ $# -gt 0 ] || return 0
	export DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=a
	apt-get update -qq >/dev/null 2>&1 || say "some package sources did not answer; trying with the others"
	apt-get install -y -qq "$@" >/dev/null 2>&1
}

# setup_podman_debian names catatonit, because tini, which comes with Docker, satisfies Podman's dependency and Podman does not run it.
setup_podman_debian() {
	apt_add podman podman-docker catatonit "$(podman_runtime)" || die "installing podman failed"
	start_podman_debian
}

start_podman_debian() {
	configure_podman_common
	if command -v systemctl >/dev/null 2>&1; then
		systemctl enable --now podman.socket >/dev/null 2>&1 || true
		systemctl try-restart podman.service >/dev/null 2>&1 || true
	fi
	[ -S /run/podman/podman.sock ] && ln -sfn /run/podman/podman.sock /var/run/docker.sock
	wait_socket || die "podman api did not start"
}

# mend_podman_debian corrects a Podman that answers. What it cannot do must not keep Popcan from being updated.
mend_podman_debian() {
	if [ -f "$podman_engine_conf" ]; then
		if apt_add podman podman-docker catatonit "$(podman_runtime)"; then
			start_podman_debian
		else
			say "Podman lacks catatonit or $(podman_runtime), which could not be installed; it stays as it is"
		fi
		return
	fi
	apt_add catatonit || say "catatonit could not be installed; without it no container of an agent or a skill starts on Podman"
	if crun_under_apparmor; then
		say "this Podman runs crun while AppArmor is on, which can keep the processes of a container from being ended; install runc and set runtime = \"runc\" under [engine] in /etc/containers/containers.conf"
	fi
}

engine_answers() {
	[ -S /var/run/docker.sock ] && command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1
}

setup_container_engine() {
	if engine_answers; then
		if has_podman_sock_service; then
			mend_podman_alpine
			rc-service podman-sock restart >/dev/null 2>&1 || true
		elif command -v apt-get >/dev/null 2>&1 && engine_is_podman; then
			mend_podman_debian
		fi
		return
	fi
	if command -v apk >/dev/null 2>&1; then
		case "$ENGINE" in
		docker) setup_docker_alpine ;;
		auto|podman) setup_podman_alpine ;;
		*) die "unknown POPCAN_ENGINE=$ENGINE (expected auto, podman, or docker)" ;;
		esac
		return
	fi
	command -v apt-get >/dev/null 2>&1 || die "container runtime is missing and this host uses neither apk nor apt-get; install Docker 24+ or Podman 5+ first"
	if [ "$ENGINE" = podman ]; then
		say "installing Podman from the distribution"
		setup_podman_debian
		return
	fi
	export DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=a
	say "installing Docker from the distribution"
	apt-get update -qq >/dev/null
	apt-get install -y -qq docker.io >/dev/null 2>&1 || die "installing docker.io failed"
	if command -v systemctl >/dev/null 2>&1; then
		systemctl enable --now docker >/dev/null 2>&1 || true
	fi
	wait_socket || die "docker daemon did not start"
}

enable_alpine_psi() {
	if [ -f /boot/limine/limine.conf ] && ! grep -q 'psi=1' /boot/limine/limine.conf; then
		sed -i '/^[[:space:]]*cmdline:/ s/$/ psi=1/' /boot/limine/limine.conf
	fi
	if [ -f /etc/default/grub ] && ! grep -q 'psi=1' /etc/default/grub; then
		sed -i 's/^GRUB_CMDLINE_LINUX_DEFAULT="/GRUB_CMDLINE_LINUX_DEFAULT="psi=1 /' /etc/default/grub
		command -v grub-mkconfig >/dev/null 2>&1 && grub-mkconfig -o /boot/grub/grub.cfg >/dev/null 2>&1 || true
	fi
	if [ -f /etc/update-extlinux.conf ] && ! grep -q 'psi=1' /etc/update-extlinux.conf; then
		sed -i 's/^default_kernel_opts="/default_kernel_opts="psi=1 /' /etc/update-extlinux.conf
		command -v update-extlinux >/dev/null 2>&1 && update-extlinux >/dev/null 2>&1 || true
	fi
}

ensure_alpine_lts() {
	say "installing linux-lts for built-in binder"
	if [ -f /etc/mkinitfs/mkinitfs.conf ]; then
		sed -i 's/ kms / /g; s/"kms /"/g; s/ kms"/"/g' /etc/mkinitfs/mkinitfs.conf
	fi
	if apk info -e linux-virt >/dev/null 2>&1; then
		apk del --no-cache linux-virt >/dev/null 2>&1 || true
	fi
	rm -rf /boot/*-virt /boot/dtbs-virt
	apk add --no-cache linux-lts >/dev/null 2>&1 || die "installing linux-lts failed"
	rm -rf /var/cache/apk/*
	[ -s /boot/vmlinuz-lts ] && [ -s /boot/initramfs-lts ] && gzip -t /boot/initramfs-lts >/dev/null 2>&1 ||
		die "linux-lts boot image check failed (check free space on /boot)"
	if [ -f /boot/limine/limine.conf ]; then
		sed -i 's/vmlinuz-virt/vmlinuz-lts/g; s/initramfs-virt/initramfs-lts/g; s/^timeout: .*/timeout: 1/' /boot/limine/limine.conf
	fi
	if [ -f /boot/grub/grub.cfg ] && command -v grub-mkconfig >/dev/null 2>&1; then
		grub-mkconfig -o /boot/grub/grub.cfg >/dev/null 2>&1 || true
	fi
	if [ -f /etc/update-extlinux.conf ] && command -v update-extlinux >/dev/null 2>&1; then
		sed -i 's/^default=.*/default=lts/' /etc/update-extlinux.conf
		update-extlinux >/dev/null 2>&1 || true
	fi
	enable_alpine_psi
	die "installed linux-lts for binder support; reboot the host and re-run install.sh"
}

# binder_driver prints what internal/binder reads from the same two files: binderfs, misc (one binder for the whole host), partial or none.
binder_driver() {
	proc="${1:-/proc}"
	if awk '/^Character devices:/ { c = 1; next } /^Block devices:/ { c = 0 } c && $2 == "binder" { f = 1 } END { exit !f }' "$proc/devices" 2>/dev/null; then
		echo binderfs
		return
	fi
	case "$(awk '$2 == "binder" || $2 == "hwbinder" || $2 == "vndbinder" { n++ } END { print n + 0 }' "$proc/misc" 2>/dev/null)" in
	3) echo misc ;;
	1 | 2) echo partial ;;
	*) echo none ;;
	esac
}

is_ubuntu() {
	(
		ID="" ID_LIKE=""
		# shellcheck disable=SC1090
		. "${1:-/etc/os-release}" 2>/dev/null || true
		case " $ID $ID_LIKE " in
		*" ubuntu "*) exit 0 ;;
		esac
		exit 1
	)
}

is_debian_cloud_kernel() {
	case "$1" in
	*deb[0-9]*-cloud-*) return 0 ;;
	*) return 1 ;;
	esac
}

no_binder() {
	kernel="$(uname -r)"
	if is_debian_cloud_kernel "$kernel"; then
		arch="$(dpkg --print-architecture)"
		die "Debian builds its cloud kernel ($kernel) without binder, which Android needs. Install the standard kernel and remove the cloud one, which GRUB would start first:
  apt-get install linux-image-$arch
  apt-get purge 'linux-image-cloud-*' 'linux-image-*-cloud-*'
then reboot the host and re-run install.sh"
	fi
	die "this kernel ($kernel) has no binder; Android needs it (CONFIG_ANDROID_BINDER_IPC or binder_linux)${1:+: $1}"
}

install_ubuntu_modules() {
	pkg="linux-modules-extra-$(uname -r)"
	say "installing $pkg for binder"
	apt-get update -qq >/dev/null 2>&1 || true
	out="$(DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=a apt-get install -y -qq "$pkg" 2>&1)" ||
		say "apt-get could not install $pkg: $(printf '%s\n' "$out" | tail -n 3)"
}

load_binder() {
	err=""
	if [ "$(binder_driver)" = none ]; then
		err="$(modprobe binder_linux 2>&1)" || true
	fi
	if [ "$(binder_driver)" = none ]; then
		if command -v apk >/dev/null 2>&1; then
			ensure_alpine_lts
		elif command -v apt-get >/dev/null 2>&1 && is_ubuntu; then
			install_ubuntu_modules
			err="$(modprobe binder_linux 2>&1)" || true
		fi
	fi
	case "$(binder_driver)" in
	binderfs)
		mkdir -p /dev/binderfs
		mountpoint -q /dev/binderfs || mount -t binder binder /dev/binderfs || true
		;;
	misc) install_binder_nodes ;;
	partial) die "binder_linux was loaded without hwbinder and vndbinder and cannot be unloaded; reboot the host and re-run install.sh" ;;
	*) no_binder "$err" ;;
	esac
}

install_binder_nodes() {
	mkdir -p /usr/local/sbin
	write_binder_script /usr/local/sbin/popcan-binder
	if has_systemd; then
		write_binder_unit /etc/systemd/system/popcan-binder.service
		systemctl daemon-reload >/dev/null 2>&1 || true
		systemctl enable popcan-binder.service >/dev/null 2>&1 || say "could not enable popcan-binder.service: the phone will not start after a reboot"
	else
		say "no systemd: run /usr/local/sbin/popcan-binder at every boot, before the container engine starts"
	fi
	/usr/local/sbin/popcan-binder || die "could not make the binder devices for the phone"
}

# A binder without binderfs is one for the whole host and trusts the caller's uid. The phone needs its nodes at 0666, so they are in a folder only root enters, and /dev/binder stays closed.
write_binder_script() {
	cat >"$1" <<BINDER
#!/bin/sh
set -eu
data='$(printf '%s' "$DATA" | sed "s/'/'\\\\''/g")'
BINDER
	cat >>"$1" <<'BINDER'
misc="${1:-/proc/misc}"
dir="${2:-/dev/popcan-binder}"
boot="${3:-/proc/sys/kernel/random/boot_id}"
record="$data/binder-nodes"
rm -rf "$dir"
rm -f "$record"
minor() { awk -v name="$1" '$2 == name { print $1; exit }' "$misc"; }
[ -n "$(minor binder)" ] || exit 0
mkdir -m 0700 "$dir"
for name in binder hwbinder vndbinder; do
	n="$(minor "$name")"
	if [ -z "$n" ]; then
		echo "popcan-binder: binder_linux has no $name" >&2
		exit 1
	fi
	mknod -m 0666 "$dir/$name" c 10 "$n"
done
[ -d "$data" ] || exit 0
new="$(mktemp "$data/.binder-nodes.XXXXXX")" &&
	echo "$(cat "$boot") 10:$(minor binder),$(minor hwbinder),$(minor vndbinder)" >"$new" &&
	chmod 0644 "$new" && mv -f "$new" "$record" ||
	echo "popcan-binder: cannot write $record, which popcan doctor reads" >&2
BINDER
	chmod 0755 "$1"
}

write_binder_unit() {
	cat >"$1" <<'UNIT'
[Unit]
Description=Binder devices for Popcan's phone, for root only
After=systemd-modules-load.service
Before=docker.service podman.service podman-restart.service

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/local/sbin/popcan-binder

[Install]
WantedBy=multi-user.target
UNIT
}

load_modules() {
	mkdir -p /etc/modprobe.d /etc/modules-load.d
	cat >/etc/modprobe.d/popcan.conf <<'CONF'
options binder_linux devices=binder,hwbinder,vndbinder
CONF
	printf 'binder_linux\nloop\ntun\nfuse\nnf_tables\nnft_masq\nnft_tproxy\nzram\n' >/etc/modules-load.d/popcan.conf
	if command -v rc-update >/dev/null 2>&1; then
		rc-update add modules boot >/dev/null 2>&1 || true
		mkdir -p /etc/local.d
		cat >/etc/local.d/popcan-binderfs.start <<'SH'
#!/bin/sh
mkdir -p /dev/binderfs
mountpoint -q /dev/binderfs || mount -t binder binder /dev/binderfs || true
SH
		chmod 0755 /etc/local.d/popcan-binderfs.start
		rc-update add local default >/dev/null 2>&1 || true
	fi
	load_binder
	if [ ! -d /proc/pressure ] && command -v apk >/dev/null 2>&1; then
		enable_alpine_psi
		die "enabled psi=1 on the kernel command line for Android lmkd; reboot the host and re-run install.sh"
	fi
	for m in loop tun fuse nf_tables nft_masq; do
		modprobe "$m" 2>/dev/null || true
	done
	modprobe nft_tproxy 2>/dev/null || say "nft_tproxy is missing: UDP routes are off"
}

memory_conf_value() {
	v="$(sed -n "s/^$2=//p" "$1" 2>/dev/null | tail -n 1)"
	case "$v" in
	auto|[0-9]|[0-9][0-9]|[0-9][0-9][0-9]) echo "$v" ;;
	*) echo "$3" ;;
	esac
}

install_popcan_memory() {
	mkdir -p /usr/local/sbin
	swappiness="$(memory_conf_value /etc/popcan-memory.conf POPCAN_SWAPPINESS auto)"
	page_cluster="$(memory_conf_value /etc/popcan-memory.conf POPCAN_PAGE_CLUSTER 0)"
	cat >/etc/popcan-memory.conf <<EOF
POPCAN_ZRAM=$ZRAM_MODE
POPCAN_ZRAM_PERCENT=$ZRAM_PERCENT
POPCAN_SWAPFILE=$SWAPFILE_SIZE
POPCAN_SWAPFILE_PATH=$SWAPFILE_PATH
POPCAN_SWAPFILE_FORCE=$SWAPFILE_FORCE
POPCAN_SWAPPINESS=$swappiness
POPCAN_PAGE_CLUSTER=$page_cluster
EOF
	chmod 0644 /etc/popcan-memory.conf
	write_memory_script /usr/local/sbin/popcan-memory
	if command -v rc-update >/dev/null 2>&1; then
		mkdir -p /etc/local.d
		cat >/etc/local.d/popcan-memory.start <<'SH'
#!/bin/sh
exec /usr/local/sbin/popcan-memory start
SH
		chmod 0755 /etc/local.d/popcan-memory.start
		rc-update add local default >/dev/null 2>&1 || true
	elif command -v systemctl >/dev/null 2>&1; then
		cat >/etc/systemd/system/popcan-memory.service <<'UNIT'
[Unit]
Description=Configure zram and optional swapfile for Popcan
After=local-fs.target

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/local/sbin/popcan-memory start
ExecStop=/usr/local/sbin/popcan-memory stop

[Install]
WantedBy=multi-user.target
UNIT
		systemctl daemon-reload >/dev/null 2>&1 || true
		systemctl enable popcan-memory.service >/dev/null 2>&1 || true
	fi
	/usr/local/sbin/popcan-memory start || say "zram setup skipped or failed"
}

write_memory_script() {
	cat >"$1" <<'MEM'
#!/bin/sh
set -eu
[ -r /etc/popcan-memory.conf ] && . /etc/popcan-memory.conf
ZRAM_MODE="${POPCAN_ZRAM:-auto}"
ZRAM_PCT="${POPCAN_ZRAM_PERCENT:-150}"
SWAP_SIZE="${POPCAN_SWAPFILE:-0}"
SWAP_PATH="${POPCAN_SWAPFILE_PATH:-/var/lib/popcan-swapfile}"
SWAP_FORCE="${POPCAN_SWAPFILE_FORCE:-0}"
SWAPPINESS="${POPCAN_SWAPPINESS:-auto}"
PAGE_CLUSTER="${POPCAN_PAGE_CLUSTER:-0}"
setup_zram() {
	case "$ZRAM_MODE" in
	0|off|false) return 0 ;;
	auto)
		if grep -q '^/dev/zram' /proc/swaps 2>/dev/null; then
			printf 'popcan-memory: zram already active, skipping\n'
			return 0
		fi
		if [ -f /sys/module/zswap/parameters/enabled ] && grep -Eq '^(Y|1)$' /sys/module/zswap/parameters/enabled; then
			printf 'popcan-memory: zswap already active, skipping zram\n'
			return 0
		fi
		;;
	esac
	if grep -q '^/dev/zram0[[:space:]]' /proc/swaps 2>/dev/null; then
		return 0
	fi
	if [ -w /sys/module/zswap/parameters/enabled ]; then
		echo N >/sys/module/zswap/parameters/enabled 2>/dev/null || true
	fi
	modprobe zram num_devices=1 2>/dev/null || true
	if [ ! -e /sys/block/zram0/disksize ] && [ -r /sys/class/zram-control/hot_add ]; then
		cat /sys/class/zram-control/hot_add >/dev/null 2>&1 || true
	fi
	[ -e /sys/block/zram0/disksize ] || return 0
	[ "$(cat /sys/block/zram0/disksize 2>/dev/null || echo 0)" = 0 ] || echo 1 >/sys/block/zram0/reset 2>/dev/null || true
	bytes="$(zram_bytes /proc/meminfo)"
	[ "${bytes:-0}" -gt 0 ] || return 0
	if [ -w /sys/block/zram0/comp_algorithm ]; then
		algos="$(cat /sys/block/zram0/comp_algorithm 2>/dev/null || true)"
		case " $algos " in
		*" zstd "* | *" [zstd] "*) echo zstd >/sys/block/zram0/comp_algorithm 2>/dev/null || true ;;
		*" lz4 "* | *" [lz4] "*) echo lz4 >/sys/block/zram0/comp_algorithm 2>/dev/null || true ;;
		esac
	fi
	echo "$bytes" >/sys/block/zram0/disksize
	mkswap /dev/zram0 >/dev/null 2>&1
	swapon -p 100 /dev/zram0
	touch /run/popcan-zram.active
}
zram_bytes() {
	mem_kb="$(awk '/^MemTotal:/ {print $2; exit}' "$1")"
	[ -n "$mem_kb" ] && [ "$mem_kb" -gt 0 ] || return 0
	echo "$((mem_kb * 1024 * ZRAM_PCT / 100))"
}
swappiness_for() {
	case "$SWAPPINESS" in
	auto) ;;
	[0-9]|[0-9][0-9]|[0-9][0-9][0-9]) echo "$SWAPPINESS"; return 0 ;;
	*) printf 'popcan-memory: POPCAN_SWAPPINESS=%s is not a number, using auto\n' "$SWAPPINESS" >&2 ;;
	esac
	grep -q '^/dev/zram' "$1" 2>/dev/null || return 0
	if awk 'NR > 1 && $1 !~ /^\/dev\/zram/ {found = 1} END {exit !found}' "$1"; then
		echo 100
	else
		echo 180
	fi
}
tune_vm() {
	if grep -q '^/dev/zram' /proc/swaps 2>/dev/null; then
		sysctl -w vm.page-cluster="$PAGE_CLUSTER" >/dev/null 2>&1 || true
	fi
	s="$(swappiness_for /proc/swaps)"
	[ -n "$s" ] || return 0
	sysctl -w vm.swappiness="$s" >/dev/null 2>&1 || sysctl -w vm.swappiness=100 >/dev/null 2>&1 || true
}
is_rotational_disk() {
	if [ -n "${POPCAN_TEST_ROTATIONAL:-}" ]; then
		[ "$POPCAN_TEST_ROTATIONAL" = 1 ]
		return
	fi
	dir="$1"
	src="$(df -P "$dir" 2>/dev/null | awk 'NR==2 {print $1}' || true)"
	bdev="$(basename "$src")"
	sysb="$(readlink -f "/sys/class/block/$bdev" 2>/dev/null || true)"
	[ -n "$sysb" ] || return 1
	rot=""
	if [ -r "$sysb/queue/rotational" ]; then
		rot="$(cat "$sysb/queue/rotational")"
	elif [ -r "${sysb%/*}/queue/rotational" ]; then
		rot="$(cat "${sysb%/*}/queue/rotational")"
	fi
	[ "$rot" = 1 ]
}
parse_mib() {
	v="$(printf '%s' "$1" | tr '[:upper:]' '[:lower:]')"
	case "$v" in
	*g) n="${v%g}"; echo "$((n * 1024))" ;;
	*m) echo "${v%m}" ;;
	*) echo "$v" ;;
	esac
}
setup_swapfile() {
	case "$SWAP_SIZE" in
	""|0|off|false) return 0 ;;
	esac
	grep -Fq "$SWAP_PATH" /proc/swaps 2>/dev/null && return 0
	sdir="$(dirname "$SWAP_PATH")"
	mkdir -p "$sdir"
	if [ "$SWAP_FORCE" != 1 ] && is_rotational_disk "$sdir"; then
		printf 'popcan-memory: skipping swapfile on rotational HDD (%s)\n' "$SWAP_PATH"
		return 0
	fi
	mib=0
	if [ "$SWAP_SIZE" = auto ]; then
		mem_kb="$(awk '/^MemTotal:/ {print $2; exit}' /proc/meminfo)"
		avail_kb="$(df -Pk "$sdir" | awk 'NR==2 {print $4}')"
		if [ "${mem_kb:-0}" -lt 6291456 ] && [ "${avail_kb:-0}" -gt 8388608 ]; then
			mib=2048
		else
			return 0
		fi
	else
		mib="$(parse_mib "$SWAP_SIZE")"
	fi
	[ "${mib:-0}" -gt 0 ] || return 0
	if [ ! -f "$SWAP_PATH" ]; then
		: >"$SWAP_PATH"
		chmod 0600 "$SWAP_PATH"
		chattr +C "$SWAP_PATH" >/dev/null 2>&1 || true
		if command -v fallocate >/dev/null 2>&1; then
			fallocate -l "${mib}M" "$SWAP_PATH" 2>/dev/null || dd if=/dev/zero of="$SWAP_PATH" bs=1M count="$mib" status=none
		else
			dd if=/dev/zero of="$SWAP_PATH" bs=1M count="$mib" status=none
		fi
	fi
	chmod 0600 "$SWAP_PATH"
	mkswap "$SWAP_PATH" >/dev/null 2>&1
	swapon -p 10 "$SWAP_PATH"
}
main() {
	if [ "${1:-start}" = stop ]; then
		[ -f "$SWAP_PATH" ] && swapoff "$SWAP_PATH" 2>/dev/null || true
		if [ -f /run/popcan-zram.active ]; then
			swapoff /dev/zram0 2>/dev/null || true
			rm -f /run/popcan-zram.active
		fi
		return 0
	fi
	setup_zram
	setup_swapfile
	tune_vm
}
main "$@"
MEM
	chmod 0755 "$1"
}

write_log_script() {
	cat >"$1" <<'LOGS'
#!/bin/sh
logs="${1:-/var/log}"
budget="${2:-2048}"
command -v journalctl >/dev/null 2>&1 && journalctl --vacuum-size=3M --vacuum-time=3d >/dev/null 2>&1
find "$logs" -xdev -type f ! -path "$logs/journal/*" ! -path "$logs/popcan/*" \( -name '*.[0-9]' -o -name '*.[0-9].log' -o -name '*.gz' -o -name '*.xz' -o -name '*.old' \) -delete 2>/dev/null
find "$logs" -xdev -type f ! -path "$logs/journal/*" ! -path "$logs/popcan/*" ! -name lastlog ! -name faillog -mtime +2 -size +0 2>/dev/null | while IFS= read -r f; do
	: >"$f"
done
list="$(mktemp)" || exit 0
find "$logs" -xdev -type f ! -path "$logs/journal/*" ! -name lastlog ! -name faillog -exec du -k {} + 2>/dev/null | sort -rn >"$list"
total="$(awk '{ s += $1 } END { print s + 0 }' "$list")"
for keep in 64 0; do
	[ "$total" -le "$budget" ] && break
	while IFS='	' read -r kb f; do
		[ "$total" -le "$budget" ] && break
		case "$f" in "$logs"/popcan/*) continue ;; esac
		[ -f "$f" ] || continue
		now="$(du -k "$f" | cut -f1)"
		[ "$now" -gt "$keep" ] || continue
		case "$keep:$f" in
		64:*.log | 64:*/messages | 64:*/syslog | 64:*/kern* | 64:*/auth* | 64:*/daemon* | 64:*/debug* | 64:*/user* | 64:*/mail* | 64:*/cron*)
			tail -c 65536 "$f" >"$f.trim" && cat "$f.trim" >"$f"
			rm -f "$f.trim"
			;;
		*) : >"$f" ;;
		esac
		total=$((total - now + $(du -k "$f" | cut -f1)))
	done <"$list"
done
rm -f "$list"
LOGS
	chmod 0755 "$1"
}

write_clean_script() {
	cat >"$1" <<'CLEAN'
#!/bin/sh
tmp="${1:-/var/tmp}"
if command -v podman >/dev/null 2>&1 && [ -S /run/podman/podman.sock ]; then
	podman image prune -f --filter until=24h >/dev/null 2>&1 || true
elif command -v docker >/dev/null 2>&1 && [ -S /var/run/docker.sock ]; then
	docker image prune -f --filter until=24h >/dev/null 2>&1 || true
	docker builder prune -f --filter until=72h >/dev/null 2>&1 || true
fi
[ -d /var/cache/apk ] && rm -rf /var/cache/apk/*
find "$tmp" -mindepth 1 -mtime +2 -delete >/dev/null 2>&1 || true
CLEAN
	chmod 0755 "$1"
}

write_timers() {
	mkdir -p "$1"
	for job in logs clean; do
		case "$job" in
		logs) what="Keep the host's logs within Popcan's caps" when=hourly ;;
		*) what="Prune Popcan's old images and temporary files" when=daily ;;
		esac
		pre=
		[ "$job" != logs ] || pre="ExecStartPre=-/usr/local/sbin/popcan-kernel-log
"
		cat >"$1/popcan-$job.service" <<UNIT
[Unit]
Description=$what

[Service]
Type=oneshot
${pre}ExecStart=/usr/local/sbin/popcan-$job
UNIT
		cat >"$1/popcan-$job.timer" <<UNIT
[Unit]
Description=$what, $when

[Timer]
OnCalendar=$when
RandomizedDelaySec=5m
Persistent=true

[Install]
WantedBy=timers.target
UNIT
	done
}

install_jobs() {
	if has_systemd; then
		mkdir -p /usr/local/sbin
		write_log_script /usr/local/sbin/popcan-logs
		write_clean_script /usr/local/sbin/popcan-clean
		write_timers /etc/systemd/system
		rm -f /etc/cron.daily/popcan-clean /etc/cron.hourly/popcan-logs
		systemctl daemon-reload >/dev/null 2>&1 || true
		systemctl enable --now popcan-logs.timer popcan-clean.timer >/dev/null 2>&1 || say "could not start the timers that cap the logs"
	elif [ -d /etc/periodic/daily ]; then
		mkdir -p /etc/periodic/hourly
		write_log_script /etc/periodic/hourly/popcan-logs
		write_clean_script /etc/periodic/daily/popcan-clean
		if command -v rc-update >/dev/null 2>&1; then
			rc-update add crond default >/dev/null 2>&1 || true
			rc-service crond start >/dev/null 2>&1 || true
		fi
	elif [ -d /etc/cron.daily ]; then
		mkdir -p /etc/cron.hourly
		write_log_script /etc/cron.hourly/popcan-logs
		write_clean_script /etc/cron.daily/popcan-clean
	else
		say "no cron or systemd: the logs outside containers are not trimmed"
	fi
}

container_exists() {
	command -v docker >/dev/null 2>&1 && docker container inspect "$1" >/dev/null 2>&1
}

server_exists() {
	container_exists "$NAME"
}

# set_server_aside keeps the container, the only record of its settings, until the new server has started.
set_server_aside() {
	trap back_out EXIT
	trap 'exit 1' HUP INT TERM PIPE
	docker rename "$NAME" "$BEFORE" && docker stop "$BEFORE" >/dev/null
}

back_out() {
	code=$?
	trap - EXIT
	trap '' HUP INT TERM PIPE
	return_server
	exit "$code"
}

# return_server gives the server set aside its name back, unless the one after it has started.
return_server() {
	container_exists "$BEFORE" || return 0
	case "$(docker inspect -f '{{.State.StartedAt}}' "$NAME" 2>/dev/null)" in
	"" | 0001-*) ;;
	*)
		docker rm -f "$BEFORE" >/dev/null || true
		return 0
		;;
	esac
	if server_exists; then
		docker rm -f "$NAME" >/dev/null || true
	fi
	docker rename "$BEFORE" "$NAME" || die "the server that was here is the container $BEFORE; name it $NAME again before you run install.sh"
	if docker start "$NAME" >/dev/null; then
		say "an update stopped halfway; the server that was here is back"
	else
		say "an update stopped halfway; the server that was here has its name back, but could not start"
	fi
}

# rerun prints the command that asks for the same server again.
rerun() {
	printf "POPCAN_LISTEN=%s POPCAN_DATA='%s' POPCAN_IMAGE=%s%s sh install.sh install%s" \
		"$LISTEN" "$DATA" "$IMAGE" "${2:+ POPCAN_TLS=1}" "${1:+ --git-port $1}${3:+ --call-port $3}${4:+ --pages-port $4}"
}

server_data() {
	docker inspect -f '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Type}} {{.Source}}{{end}}{{end}}' "$NAME"
}

# server_listen reads JSON, since the engines name the fields differently in their templates. Two addresses, or none, print nothing.
server_listen() {
	docker inspect -f '{{json .HostConfig.PortBindings}}' "$NAME" |
		sed -n 's|.*"8080/tcp":\[{"HostIp":"\([^"]*\)","HostPort":"\([1-9][0-9]*\)"}\].*|\1 \2|p' |
		awk '{ ip = NF == 2 ? $1 : ""; print (ip ~ /:/ ? "[" ip "]" : ip) ":" $NF }'
}

# keep_data takes the data directory from the server that is here, unless POPCAN_DATA names one.
keep_data() {
	[ -z "${POPCAN_DATA:-}" ] && server_exists || return 0
	was="$(server_data)" || die "cannot read the settings of the server that is here; set POPCAN_DATA"
	case "$was" in
	"bind /"*) DATA="${was#bind }" ;;
	*) die "the server that is here keeps its data in no directory of the host (${was:-no mount at /data}); set POPCAN_DATA" ;;
	esac
	say "keeping the data directory of the server that is here: POPCAN_DATA=$DATA"
}

# keep_listen does the same for the address of the panel, which must never open to more networks by itself.
keep_listen() {
	[ -z "${POPCAN_LISTEN:-}" ] && server_exists || return 0
	LISTEN="$(server_listen)" && [ -n "$LISTEN" ] || die "the server that is here does not publish its panel on one address; set POPCAN_LISTEN, for example 127.0.0.1:8080"
	say "keeping the address of the server that is here: POPCAN_LISTEN=$LISTEN"
}

server_image() {
	server_exists || return 0
	docker inspect -f '{{.Config.Image}}' "$NAME"
}

no_manifest() {
	case "$1" in
	*"manifest unknown"* | *"manifest for "*" not found"* | *"/popcan:latest: not found"*) return 0 ;;
	*) return 1 ;;
	esac
}

have_image() {
	docker image inspect "$1" >/dev/null 2>&1
}

pull_server() {
	if [ -z "$IMAGE" ]; then
		IMAGE="$(server_image)" || die "cannot read the image of the server that is here; set POPCAN_IMAGE"
		[ -z "$IMAGE" ] || say "keeping the image of the server that is here: POPCAN_IMAGE=$IMAGE"
	fi
	if [ -z "$IMAGE" ]; then
		IMAGE="$REPO:latest"
		say "pulling $IMAGE"
		out="$(docker pull -q "$IMAGE" 2>&1)" && return 0
		have_image "$IMAGE" && return 0
		no_manifest "$out" || die "cannot pull $IMAGE: $(printf '%s\n' "$out" | tail -n 1)"
		IMAGE="$REPO:main"
		say "Popcan has no release yet, so this installs $IMAGE, the newest state of development; later runs keep it until POPCAN_IMAGE names another"
	fi
	say "pulling $IMAGE"
	out="$(docker pull -q "$IMAGE" 2>&1)" || have_image "$IMAGE" || die "cannot pull $IMAGE: $(printf '%s\n' "$out" | tail -n 1)"
}

# drop_old_image removes what the server before ran, once its tag has moved on. A sidecar that still runs it keeps it; the server removes it with that sidecar.
drop_old_image() {
	[ -n "$1" ] && [ "$1" != "$(docker inspect -f '{{.Image}}' "$NAME" 2>/dev/null)" ] || return 0
	[ "$(docker image inspect -f '{{len .RepoTags}}' "$1" 2>/dev/null)" = 0 ] || return 0
	docker image rm "$1" >/dev/null 2>&1 || true
}

# pull_pinned gives an image pulled by digest the local tag the server gives it too: image prune takes images without one.
pull_pinned() {
	digest="${1##*@sha256:}"
	docker pull -q "$1" && docker tag "$1" "$PINNED:$(printf %.16s "$digest")"
}

# owner_named tells whether an image has a tag. Podman lists digests among the tags.
owner_named() {
	docker image inspect -f '{{range .RepoTags}}{{println .}}{{end}}' "$1" 2>/dev/null | grep -v -e '^<none>' -e '@' | grep -q .
}

drop_pinned() {
	docker image ls --filter "reference=$PINNED" --format '{{.ID}} {{.Repository}}:{{.Tag}}' 2>/dev/null | while read -r id tag; do
		case "$tag" in
		"$PINNED":*) docker image rm "$tag" && ! owner_named "$id" && docker image rm "$id" ;;
		esac
	done >/dev/null 2>&1
}

# every_address names IPv4 on Podman: without an address it listens on IPv6 too, where the container has none, and such connections would hang.
every_address() {
	! engine_is_podman || printf '0.0.0.0:'
}

publish_flag() {
	case "$LISTEN" in
	:*) printf '%s%s:8080' "$(every_address)" "${LISTEN#:}" ;;
	*:*) printf '%s:8080' "$LISTEN" ;;
	*) die "POPCAN_LISTEN must look like :8080 or 127.0.0.1:8080" ;;
	esac
}

valid_port() {
	case "$2" in
	*[!0-9]* | ? | ?? | ??? | ??????*) die "$1 takes a port from 1024 to 65535, or off" ;;
	esac
	[ "$2" -ge 1024 ] && [ "$2" -le 65535 ] || die "$1 takes a port from 1024 to 65535, or off"
	printf '%s' "$2"
}

# git_port prints the port for git over SSH: the one asked for, else the one the running server was installed with.
git_port() {
	case "$1" in
	"") docker inspect -f '{{with index .Config.Labels "app.popcan.git-port"}}{{.}}{{end}}' "$NAME" 2>/dev/null || true ;;
	off) ;;
	8080 | 8081) die "--git-port $1: the server itself uses this port inside its container; name another" ;;
	*) valid_port --git-port "$1" ;;
	esac
}

# call_port prints the UDP port for the sound of calls, or off: the one asked for, the one of the running server, else the default.
call_port() {
	case "$1" in
	"")
		was="$(docker inspect -f '{{with index .Config.Labels "app.popcan.call-port"}}{{.}}{{end}}' "$NAME" 2>/dev/null || true)"
		printf '%s' "${was:-$CALL_PORT}"
		;;
	off) printf off ;;
	*) valid_port --call-port "$1" ;;
	esac
}

# pages_port does the same for the TCP port of published pages.
pages_port() {
	case "$1" in
	"")
		was="$(docker inspect -f '{{with index .Config.Labels "app.popcan.pages-port"}}{{.}}{{end}}' "$NAME" 2>/dev/null || true)"
		printf '%s' "${was:-$PAGES_PORT}"
		;;
	off) printf off ;;
	*) valid_port --pages-port "$1" ;;
	esac
}

udp_taken() {
	cat "$PROC_NET/udp" "$PROC_NET/udp6" 2>/dev/null | awk -v p=":$(printf %04X "$1")" 'substr($2, length($2) - 4) == p { f = 1 } END { exit !f }'
}

tcp_taken() {
	cat "$PROC_NET/tcp" "$PROC_NET/tcp6" 2>/dev/null | awk -v p=":$(printf %04X "$1")" '$4 == "0A" && substr($2, length($2) - 4) == p { f = 1 } END { exit !f }'
}

# tls_port prints 1 when port 443 is to be published: POPCAN_TLS says so, or it is not set and the running server has it.
tls_port() {
	case "${POPCAN_TLS:-}" in
	1) printf 1 ;;
	"") ! docker inspect -f '{{range $p, $b := .HostConfig.PortBindings}}{{println $p}}{{end}}' "$NAME" 2>/dev/null | grep -qx 443/tcp || printf 1 ;;
	esac
}

valid_ipv4() {
	case "$1" in
	""|127.*|0.*|169.254.*) return 1 ;;
	esac
	printf '%s' "$1" | grep -Eq '^[0-9]{1,3}(\.[0-9]{1,3}){3}$'
}

is_bridge_iface() {
	case "$1" in
	lo|docker*|podman*|br-*|veth*|cni*|virbr*) return 0 ;;
	*) return 1 ;;
	esac
}

route_src_ipv4() {
	out="$(ip -4 route get "$1" 2>/dev/null | head -n1 || true)"
	[ -n "$out" ] || return 1
	dev="$(printf '%s' "$out" | awk '{for(i=1;i<=NF;i++) if($i=="dev"){print $(i+1); exit}}')"
	src="$(printf '%s' "$out" | awk '{for(i=1;i<=NF;i++) if($i=="src"){print $(i+1); exit}}')"
	is_bridge_iface "$dev" && return 1
	valid_ipv4 "$src" || return 1
	printf '%s' "$src"
}

detect_host_ip() {
	if command -v ip >/dev/null 2>&1; then
		gw="$(ip -4 route show default 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="via"){print $(i+1); exit}}' || true)"
		if [ -n "$gw" ] && ip="$(route_src_ipv4 "$gw")"; then
			printf '%s' "$ip"
			return
		fi
		for target in 8.8.8.8 9.9.9.9 1.1.1.1 208.67.222.222 192.0.2.1; do
			if ip="$(route_src_ipv4 "$target")"; then
				printf '%s' "$ip"
				return
			fi
		done
		ip="$(ip -4 -o addr show scope global up 2>/dev/null | awk '
			$2 !~ /^(lo|docker|podman|br-|veth|cni|virbr)/ {
				split($4, a, "/")
				if (a[1] !~ /^(127\.|0\.|169\.254\.)/) { print a[1]; exit }
			}' || true)"
		if valid_ipv4 "$ip"; then
			printf '%s' "$ip"
			return
		fi
	fi
	if command -v hostname >/dev/null 2>&1; then
		for tok in $(hostname -I 2>/dev/null || true); do
			if valid_ipv4 "$tok"; then
				printf '%s' "$tok"
				return
			fi
		done
	fi
	if command -v ifconfig >/dev/null 2>&1; then
		for tok in $(ifconfig 2>/dev/null | awk '/inet (addr:)?/ {sub("addr:", "", $2); print $2}' || true); do
			if valid_ipv4 "$tok"; then
				printf '%s' "$tok"
				return
			fi
		done
	fi
	if command -v hostname >/dev/null 2>&1; then
		for tok in $(hostname -i 2>/dev/null || true); do
			if valid_ipv4 "$tok"; then
				printf '%s' "$tok"
				return
			fi
		done
	fi
	if command -v ip >/dev/null 2>&1; then
		for target in 2001:4860:4860::8888 2620:fe::fe 2606:4700:4700::1111; do
			out="$(ip -6 route get "$target" 2>/dev/null | head -n1 || true)"
			[ -n "$out" ] || continue
			dev="$(printf '%s' "$out" | awk '{for(i=1;i<=NF;i++) if($i=="dev"){print $(i+1); exit}}')"
			src="$(printf '%s' "$out" | awk '{for(i=1;i<=NF;i++) if($i=="src"){print $(i+1); exit}}')"
			is_bridge_iface "$dev" && continue
			case "$src" in
			""|::1|fe80:*) continue ;;
			*:*)
				printf '[%s]' "$src"
				return
				;;
			esac
		done
	fi
}

setup_link() {
	link=""
	up=""
	i=0
	while [ "$i" -lt 60 ]; do
		logs="$(docker logs "$NAME" 2>&1 || true)"
		link="$(printf '%s\n' "$logs" | grep -Eo 'https?://[^ ]+/setup#[A-Za-z0-9_-]+' | tail -n1 || true)"
		[ -z "$link" ] && [ -z "$up" ] || break
		# The server prints the link before it listens, but on another stream, so the logs are read once more.
		printf '%s\n' "$logs" | grep -q 'msg=listening ' && up=1
		i=$((i + 1))
		sleep 1
	done
	if [ -z "$link" ]; then
		if [ -n "$up" ]; then
			say "the owner exists already; sign in, or run: docker exec $NAME popcan recover-link"
			return
		fi
		docker logs --tail 30 "$NAME" >&2 || true
		die "the server did not start"
	fi
	host="${LISTEN%:*}"
	if [ -z "$host" ] || [ "$host" = 0.0.0.0 ]; then
		host="$(detect_host_ip)"
	fi
	[ -n "$host" ] && link="$(printf '%s' "$link" | sed -E "s#^http://(\\[[^]]+\\]|[^/:]+)(:[0-9]+)?#http://${host}:${LISTEN##*:}#")"
	say "open this link within 24 hours to create the owner:"
	printf '  %s\n' "$link"
}

start_server() {
	publish="$1"
	git="$2"
	gid="$3"
	tls="$4"
	call="${5:-off}"
	pages="${6:-off}"
	every="$(every_address)"
	set -- -d --name "$NAME" --restart unless-stopped -p "$publish" \
		--log-driver json-file --log-opt "max-size=$LOG_MAX_SIZE" --log-opt "max-file=$LOG_MAX_FILE" \
		--cap-drop ALL --read-only --tmpfs /tmp:rw,noexec,nosuid,nodev,size=64m
	if crun_under_apparmor; then
		say "the server runs without no-new-privileges, which under crun and AppArmor would keep it from ending its own processes; with runc it gets that too"
	else
		set -- "$@" --security-opt no-new-privileges
	fi
	if [ "$tls" = 1 ]; then
		set -- "$@" -p "${every}443:443"
		engine_is_podman && set -- "$@" --sysctl net.ipv4.ip_unprivileged_port_start=443
	fi
	[ -n "$git" ] && set -- "$@" -p "$every$git:$git" --label "app.popcan.git-port=$git"
	set -- "$@" --label "app.popcan.call-port=$call"
	if [ "$call" != off ]; then
		if udp_taken "$call"; then
			say "UDP port $call is in use on this host, so calls in the browser get no sound; free it and run install.sh again, or name another with --call-port and in the panel"
		else
			set -- "$@" -p "$every$call:$call/udp"
		fi
	fi
	set -- "$@" --label "app.popcan.pages-port=$pages"
	if [ "$pages" != off ]; then
		if [ "$pages" = "${LISTEN##*:}" ] || [ "$pages" = "$git" ] || tcp_taken "$pages"; then
			say "TCP port $pages is in use on this host, so published pages have no port; free it and run install.sh again, or name another with --pages-port"
		else
			set -- "$@" -p "${publish%"${LISTEN##*:}:8080"}$pages:8081"
		fi
	fi
	if engine_is_podman && has_podman_sock_service; then
		set -- "$@" -v /run/podman:/run/podman
	else
		set -- "$@" -v /var/run/docker.sock:/var/run/docker.sock
	fi
	docker run "$@" \
		--group-add "$gid" \
		-v "$DATA:/data" \
		"$IMAGE" >/dev/null
}

# foreign_data finds what the server's user does not own. The record of popcan-binder is root's on purpose.
foreign_data() {
	find "$DATA/" -xdev ! -user "$UID_NONROOT" ! -path "$DATA/" ! -path "$DATA/lost+found" ! -path "$DATA/binder-nodes" ! -path "$DATA/.binder-nodes.*" "$@"
}

check_data() {
	[ -n "$(foreign_data | head -n 1)" ] || return 0
	[ -f "$DATA/popcan.db" ] && [ ! -L "$DATA/popcan.db" ] ||
		die "$DATA holds files the server (uid $UID_NONROOT) cannot write, such as $(foreign_data | head -n 1), and no popcan.db, so it may not be Popcan's: move them away or set POPCAN_DATA to another folder"
	odd="$(foreign_data ! -type d -links +1 -exec stat -c '%i %h' {} + | sort | uniq -c | awk '$1 != $3 { print $2; exit }')"
	[ -z "$odd" ] || die "$(foreign_data -inum "$odd" | head -n 1) belongs to another user and has a second name outside $DATA; the server (uid $UID_NONROOT) cannot write it: copy it or remove it, then run install.sh again"
}

# repair_data runs while no server does, which could swap a folder for a link to one of the host's.
repair_data() {
	n="$(foreign_data | wc -l | tr -d ' ')"
	[ "$n" != 0 ] || return 0
	foreign_data -exec chown -h "$UID_NONROOT:$UID_NONROOT" {} + || die "could not give $DATA to the server's user (uid $UID_NONROOT)"
	say "gave $n files in $DATA to the server's user (uid $UID_NONROOT), which could not write them"
}

# data_in_use also answers yes when the engine does not say. Podman's filter for volumes knows no folders of the host.
data_in_use() {
	command -v docker >/dev/null 2>&1 || return 1
	ids="$(docker ps -q 2>/dev/null)" || return 0
	[ -n "$ids" ] || return 1
	mounts="$(printf '%s\n' "$ids" | xargs docker inspect -f '{{range .Mounts}}{{println .Source}}{{end}}' 2>/dev/null)" || return 0
	printf '%s\n' "$mounts" | grep -qxF -e "${DATA%/}" -e "$(cd "$DATA" && pwd -P)"
}

mend_data() {
	first="$(foreign_data | head -n 1)"
	[ -n "$first" ] || return 0
	if data_in_use; then
		say "the server (uid $UID_NONROOT) cannot write $first and maybe more in $DATA: stop the server and run install.sh modules again, which mends that"
		return
	fi
	repair_data
}

prepare_data() {
	mkdir -p "$DATA"
	check_data
	chown "$UID_NONROOT:$UID_NONROOT" "$DATA"
	chmod 0700 "$DATA"
}

install() {
	want_git=""
	want_call=""
	want_pages=""
	while [ -n "${1:-}" ]; do
		case "$1" in
		--git-port | --call-port | --pages-port) [ -n "${2:-}" ] || die "$1 needs a port" ;;
		*) die "$USAGE" ;;
		esac
		case "$1" in
		--git-port) want_git="$2" ;;
		--call-port) want_call="$2" ;;
		*) want_pages="$2" ;;
		esac
		shift 2
	done
	git_port "$want_git" >/dev/null
	call_port "$want_call" >/dev/null
	pages_port "$want_pages" >/dev/null
	setup_container_engine
	return_server
	keep_data
	keep_listen
	publish="$(publish_flag)"
	prepare_data
	load_modules
	install_popcan_memory
	cap_logs
	install_jobs
	git="$(git_port "$want_git")"
	call="$(call_port "$want_call")"
	pages="$(pages_port "$want_pages")"
	gid="$(stat -Lc %g /var/run/docker.sock)"
	tls="$(tls_port)"
	pull_server
	old=""
	if server_exists; then
		old="$(docker inspect -f '{{.Image}}' "$NAME" 2>/dev/null || true)"
		say "replacing the running server (data in $DATA stays)"
		set_server_aside
	fi
	repair_data
	start_server "$publish" "$git" "$gid" "$tls" "$call" "$pages" || die "the server did not start; once that is mended run: $(rerun "$git" "$tls" "$want_call" "$want_pages")"
	trap - EXIT HUP INT TERM PIPE
	if container_exists "$BEFORE"; then
		docker rm -f "$BEFORE" >/dev/null || say "could not remove the container $BEFORE of the server before"
	fi
	start_at_boot
	drop_old_image "$old"
	setup_link
	docker exec "$NAME" popcan doctor || true
	if ! docker image inspect "$DEVICE_IMAGE" >/dev/null 2>&1; then
		say "pulling $DEVICE_IMAGE in the background so the first device starts sooner"
		nohup docker pull -q "$DEVICE_IMAGE" >/dev/null 2>&1 &
	fi
	if ! docker image inspect "$AGENTS_IMAGE" >/dev/null 2>&1; then
		(trap '' HUP; pull_pinned "$AGENTS_IMAGE") >/dev/null 2>&1 &
	fi
}

purge_paths() {
	printf '%s\n' /etc/modprobe.d/popcan.conf /etc/modules-load.d/popcan.conf \
		/etc/local.d/popcan-binderfs.start /etc/local.d/popcan-memory.start \
		/etc/systemd/system/popcan-binder.service /usr/local/sbin/popcan-binder /dev/popcan-binder \
		"$server_unit" \
		/etc/systemd/system/popcan-memory.service /etc/popcan-memory.conf \
		/etc/periodic/hourly/popcan-logs /etc/periodic/daily/popcan-clean \
		/etc/cron.hourly/popcan-logs /etc/cron.daily/popcan-clean \
		/usr/local/sbin/popcan-logs /usr/local/sbin/popcan-clean \
		/etc/systemd/system/popcan-logs.service /etc/systemd/system/popcan-logs.timer \
		/etc/systemd/system/popcan-clean.service /etc/systemd/system/popcan-clean.timer \
		/etc/containers/containers.conf.d/popcan-logs.conf /etc/containers/containers.conf.d/popcan-engine.conf \
		/etc/systemd/journald.conf.d/popcan.conf \
		/etc/systemd/system/popcan-kernel-log.service /usr/local/sbin/popcan-kernel-log /var/log/popcan
}

uninstall() {
	purge="${1:-}"
	return_server
	if [ "$purge" = --purge ] || (keep_data) >/dev/null 2>&1; then
		keep_data
	fi
	[ -n "$IMAGE" ] || IMAGE="$(server_image)" || true
	listen="$(server_exists && server_listen || true)"
	drop_server_unit
	docker rm -f "$NAME" >/dev/null 2>&1 || true
	tunnel="$(docker ps -aq --filter label=app.popcan.tunnel)" || true
	extra_images="$(for l in app.popcan.tunnel.role=helper app.popcan.voice; do docker ps -a --filter "label=$l" --format '{{.Image}}'; done)" || true
	docker ps -aq --filter label=app.popcan.tunnel.role=helper | xargs -r docker rm -f -v >/dev/null
	docker ps -aq --filter label=app.popcan.tunnel | xargs -r docker rm -f -v >/dev/null
	docker ps -aq --filter label=app.popcan.voice | xargs -r docker rm -f -v >/dev/null
	docker ps -aq --filter label=app.popcan.role=sidecar | xargs -r docker rm -f -v >/dev/null
	docker ps -aq --filter label=app.popcan.device | xargs -r docker rm -f -v >/dev/null
	docker ps -aq --filter label=app.popcan.agent | xargs -r docker rm -f -v >/dev/null
	docker ps -aq --filter label=app.popcan.runner | xargs -r docker rm -f -v >/dev/null
	if [ "$purge" = --purge ]; then
		docker volume ls -q --filter label=app.popcan.device | xargs -r docker volume rm >/dev/null
		docker volume ls -q --filter label=app.popcan.agent | xargs -r docker volume rm >/dev/null
		docker volume ls -q --filter label=app.popcan.voice | xargs -r docker volume rm >/dev/null
		for network in popcan-devices popcan-uplink popcan-agents popcan-voice; do
			docker network rm "$network" >/dev/null 2>&1 || true
		done
		drop_pinned || true
		for image in "${IMAGE:-$REPO:latest}" "$REPO:main" "$DEVICE_IMAGE" "$AGENTS_IMAGE" "$SHELL_IMAGE" $extra_images; do
			docker image rm "$image" >/dev/null 2>&1 || true
		done
		[ -x /usr/local/sbin/popcan-memory ] && /usr/local/sbin/popcan-memory stop >/dev/null 2>&1 || true
		if command -v systemctl >/dev/null 2>&1; then
			for unit in popcan-memory.service popcan-binder.service popcan-kernel-log.service popcan-logs.timer popcan-clean.timer; do
				systemctl disable --now "$unit" >/dev/null 2>&1 || true
			done
		fi
		purge_paths | xargs rm -rf
		if command -v systemctl >/dev/null 2>&1; then
			systemctl daemon-reload >/dev/null 2>&1 || true
		fi
		rm -rf "$DATA" "$SWAPFILE_PATH"
		[ -f /etc/local.d/lima-memory.start ] || rm -f /usr/local/sbin/popcan-memory
		say "removed the server, the phone with its data, external agents with their sign-in, $DATA and the module settings"
	else
		say "removed the server and the phone and agent containers; $DATA, the phone's data volume and the agents' sign-in stay (uninstall --purge removes them)"
		if [ "$DATA" != /var/lib/popcan ] || [ "${listen:-:8080}" != :8080 ]; then
			say "to install or purge it later, run install.sh with POPCAN_DATA='$DATA'${listen:+ POPCAN_LISTEN=$listen}: without the server nothing remembers them"
		fi
	fi
	[ -z "$tunnel" ] || say "the tunnel and its DNS records stay in your Cloudflare account: delete them there. Next time disconnect the tunnel in the panel first"
}

main() {
	[ "$(id -u)" = 0 ] || die "run as root (sudo sh install.sh)"
	case "${1:-install}" in
	install)
		[ $# = 0 ] || shift
		install "$@"
		;;
	--git-port | --call-port | --pages-port) install "$@" ;;
	modules)
		return_server
		keep_data
		prepare_data
		mend_data
		load_modules
		;;
	uninstall) uninstall "${2:-}" ;;
	*) die "$USAGE" ;;
	esac
}

main "$@"
