#!/usr/bin/env bash
# Tries the disks of host/ in a virtual machine of its own, with virtual disks that are files: host-disks.sh <new folder>.
# Needs Linux on amd64 with KVM, qemu-system-x86, qemu-utils, genisoimage and python3. The machine is set up by
# host/setup.sh without the server; this script writes the wishes in its place. It ends with the first thing that is wrong.
# host-disks.sh <new folder> <archive> puts the built image of Popcan from this archive (docker save, also with gzip) on the
# machine and goes through host-disks-server.sh instead: the same disks by the operations of the panel, with an app, a phone,
# backups and another kernel. That also needs curl and jq. With "apps" after the archive it goes through host-disks-apps.sh:
# apps and a storage that lie on a second disk. All three can run at the same time.
# host-disks.sh <folder> ssh <command> enters the machine while it is there, and KEEP=1 leaves it running at the end.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
dir="$1"
image=https://dl-cdn.alpinelinux.org/alpine/v3.25/releases/cloud/alpine-3.25.1-x86_64-cloudinit-r0.qcow2
digest=4d63904efaf98fa2ac46b15a5ba5260e961e8638c328705ff410aa7246211d4c68c91b736d2a442b562cf3521ea7428b107a08d97b7de60db2610db8fd5bf641
server=
part="${3:-}"
port=2364
panel=2366
memory=4096
main=20G
top=/var/lib/popcan-disks
none=00000000-0000-4000-8000-000000000000

in_vm() { ssh -q -i "$dir/key" -p "$port" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=5 -o ServerAliveInterval=10 root@127.0.0.1 "$@" </dev/null; }
if [ "${2:-}" = ssh ]; then
	shift 2
	[ ! -f "$dir/port" ] || port="$(cat "$dir/port")"
	in_vm "$@"
	exit
fi
if [ -n "${2:-}" ]; then
	server="$(realpath "$2")"
	port=2365
	memory=10240
	main=60G
	[ "$part" != apps ] || port=2367 panel=2368
fi
[ -w /dev/kvm ] || { echo "host-disks: no KVM here" >&2; exit 1; }
[ ! -e "$dir" ] || { echo "host-disks: $dir is there already" >&2; exit 1; }
mkdir -p "$dir/host"
dir="$(cd "$dir" && pwd)"
echo "$port" >"$dir/port"

fail() {
	echo "host-disks: $*" >&2
	{ in_vm 'cat /run/popcan-host/disks; tail -n 40 /var/log/popcan-disks.log' || tail -n 40 "$dir/console.log"; } >&2 || true
	exit 1
}
step() { printf '== %s\n' "$*"; }

# boot starts the machine, with the drives that at_start named.
cold=()
boot() {
	rm -f "$dir/monitor"
	qemu-system-x86_64 -name popcan-host-disks -machine q35 -enable-kvm -cpu host -smp 4 -m "$memory" -display none -daemonize -pidfile "$dir/pid" \
		-serial "file:$dir/console.log" -monitor "unix:$dir/monitor,server,nowait" \
		-drive "file=$dir/main.qcow2,if=none,id=main,discard=unmap" -device virtio-blk-pci,drive=main,bootindex=1 \
		-drive "file=$dir/seed.iso,if=virtio,format=raw,readonly=on" -device virtio-scsi-pci,id=scsi -device qemu-xhci,id=xhci,p2=8,p3=8 \
		-device pcie-root-port,id=port1,chassis=1,slot=1 \
		-nic "user,model=virtio,hostfwd=tcp:127.0.0.1:$port-:22${server:+,hostfwd=tcp:127.0.0.1:$panel-:8080}" "${cold[@]}"
	cold=()
	up
}
up() {
	for _ in $(seq 150); do
		! in_vm true 2>/dev/null || return 0
		sleep 2
	done
	fail "the machine does not come up"
}
gone() {
	for _ in $(seq 120); do
		kill -0 "$1" 2>/dev/null || return 0
		sleep 1
	done
	return 1
}
off() {
	pid="$(cat "$dir/pid")"
	in_vm poweroff || true
	gone "$pid" || fail "the machine does not turn off"
}
end() {
	[ -n "${KEEP:-}" ] || [ ! -f "$dir/pid" ] || kill -9 "$(cat "$dir/pid")" 2>/dev/null || true
}
trap end EXIT

