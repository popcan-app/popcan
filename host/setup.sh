#!/bin/sh
# Makes a fresh Alpine 3.25 the machine Popcan runs on: one run, one restart, then the server is up.
# setup.sh --helper makes it a machine that helps a Popcan elsewhere; popcan-join then takes it there.
set -eu
umask 022
here="$(cd "$(dirname "$0")" && pwd)"

say() { printf 'popcan: %s\n' "$*"; }
die() { say "$*" >&2; exit 1; }

check_system() {
	# shellcheck disable=SC1090
	case "$(. "${1:-/etc/os-release}"; echo "$ID $VERSION_ID")" in
	"alpine 3.25" | "alpine 3.25."*) ;;
	*) die "this needs a machine of its own with a fresh Alpine 3.25" ;;
	esac
}

check_fresh() {
	[ ! -e "$1/etc/conf.d/popcan" ] || return 0
	[ ! -e "$1/etc/init.d/docker" ] && [ ! -e "$1/usr/local/sbin/popcan-memory" ] && [ ! -e "$1/var/lib/popcan/popcan.db" ] ||
		die "this machine already has Docker or a Popcan; use a fresh one and move there with a backup"
}

# boot_options asks the kernel for the memory pressure figures Android needs and shortens the boot menu.
boot_options() {
	f="$1/boot/limine/limine.conf"
	if [ -f "$f" ]; then
		sed -i.old -e 's/vmlinuz-virt/vmlinuz-lts/g; s/initramfs-virt/initramfs-lts/g' -e '/^timeout:/d' \
			-e '/psi=1/!s/^\([[:space:]]*cmdline:.*\)$/\1 psi=1/' "$f"
		{ echo 'timeout: 1'; cat "$f"; } >"$f.new"
		mv "$f.new" "$f"
		rm -f "$f.old"
	fi
	f="$1/etc/default/grub"
	if [ -f "$f" ]; then
		sed -i.old -e '/psi=1/!s/^GRUB_CMDLINE_LINUX_DEFAULT="/&psi=1 /' -e 's/^GRUB_TIMEOUT=.*/GRUB_TIMEOUT=1/' "$f"
		rm -f "$f.old"
		grub-mkconfig -o "$1/boot/grub/grub.cfg"
	fi
	f="$1/etc/update-extlinux.conf"
	if [ -f "$f" ]; then
		sed -i.old -e '/psi=1/!s/^default_kernel_opts="/&psi=1 /' -e 's/^default=.*/default=lts/' -e 's/^timeout=.*/timeout=1/' "$f"
		rm -f "$f.old"
		update-extlinux
	fi
}

kernel_ready() {
	[ -d "$1/pressure" ] && awk '$2 == "binder" || $2 == "rust_binder" { f = 1 } END { exit !f }' "$1/devices"
}

