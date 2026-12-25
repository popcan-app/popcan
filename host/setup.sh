#!/bin/sh
# Makes a fresh Alpine 3.25 the machine Popcan runs on: one run, one restart, then the server is up.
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

# install_files brings Popcan's files up to date and keeps the owner's settings.
install_files() {
	cp -R "$here/root/." "$1/"
	[ -e "$1/etc/conf.d/popcan" ] || cp "$here/popcan.conf" "$1/etc/conf.d/popcan"
}

main() {
	[ "$(id -u)" = 0 ] || die "run as root"
	check_system
	check_fresh ""
	say "installing the packages"
	install_packages ""
	install_files ""
	: >/etc/containers/nodocker
	addgroup -S docker 2>/dev/null || true
	sed -i '/^rc_cgroup_mode=/d' /etc/rc.conf
	echo 'rc_cgroup_mode="unified"' >>/etc/rc.conf
	rc-update -q add cgroups boot
	rc-update -q add modules boot
	for s in podman podman-sock crond local; do rc-update -q add "$s" default; done
	boot_options ""
	if ! kernel_ready /proc || [ ! -d "/lib/modules/$(uname -r)" ]; then
		cp "$here/first.start" /etc/local.d/popcan-first.start
		chmod 0755 /etc/local.d/popcan-first.start
		sync
		say "restarting now; the server starts by itself and writes its link to the console and to /var/log/popcan-setup.log"
		nohup sh -c 'sleep 3; reboot' >/dev/null 2>&1 &
		exit 0
	fi
	! rc-service -q sshd status >/dev/null 2>&1 || rc-service -q sshd reload
	rc-service -q modules restart
	/usr/local/sbin/popcan-memory
	rc-service -q crond start
	rc-service -q syslog restart # and crond with it
	rc-service -q podman restart
	rc-service -q podman-sock restart
	exec /usr/local/sbin/popcan-server
}

main "$@"