monitor() {
	python3 - "$dir/monitor" "$1" <<'PY'
import socket, sys
s = socket.socket(socket.AF_UNIX); s.settimeout(10); s.connect(sys.argv[1])
def prompt():
    b = b""
    while not b.endswith(b"(qemu) "): b += s.recv(4096)
    return b
prompt(); s.sendall(sys.argv[2].encode() + b"\n")
out = prompt().decode(errors="replace")
if "rror" in out: sys.exit(out)
PY
}
made=0
# plug DISK scsi|usb|nvme SERIAL puts the file DISK.raw in.
plug() {
	made=$((made + 1))
	monitor "drive_add 0 if=none,id=n$made,format=raw,file=$dir/$1.raw,discard=unmap"
	case "$2" in
	scsi) monitor "device_add scsi-hd,id=$1,bus=scsi.0,drive=n$made${3:+,serial=$3}" ;;
	nvme) monitor "device_add nvme,id=$1,bus=port1,drive=n$made,serial=$3" ;;
	usb) monitor "device_add usb-storage,id=$1,bus=xhci.0,drive=n$made${3:+,serial=$3}" ;;
	esac
}
# at_start DISK scsi|usb SERIAL has it in at the next start of the machine, in the order of the calls.
at_start() {
	made=$((made + 1))
	cold+=(-drive "if=none,id=n$made,format=raw,file=$dir/$1.raw,discard=unmap")
	case "$2" in
	scsi) cold+=(-device "scsi-hd,id=$1,bus=scsi.0,drive=n$made,serial=$3") ;;
	usb) cold+=(-device "usb-storage,id=$1,bus=xhci.0,drive=n$made,serial=$3") ;;
	esac
}
pull() { monitor "device_del $1"; }
disk() { rm -f "$dir/$1.raw"; truncate -s "${2:-8G}" "$dir/$1.raw"; }
# sum tells whether anything was written to a disk or taken from it. Only what the file holds is read, since most of it is empty.
sum() {
	sync "$dir/$1.raw"
	python3 - "$dir/$1.raw" <<'PY'
import hashlib, os, sys
f = os.open(sys.argv[1], os.O_RDONLY)
h, at, end = hashlib.sha256(), 0, os.fstat(f).st_size
while at < end:
    try: at = os.lseek(f, at, os.SEEK_DATA)
    except OSError: break
    hole = os.lseek(f, at, os.SEEK_HOLE)
    while at < hole:
        b = os.pread(f, min(1 << 22, hole - at), at)
        h.update(b"%d:" % at + b); at += len(b)
print(h.hexdigest())
PY
}

report() { in_vm 'cat /run/popcan-host/disks 2>/dev/null'; }
# until_report waits until a line of the report fits.
until_report() {
	for _ in $(seq "${2:-60}"); do
		! grep -qE "$1" <<<"$(report 2>/dev/null)" || return 0
		sleep 1
	done
	fail "the report never says: $1"
}
# order WORD ARGUMENTS writes a wish as the server does, and prints how it ended.
order() {
	number="$(date +%s%N | cut -c1-13)"
	word="$1"
	shift
	in_vm "d=/var/lib/popcan/host; echo '$word $number${*:+ $*}' >\$d/disks.new; mv \$d/disks.new \$d/disks"
	for _ in $(seq 90); do
		text="$(report)"
		if grep -qx "wish $word $number" <<<"$text" && grep -q '^ended ' <<<"$text"; then
			awk '$1 == "ended" { print $2, $4 }' <<<"$text"
			return
		fi
		sleep 1
	done
	fail "nobody takes up: $word $*"
}
expect() {
	want="$1"
	shift
	got="$(order "$@")"
	[ "${got%% *}" = "$want" ] || fail "$* ended $got and not $want"
}
# of SERIAL prints one field of the drive with this serial number: 3 is its print, 7 its contents.
of() { report | awk -v s="$1" -v f="$2" '$1 == "drive" && $10 == s { print $f }'; }
seen() {
	for _ in $(seq 60); do
		[ -z "$(of "$1" 3)" ] || return 0
		sleep 1
	done
	fail "the drive $1 does not appear"
}
away() {
	for _ in $(seq 60); do
		[ -n "$(of "$1" 3)" ] || return 0
		sleep 1
	done
	fail "the drive $1 does not go"
}
state() { until_report "^disk $1 $2 "; }
# cut_while_erasing ROUND turns the machine off a little later in each round, counted from the first write to the drive.
cut_while_erasing() {
	in_vm 'for i in $(seq 300); do case "$(tail -n 1 /var/log/popcan-disks.log)" in *erasing*) break ;; esac; sleep 0.1; done'
	sleep "$(python3 -c "print(($1 - 1) * 0.2)")"
	kill -9 "$(cat "$dir/pid")"
	gone "$(cat "$dir/pid")" || fail "the machine goes on"
}
# make SERIAL NAME erases an empty drive and keeps the id of the disk in NAME.
make() {
	seen "$1"
	got="$(order erase "$(of "$1" 3)" empty)"
	[ "${got%% *}" = ok ] || fail "$1 was not prepared: $got"
	printf -v "$2" %s "${got#* }"
}

