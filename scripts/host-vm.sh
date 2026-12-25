#!/usr/bin/env bash
# Boots Alpine's cloud image in QEMU with host/cloud-init.yaml, as an owner does, and waits for the server:
# host-vm.sh <folder for the VM>, then host-vm.sh <folder> ssh <command>. Needs Linux on amd64 with KVM, qemu-system-x86, qemu-utils and cloud-image-utils.
# Prints the setup link. SSH for root is on port 2222, with the key <folder>/key, and the panel comes to port 8080 through
# a tunnel of SSH, as for an owner; after a restart of the VM host-vm.sh <folder> tunnel makes it again.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
dir="$1"
image=https://dl-cdn.alpinelinux.org/alpine/v3.25/releases/cloud/alpine-3.25.1-x86_64-cloudinit-metal-r0.qcow2
digest=26cb0d58e1968684a70db776095fb8c29a145b684db11852fbeea4c12e7a7419203d72cba01e43221f803d8d7affd2d62c9ab64d7ede465de09bf437cf15d14d

to_vm() {
	ssh -q -i "$dir/key" -p 2222 -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=5 "$@"
}
in_vm() { to_vm root@127.0.0.1 "$@"; }
tunnel() {
	to_vm -f -N -o ExitOnForwardFailure=yes -L 127.0.0.1:8080:127.0.0.1:8080 -L 127.0.0.1:8081:127.0.0.1:8081 root@127.0.0.1 </dev/null >/dev/null 2>&1
}
if [ "${2:-}" = tunnel ]; then
	tunnel
	exit
fi
if [ "${2:-}" = ssh ]; then
	shift 2
	in_vm "$@"
	exit
fi

fail() { echo "host-vm: $*" >&2; { tail -n 60 "$dir/console.log" | sed "s/setup#.*/setup#/" >&2; } 2>/dev/null || true; exit 1; }
[ -w /dev/kvm ] || fail "no KVM here"

mkdir -p "$dir/www"
curl -fsSL -o "$dir/disk.qcow2" "$image"
echo "$digest  $dir/disk.qcow2" | sha512sum -c - >/dev/null || fail "the image is another"
qemu-img resize -q "$dir/disk.qcow2" 25G
ssh-keygen -q -t ed25519 -N '' -f "$dir/key"

# The VM takes the folder of this checkout where an owner's takes the one of main.
tar -czf "$dir/www/main.tar.gz" -C "$here" --transform 's,^host,popcan-main/host,' host
python3 -m http.server 8099 --bind 127.0.0.1 --directory "$dir/www" >/dev/null 2>&1 &
echo $! >"$dir/www.pid"
{
	sed 's|https://github.com/[^ ]*/main.tar.gz|http://10.0.2.2:8099/main.tar.gz|' "$here/host/cloud-init.yaml"
	printf 'disable_root: false\nusers:\n  - name: root\n    lock_passwd: false\n    hashed_passwd: "*"\n    ssh_authorized_keys: ["%s"]\n' "$(cat "$dir/key.pub")"
} >"$dir/user-data"
grep -q 10.0.2.2 "$dir/user-data" || fail "cloud-init.yaml takes the folder from somewhere else"
echo 'instance-id: popcan-host' >"$dir/meta-data"
cloud-localds "$dir/seed.iso" "$dir/user-data" "$dir/meta-data"

qemu-system-x86_64 -enable-kvm -cpu host -smp 4 -m 6144 -display none -daemonize -pidfile "$dir/vm.pid" \
	-serial "file:$dir/console.log" \
	-drive "file=$dir/disk.qcow2,if=virtio" -drive "file=$dir/seed.iso,if=virtio,format=raw,readonly=on" \
	-nic user,model=virtio,hostfwd=tcp:127.0.0.1:2222-:22

for _ in $(seq 1 120); do
	link="$(in_vm "sed -n 's|.*\(http://.*/setup#.*\)|\1|p' /var/log/popcan-setup.log" 2>/dev/null </dev/null || true)"
	if [ -n "$link" ] && in_vm wget -T 5 -qO /dev/null http://127.0.0.1:8080/api/v1/session </dev/null; then
		tunnel || fail "no tunnel to the panel"
		curl -fsS -m 5 -o /dev/null http://127.0.0.1:8080/api/v1/session || fail "the tunnel does not reach the panel"
		echo "$link"
		exit 0
	fi
	sleep 5
done
fail "the server did not come up"