install_packages() {
	sed -i.old -E '/\/edge\//!s|^#(https?://.*/community)|\1|' "$1/etc/apk/repositories"
	rm -f "$1/etc/apk/repositories.old"
	virtual=
	if apk info -e linux-virt >/dev/null 2>&1; then
		virtual=linux-firmware-none
		sed -i.old 's/ kms / /; s/"kms /"/; s/ kms"/"/' "$1/etc/mkinitfs/mkinitfs.conf"
		rm -f "$1/etc/mkinitfs/mkinitfs.conf.old"
		apk del --no-cache linux-virt
		rm -rf "$1"/boot/*-virt "$1/boot/dtbs-virt"
	fi
	! apk info -e linux-firmware-none >/dev/null 2>&1 || virtual=linux-firmware-none
	# Device trees are for boards; in the small /boot of a virtual machine they leave no room for the next kernel.
	[ -z "$virtual" ] || rm -rf "$1/boot/dtbs-lts"
	{ cat "$here/packages"; echo "$virtual"; } | xargs apk add --no-cache -u ||
		die "the packages could not be installed; do not restart this machine, run setup.sh again"
	[ -s "$1/boot/vmlinuz-lts" ] && [ -s "$1/boot/initramfs-lts" ] ||
		die "the kernel is not in /boot; make space there, then run setup.sh again before any restart"
	[ -z "$virtual" ] || rm -rf "$1/boot/dtbs-lts"
}

# machine_kind answers pc for a computer or notebook, server for a rack or a virtual machine, and nothing when it cannot
# tell. Whatever starts Popcan inside of another system writes MACHINE itself.
machine_kind() {
	d="$1/sys/class/dmi/id"
	case "$(cat "$d/product_name" 2>/dev/null || true)" in
	VirtualBox) echo pc; return ;;
	"Virtual Machine") return ;; # Hyper-V, on a PC as well as in a data centre
	esac
	case "$(cat "$d/chassis_type" 2>/dev/null || true)" in
	[3-9] | 1[03456] | 3[012] | 3[56]) echo pc ;;
	1 | 17 | 2[3589]) echo server ;;
	esac
}

# install_files brings Popcan's files up to date and keeps the owner's settings.
install_files() {
	cp -R "$here/root/." "$1/"
	rm -f "$1/etc/periodic/daily/popcan-clean"
	[ ! -e "$1/etc/conf.d/popcan" ] || return 0
	cp "$here/${2:-popcan}.conf" "$1/etc/conf.d/popcan"
	kind="$(machine_kind "$1")"
	[ -z "$kind" ] || sed -i.old "s/^MACHINE=$/MACHINE=$kind/" "$1/etc/conf.d/popcan"
	rm -f "$1/etc/conf.d/popcan.old"
}

# check_role keeps a server from becoming a helper by a slip, and the other way round.
check_role() {
	[ -e "$1/etc/conf.d/popcan" ] || return 0
	is=popcan
	! grep -qx 'ROLE=helper' "$1/etc/conf.d/popcan" || is=helper
	[ "$is" = "$2" ] || die "this machine is set up as a $([ "$is" = helper ] && echo "helper; run setup.sh --helper" || echo "server; a helper needs a machine of its own")"
}

# engine_state is what Podman reads when it starts. It holds a container's start and calls to the phone back while it
# restarts, so it only does when this changed.
engine_state() {
	{
		apk info -v 2>/dev/null | grep -E '^(podman|crun|catatonit|netavark|aardvark-dns|conmon)-' || true
		cat "$1/etc/conf.d/podman" "$1"/etc/containers/*.conf "$1"/etc/containers/*.conf.d/* 2>/dev/null || true
	} | sha256sum
}

# engine_changed compares with the state Podman was last started with. Without that note it was started at boot.
engine_changed() { [ "$(engine_state "$1")" != "$(cat "$1/run/popcan-engine" 2>/dev/null)" ]; }

# apps_state is what the engine of server apps reads when it starts.
apps_state() {
	engine_state "$1"
	cat "$1/etc/popcan/apps.conf" 2>/dev/null || true
}

# renew_apps brings the ground of server apps up to date. They go on running unless their engine changed: $2 is its
# state from before.
renew_apps() {
	rc-service -q popcan-apps-ground start
	"$1/usr/local/sbin/popcan-apps" ground
	[ "$(apps_state "$1")" = "$2" ] || ! rc-service -q popcan-apps status >/dev/null 2>&1 || rc-service -q popcan-apps restart
}

main() {
	[ "$(id -u)" = 0 ] || die "run as root"
	role=popcan
	case "${1:-}" in
	"") ;;
	--helper) role=helper ;;
	*) die "usage: setup.sh [--helper]" ;;
	esac
	check_system
	check_fresh ""
	check_role "" "$role"
	[ -e /run/popcan-engine ] || engine_state "" >/run/popcan-engine
	apps_before="$(apps_state "")"
	say "step 1 of 3: installing the packages"
	"$here/root/usr/local/sbin/popcan-still" $$ &
	still=$!
	trap 'kill "$still" 2>/dev/null || true' EXIT
	install_packages ""
	say "step 2 of 3: getting the system ready"
	install_files "" "$role"
	: >/etc/containers/nodocker
	addgroup -S docker 2>/dev/null || true
	sed -i '/^rc_cgroup_mode=/d' /etc/rc.conf
	echo 'rc_cgroup_mode="unified"' >>/etc/rc.conf
	rc-update -q add cgroups boot
	rc-update -q add modules boot
	rc-update -q add sysctl boot
	for s in podman podman-sock crond local popcan-apps-ground popcan-wishes; do rc-update -q add "$s" default; done
	boot_options ""
	if ! kernel_ready /proc || [ ! -d "/lib/modules/$(uname -r)" ]; then
		cp "$here/first.start" /etc/local.d/popcan-first.start
		chmod 0755 /etc/local.d/popcan-first.start
		sync
		if [ "$role" = helper ]; then
			say "restarting now; after that run popcan-join here with the code from the panel"
		else
			say "restarting now; step 3 of 3, the download of the server, begins by itself, and its link comes to the console and to /var/log/popcan-setup.log"
		fi
		kill "$still" 2>/dev/null || true
		nohup sh -c 'sleep 3; reboot' >/dev/null 2>&1 &
		exit 0
	fi
	! rc-service -q sshd status >/dev/null 2>&1 || rc-service -q sshd reload
	rc-service -q modules restart
	rc-service -q sysctl restart
	/usr/local/sbin/popcan-memory
	renew_apps "" "$apps_before"
	rc-service -q crond start
	rc-service -q syslog restart # and crond with it
	if engine_changed "" || ! rc-service -q podman status >/dev/null 2>&1; then
		rc-service -q podman restart
		engine_state "" >/run/popcan-engine
	fi
	rc-service -q podman-sock restart
	if [ "$role" != helper ]; then
		rc-service -q popcan-wishes restart
		say "step 3 of 3: downloading and starting the server"
		kill "$still" 2>/dev/null || true
		exec /usr/local/sbin/popcan-server
	fi
	# popcan-wishes runs popcan-server too, and two at once would mix up the containers.
	rc-service -q popcan-wishes stop || true
	failed=0
	/usr/local/sbin/popcan-server || failed=1
	rc-service -q popcan-wishes start
	exit "$failed"
}

main "$@"