step "a machine with one disk"
curl -fsSL -o "$dir/main.qcow2" "$image"
echo "$digest  $dir/main.qcow2" | sha512sum -c - >/dev/null
qemu-img resize -q "$dir/main.qcow2" "$main"
ssh-keygen -q -t ed25519 -N '' -f "$dir/key"
printf '#cloud-config\ndisable_root: false\nusers:\n  - name: root\n    lock_passwd: false\n    hashed_passwd: "*"\n    ssh_authorized_keys: ["%s"]\n' "$(cat "$dir/key.pub")" >"$dir/user-data"
echo 'instance-id: host-disks' >"$dir/meta-data"
genisoimage -quiet -output "$dir/seed.iso" -volid cidata -joliet -rock "$dir/user-data" "$dir/meta-data"
cp -R "$here/host/." "$dir/host/"
printf '#!/bin/sh\nrm -f /etc/local.d/popcan-first.start\n' >"$dir/host/first.start"
boot
for _ in $(seq 60); do ! in_vm 'test -e /var/lib/cloud/.bootstrap-complete' || break; sleep 1; done
tar -C "$dir" -cf "$dir/host.tar" host
scp -q -i "$dir/key" -P "$port" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null "$dir/host.tar" root@127.0.0.1:/root/
was="$(in_vm cat /proc/sys/kernel/random/boot_id)"
in_vm 'tar -xf /root/host.tar -C /root && mkdir -p /var/lib/popcan/host && echo on >/var/lib/popcan/host/apps && sh /root/host/setup.sh' >"$dir/setup.log" 2>&1 || { tail -n 30 "$dir/setup.log"; fail "setup.sh failed"; }
for _ in $(seq 120); do [ "$(in_vm cat /proc/sys/kernel/random/boot_id 2>/dev/null || echo "$was")" = "$was" ] || break; sleep 1; done
until_report '^drive 1 [0-9a-f]{64} [0-9]+ virtio [01] system ' 120
[ "$(report | grep -c '^drive ')" = 1 ] || fail "the seed of cloud-init is no drive"
in_vm "! rc-update show | grep -i btrfs" || fail "a service of btrfs runs"
in_vm "grep -q ' $top .* - tmpfs ' /proc/self/mountinfo && ! mkdir $top/x 2>/dev/null" || fail "a folder can be made where the disks appear"

if [ -n "$server" ]; then
	# shellcheck source=scripts/host-disks-server.sh
	. "$here/scripts/host-disks-server.sh"
	exit
fi

step "a disk comes while the machine runs, and becomes one of Popcan"
for d in a b c d e; do disk "$d"; done
plug a scsi SERIALA
plug b scsi SERIALB
make SERIALA A
make SERIALB B
state "$A" here
in_vm "for i in \$(seq 30); do [ -S /run/popcan-apps/podman.sock ] && break; sleep 1; done; cd $top/$A; [ \"\$(stat -c %u:%a . cards apps backups apps/data | tr '\n' ' ')\" = '0:755 65532:700 2100:711 65532:700 2100:700 ' ]" || fail "the folders of a disk have other owners"
in_vm "echo one >$top/$A/apps/data/f; echo two >$top/$B/apps/data/f; sync"
in_vm "podman run -d --name look -v $top:$top:rslave docker.io/library/alpine:3.25 sleep 100000" >/dev/null 2>&1 || fail "no container"
plug c usb SERIALC
make SERIALC C
in_vm "podman exec look grep -q ' $top/$C ' /proc/self/mountinfo" || fail "a container from before does not see the disk"

step "what is refused changes nothing"
printed="$(of SERIALA 3)"
before="$(in_vm "md5sum $top/*/apps/data/f")"
expect used erase "$printed" files
expect used guest "$printed"
expect changed erase "$(printf %064d 0)" empty
expect used erase "$(report | awk '$1 == "drive" && $7 == "system" { print $3 }')" files
expect away use "$none"
expect away close "$none"
expect away check "$none"
expect busy forget "$A"
plug d scsi SERIALD
seen SERIALD
printed="$(of SERIALD 3)"
in_vm "for x in /sys/block/sd*; do ! grep -asq SERIALD \$x/device/vpd_pg80 || d=\${x##*/}; done; echo \$d >/root/d; setsid sh -c \"exec 5</dev/\$d; sleep 1000\" </dev/null >/dev/null 2>&1 & sleep 1"
expect used erase "$printed" empty
in_vm 'for p in /proc/[0-9]*; do ! [ "$(readlink $p/fd/5)" = "/dev/$(cat /root/d)" ] || kill ${p#/proc/}; done'
in_vm 'mkswap /dev/$(cat /root/d) >/dev/null && swapon /dev/$(cat /root/d)'
expect ok look
until_report '^drive .* other .* SERIALD$'
expect used erase "$(of SERIALD 3)" files
in_vm 'swapoff /dev/$(cat /root/d)'
expect ok look
until_report '^drive .* files .* SERIALD$'
expect changed erase "$(of SERIALD 3)" empty
printed="$(of SERIALD 3)"
in_vm "d=/var/lib/popcan/host; echo 'erase 7 $printed files' >\$d/disks.new; touch -d \"\$(date -d @\$((\$(date +%s) - 300)) '+%F %T')\" \$d/disks.new; mv \$d/disks.new \$d/disks"
until_report '^ended old '
[ "$before" = "$(in_vm "md5sum $top/*/apps/data/f")" ] || fail "a refused order changed something"

step "a disk exchanged for another one between the page and the yes"
printed="$(of SERIALD 3)"
pull d
away SERIALD
plug e scsi SERIALD
seen SERIALD
was="$(sum e)"
expect changed erase "$printed" files
[ "$was" = "$(sum e)" ] || fail "the other disk was changed"
pull e
away SERIALD

step "two drives that look alike"
printf 'letters' >"$dir/x"
for d in d e; do disk "$d"; dd if="$dir/x" of="$dir/$d.raw" bs=1M seek=5 conv=notrunc status=none; done
plug d scsi SAME
plug e scsi SAME
for _ in $(seq 60); do [ "$(report | grep -c ' SAME$')" != 2 ] || break; sleep 1; done
expect double erase "$(of SAME 3 | head -n 1)" files
pull d
pull e
away SAME

step "a foreign disk is looked at and stays as it is"
disk d
plug d scsi SERIALF
seen SERIALF
in_vm 'for x in /sys/block/sd*; do grep -asq SERIALF $x/device/vpd_pg80 && d=${x##*/}; done; echo "label: gpt
size=6G, name=FAMILY" | sfdisk -q /dev/$d; mdev -s; sleep 1; mkfs.ext4 -q -L "Our photos" /dev/${d}1; mkdir -p /mnt/f; mount /dev/${d}1 /mnt/f; mkdir "/mnt/f/Summer 2019" /mnt/f/Tax; echo x >/mnt/f/letter.txt; umount /mnt/f'
expect ok look
until_report '^part [0-9]+ 1 6442450944 ext4 Our%20photos '
was="$(sum d)"
expect ok guest "$(of SERIALF 3)"
until_report '^guest [0-9a-f]{64} ext4 [0-9]+ [0-9]+ 4$'
until_report '^folder Summer%202019$'
expect ok guest
[ "$was" = "$(sum d)" ] || fail "looking at a disk changed it"
in_vm "[ -z \"\$(grep ' $top/guest' /proc/self/mountinfo)\" ]" || fail "the foreign disk stays open"

in_vm "apk add -q exfatprogs ntfs-3g-progs xfsprogs dosfstools >/dev/null"
for kind in exfat ntfs xfs vfat btrfs; do
	disk f 2G
	plug f nvme "KIND$kind"
	seen "KIND$kind"
	in_vm "case $kind in ntfs) mkfs.ntfs -q -Q -F /dev/nvme0n1 ;; *) mkfs.$kind /dev/nvme0n1 ;; esac >/dev/null 2>&1"
	expect ok look
	until_report "^part [0-9]+ 0 [0-9]+ $kind "
	was="$(sum f)"
	expect ok guest "$(of "KIND$kind" 3)"
	until_report "^guest [0-9a-f]{64} $kind "
	expect ok guest
	[ "$was" = "$(sum f)" ] || fail "looking at $kind changed the disk"
	[ "$kind" != btrfs ] || expect foreign use "$(report | awk '$1 == "part" && $3 == 0 && $5 == "btrfs" { print $7 }')"
	pull f
	away "KIND$kind"
done

step "a disk in use is not let go"
in_vm "podman run -d --name holds -v $top/$C/apps/data:/d docker.io/library/alpine:3.25 sh -c 'exec 5>/d/f; sleep 100000'" >/dev/null 2>&1
expect busy close "$C"
state "$C" here
in_vm "podman rm -ft0 holds look" >/dev/null
expect ok close "$C"
state "$C" closed
sleep 4
in_vm "[ ! -e $top/$C ]" || fail "a closed disk has a folder"
pull c
state "$C" away
plug c usb SERIALC
state "$C" here

step "a check"
expect ok check "$C"
until_report "^disk $C here [0-9]+ [0-9]+ 0 0 [0-9]+ " 120
in_vm "mkdir '$top/$C/apps/data/my photos'; yes popcan-damaged-here | head -c 4000000 >'$top/$C/apps/data/my photos/a b.jpg'; echo fine >$top/$C/apps/data/fine; sync"
expect ok close "$C"
python3 - "$dir/c.raw" <<'PY'
import mmap, sys
with open(sys.argv[1], "r+b") as f:
    m = mmap.mmap(f.fileno(), 0)
    at = m.find(b"popcan-damaged-here\npopcan-damaged-here") // 4096 * 4096 + 65536
    assert b"popcan-damaged-here" in m[at:at + 4096]
    m[at:at + 4096] = b"x" * 4096
    m.flush()
PY
expect ok use "$C"
expect ok check "$C"
until_report "^damaged $C apps(/|%2F)data(/|%2F)my%20photos(/|%2F)a%20b.jpg$" 120
until_report "^disk $C here [0-9]+ [0-9]+ 0 [1-9][0-9]* [0-9]+ " 120

step "a disk is pulled and comes back"
in_vm "echo kept >$top/$A/apps/data/kept; sync"
pull a
state "$A" away
in_vm "[ ! -e $top/$A ]" || fail "a disk that is gone has a folder"
plug a scsi SERIALA
state "$A" here
in_vm "grep -qx kept $top/$A/apps/data/kept" || fail "a file is gone"

step "a clone beside its original, and an old clone alone"
in_vm sync
expect ok close "$B"
cp --sparse=always "$dir/b.raw" "$dir/clone.raw"
expect ok use "$B"
in_vm "for i in 1 2 3 4; do echo \$i >$top/$B/apps/data/new; sync; done"
plug clone scsi SERIALX
seen SERIALX
state "$B" here
expect double guest "$(of SERIALX 3)"
pull b
away SERIALB
state "$B" older
expect older use "$B"
was="$(sum clone)"
expect ok close "$B"
[ "$was" = "$(sum clone)" ] || fail "an old clone was changed"
pull clone
away SERIALX
plug b scsi SERIALB
state "$B" here
in_vm "grep -qx 4 $top/$B/apps/data/new" || fail "the disk shows old files"

step "a disk of a stranger with a link named apps"
expect ok close "$C"
expect ok forget "$C"
in_vm 'for x in /sys/block/sd*; do [ -e $x/${x##*/}1 ] && [ "$(blkid -p -s UUID -o value /dev/${x##*/}1)" = '"$C"' ] && d=${x##*/}1; done; mount /dev/$d /mnt/f; rm -rf /mnt/f/apps; ln -s /etc /mnt/f/apps; umount /mnt/f; btrfs device scan --forget; stat -c %u:%a /etc' >"$dir/etc"
expect foreign use "$C"
[ "$(in_vm stat -c %u:%a /etc)" = "$(cat "$dir/etc")" ] || fail "a folder of the system has another owner"
text="$(report)"
! grep -q "^disk $C " <<<"$text" || fail "a disk of a stranger is on the list"

step "a pipe in the place of the mark holds nobody up"
in_vm 'for x in /sys/block/sd*; do [ -e $x/${x##*/}1 ] && [ "$(blkid -p -s UUID -o value /dev/${x##*/}1)" = '"$C"' ] && d=${x##*/}1; done; mount /dev/$d /mnt/f; rm /mnt/f/apps /mnt/f/.popcan-disk; mkfifo /mnt/f/.popcan-disk; umount /mnt/f; btrfs device scan --forget'
expect foreign use "$C"

step "a disk of a Popcan is erased again, and the yes of before counts no more"
printed="$(of SERIALC 3)"
got="$(order erase "$printed" files)"
[ "${got%% *}" = ok ] && [ "${got#* }" != "$C" ] || fail "erasing it again ended $got"
C="${got#* }"
state "$C" here
in_vm "[ ! -e '$top/$C/apps/data/my photos' ]" || fail "the files of before are still there"
expect changed erase "$printed" files

step "the power goes while a drive is erased"
expect ok close "$C"
expect ok forget "$C"
pull c
away SERIALC
for round in 1 2 3 4 5 6 7 8; do
	disk g
	plug g scsi SERIALG
	seen SERIALG
	printed="$(of SERIALG 3)"
	in_vm "d=/var/lib/popcan/host; echo 'erase $(date +%s%N | cut -c1-13) $printed empty' >\$d/disks.new; mv \$d/disks.new \$d/disks"
	cut_while_erasing "$round"
	# Every other time the drive is not connected yet when the machine starts.
	[ $((round % 2)) = 0 ] || at_start g scsi SERIALG
	boot
	[ $((round % 2)) = 1 ] || { until_report '^ended ' && plug g scsi SERIALG; }
	seen SERIALG
	until_report '^ended '
	was="$(of SERIALG 7)"
	G="$(report | awk '$1 == "part" && $6 == "popcan" && $5 == "btrfs" { print $7 }' | tail -n 1)"
	echo "   after round $round: $was, $(report | grep '^ended ' | cut -d' ' -f2)"
	case "$was" in
	empty | unfinished)
		got="$(order erase "$(of SERIALG 3)" "$([ "$was" = empty ] && echo empty || echo files)")"
		[ "${got%% *}" = ok ] || fail "it does not go the second time: $got"
		G="${got#* }"
		;;
	popcan) grep -q "^disk $G " <<<"$(report)" || expect ok use "$G" ;;
	*) fail "a drive that was erased is $was" ;;
	esac
	state "$G" here
	expect ok close "$G"
	expect ok forget "$G"
	pull g
	away SERIALG
done

step "a check goes on after a restart"
plug a scsi SERIALA
state "$A" here
in_vm "head -c 2000000000 /dev/urandom >$top/$A/apps/data/large; sync"
expect ok check "$A"
until_report "^work $A check "
off
boot
plug a scsi SERIALA
state "$A" here
until_report "^disk $A here [0-9]+ [0-9]+ 0 0 [0-9]+ " 180

step "the machine starts without one disk, and with the others at other names"
off
boot
until_report "^disk $A away "
in_vm "[ -z \"\$(ls -A $top)\" ]" || fail "a missing disk has a folder"
plug b scsi SERIALB
plug a usb SERIALA
state "$A" here
state "$B" here
in_vm "grep -qx kept $top/$A/apps/data/kept && grep -qx two $top/$B/apps/data/f" || fail "a disk shows the files of the other"

step "the machine is uninstalled, also with a disk in use"
in_vm "setsid sh -c 'cd $top/$A/apps/data; sleep 100000' </dev/null >/dev/null 2>&1 &"
in_vm "popcan-uninstall --purge" >"$dir/purge.log" 2>&1 || { cat "$dir/purge.log"; fail "the purge failed"; }
grep -q 'keep their files' "$dir/purge.log" || fail "the purge says nothing of the disks"
in_vm "grep -qx kept $top/$A/apps/data/kept" || fail "the purge took a file of a disk"
in_vm "[ ! -e /usr/local/sbin/popcan-disks ] && [ ! -e /var/lib/popcan-disk-list ]" || fail "the purge left something"
echo "host-disks: all is as it should be"
