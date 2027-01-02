# shellcheck shell=bash disable=SC2154
# The part of host-disks.sh with the built server: what the owner does with disks, by the operations of the panel.
older=https://dl-cdn.alpinelinux.org/alpine/v3.25/releases/x86_64/alpine-standard-3.25.0-x86_64.iso
older_digest=bd0e490bdf63d7c4e711930625c26c607349866bc521e6780f65813ecd9f9f8f3bfe5575f3daaadfc670699ce6dfccf2e7e79e24f8478899a798af2a3fa267fe
word='a long word of the owner'
at="http://127.0.0.1:$panel"

ask() {
	curl -sS -m 300 -o "$dir/answer" -w '%{http_code}' -b "$dir/jar" -c "$dir/jar" -X "$1" -H 'Content-Type: application/json' \
		-H "Origin: $at" -H 'X-Popcan: 1' ${3:+--data "$3"} "$at/api/v1$2" 2>/dev/null || true
}
# api METHOD PATH [JSON] prints what the server answers.
api() {
	got="$(ask "$@")"
	[[ "$got" = 2* ]] || fail "$1 $2 answered $got $(cat "$dir/answer")"
	cat "$dir/answer"
}
refused() {
	want="$1"
	shift
	got="$(ask "$@")"
	[[ "$got" = 4* ]] && grep -q "\"$want\"" "$dir/answer" || fail "$1 $2 answered $got $(cat "$dir/answer") and not $want"
}
# until_api SECONDS PATH FILTER waits until the filter of jq is true for what the path answers.
until_api() {
	for _ in $(seq "$1"); do
		if [[ "$(ask GET "$2")" = 2* ]] && jq -e "$3" "$dir/answer" >/dev/null 2>&1; then return 0; fi
		sleep 1
	done
	fail "$2 never fits $3: $(head -c 3000 "$dir/answer")"
}
answers() { until_api 180 /session .hasOwner; }
signs_in() { api POST /session/password "{\"password\":\"$word\"}" >/dev/null; }
# new SERIAL FIELD is what the panel knows of a drive that is none of the disks.
new() { api GET /disks | jq -r --arg s "$1" "[.servers[0].new[] | select(.serial == \$s)][0].$2 // empty"; }
shows() { until_api 90 /disks "[.servers[0].new[] | select(.serial == \"$1\")] | length == ${2:-1}"; }
is() { until_api "${3:-90}" /disks ".servers[0].disks[] | select(.id == \"$1\") | .state == \"$2\""; }
# ends CODE METHOD PATH [JSON] orders something for a disk and waits for how it ended; $made is the disk.
ends() {
	want="$1"
	shift
	number="$(api "$@" | jq .number)"
	until_api 150 /disks/orders "any(.[]; .number == $number and .code != null)"
	got="$(jq -r ".[] | select(.number == $number) | .code" "$dir/answer")"
	made_disk="$(jq -r ".[] | select(.number == $number) | .disk" "$dir/answer")"
	[ "$got" = "$want" ] || fail "$2 ended $got and not $want"
}
erase() { printf '{"print":"%s","expect":"%s","name":"%s","typed":"%s","usedFor":"%s"}' "$1" "$2" "$3" "${4:-}" "${5:-large}"; }
# backed_up PLACE makes a backup of Popcan and waits until it is whole there; $last is the backup.
backed_up() {
	until_api 600 /backups-own/status '.work == null'
	before="$(api GET /backups-own | jq -r '.items[0].id // empty')"
	api POST /backups-own >/dev/null
	until_api 600 /backups-own "(.items[0] | .id != \"$before\" and .status == \"done\") and any(.items[0].places[]; .place == \"$1\" and .state == \"done\")"
	last="$(jq -r '.items[0].id' "$dir/answer")"
}
job() {
	id="$(jq -r '.id // .job.id' <<<"$1")"
	until_api 900 "/server-jobs/$id" '.status != "running"'
	[ "$(jq -r .status "$dir/answer")" = "done" ] || fail "a job ended $(cat "$dir/answer")"
}
# Below the folder for disks nothing may ever lie on the main disk itself.
main_is_clean() {
	in_vm "mkdir -p /mnt/main && mount --bind / /mnt/main && ls -A /mnt/main$top; umount /mnt/main" >"$dir/below"
	[ ! -s "$dir/below" ] || fail "the main disk got $(cat "$dir/below")"
}
# holds LINE FILE waits for a line in a file of a disk: after a start the server says what it knew until root has looked.
holds() { in_vm "for i in \$(seq 60); do ! grep -qsx $1 $2 || exit 0; sleep 1; done; exit 1"; }
phone_answers() { until_api 900 /device '.state == "running" and .ready'; }
app_runs() { until_api 300 /server-apps/notes '.state == "running" or .app.state == "running"'; }
server_starts() {
	in_vm 'podman load -q -i /root/server.tar >/root/loaded; podman tag "$(sed -n "s/^Loaded image: *//p" /root/loaded | head -n 1)" localhost/popcan:disks'
	in_vm "sed -i 's|^IMAGE=.*|IMAGE=localhost/popcan:disks|; s|^APP_LINK=.*|APP_LINK=off|' /etc/conf.d/popcan; popcan-server" >"$dir/server.log" 2>&1 || { tail -n 20 "$dir/server.log"; fail "the server does not start"; }
	link="$(sed -n 's|.*/setup#\([A-Za-z0-9_-]*\).*|\1|p' "$dir/server.log" | tail -n 1)"
	until_api 120 /session 'has("hasOwner")'
}

step "the built server"
case "$server" in *.gz) gzip -dc "$server" >"$dir/server.tar" ;; *) cp "$server" "$dir/server.tar" ;; esac
scp -q -i "$dir/key" -P "$port" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null "$dir/server.tar" root@127.0.0.1:/root/
rm "$dir/server.tar"
in_vm 'rm -rf /var/lib/popcan/host'
server_starts
api POST /session/setup "{\"token\":\"$link\",\"name\":\"Owner\",\"password\":\"$word\"}" >/dev/null
api PUT /settings/serverapps.enabled '{"value":"true"}' >/dev/null
api PUT /settings/server.name '{"value":"Before"}' >/dev/null
api POST /device/start >/dev/null
until_api 60 /disks '.servers | length == 1 and .[0].state == "works" and (.[0].disks | length) == 1 and .[0].disks[0].main and .[0].new == []'

if [ "$part" = apps ]; then
	# shellcheck source=scripts/host-disks-apps.sh
	. "$here/scripts/host-disks-apps.sh"
	return
fi

step "a disk comes while the server runs, and is used for backups"
for d in a b c d e; do disk "$d" 40G; done
plug a scsi SERIALA
plug b usb SERIALB
shows SERIALA
shows SERIALB
[ "$(new SERIALA contents) $(new SERIALA advice.do)" = "empty backups" ] || fail "a new disk shows as $(cat "$dir/answer")"
ends ok POST /disks/erase "$(erase "$(new SERIALA print)" empty Copies '' backups)"
A="$made_disk"
ends ok POST /disks/erase "$(erase "$(new SERIALB print)" empty Big)"
B="$made_disk"
is "$A" here
is "$B" here
api GET /disks | jq -e '[.. | nulls] == []' >/dev/null || fail "the panel cannot draw $(cat "$dir/answer")"
api POST /backups-places "{\"kind\":\"disk\",\"name\":\"Copies\",\"disk\":\"$A\"}" >"$dir/place"
P="$(jq -r .place.id "$dir/place")"
[ "$(jq .place.sameDisk "$dir/place")" = false ] || fail "another disk counts as the same one: $(cat "$dir/place")"
api POST /backups-key/saved "{\"id\":\"$(api POST /backups-key/reveal | tee "$dir/key.json" | jq -r .id)\"}" >/dev/null
key="$(jq -r .key "$dir/key.json")"
api PUT /backups-plan "{\"preset\":\"full\",\"schedule\":\"0 4 * * *\",\"places\":[\"here\",\"$P\"]}" >/dev/null
backed_up "$P"
first="$last"

step "an app is copied straight to the other disk and comes back from it"
compose='services:\n  notes:\n    image: docker.io/library/alpine:3.25\n    command: [\"sh\", \"-c\", \"while :; do date >>/data/log; sleep 1; done\"]\n    stop_grace_period: 1s\n    volumes: [\"./data:/data\"]\n'
until_api 300 /server-apps 'true'
api PUT /server-apps/notes/draft "{\"compose\":\"$compose\"}" >"$dir/draft"
job "$(api POST /server-apps/notes/apply "$(jq '{plan: .plan.hash, yes: true}' "$dir/draft")")"
data=/var/lib/popcan-apps/data/notes/data
in_vm "for i in \$(seq 30); do [ -s $data/log ] && break; sleep 1; done; echo kept >$data/note"
api PUT /server-apps/notes/copies/plan "{\"preset\":\"full\",\"places\":[\"$P\"]}" >/dev/null
job "$(api POST /server-apps/notes/copies)"
until_api 60 /server-apps/notes/copies '.copies[0].status == "done"'
[ "$(jq -c '.copies[0].places' "$dir/answer")" = "[\"$P\"]" ] || fail "the copy lies elsewhere: $(cat "$dir/answer")"
copy="$(jq -r '.copies[0].id' "$dir/answer")"
in_vm "echo changed >$data/note; echo more >$data/new"
signs_in
job "$(api POST /server-apps/notes/restore "{\"copy\":\"$copy\"}")"
in_vm "grep -qx kept $data/note && [ ! -e $data/new ]" || fail "the app did not get its files back"
app_runs

step "Popcan comes back from the other disk"
api PUT /settings/server.name '{"value":"After"}' >/dev/null
signs_in
api POST "/backups-own/items/$first/restore" "{\"place\":\"$P\"}" >/dev/null
until_api 600 /backups-own/status '.pendingRestore != null or .lastRestore.error != null'
[ "$(jq -r '.lastRestore.error // empty' "$dir/answer")" = "" ] || fail "the restore failed: $(cat "$dir/answer")"
in_vm "podman restart -t 30 popcan" >/dev/null
answers
signs_in
until_api 60 /settings '[.. | objects | select(.key? == "server.name")][0].value == "Before"'
is "$A" here
is "$B" here
app_runs

step "a disk is pulled during a backup and comes back"
in_vm "head -c 1500000000 /dev/urandom >$data/large"
was="$(api POST /server-apps/notes/copies | jq -r '.id // .job.id')"
sleep 4
pull a
is "$A" away
until_api 300 "/server-jobs/$was" '.status != "running"'
echo "   the copy ended $(jq -c '[.status, .code]' "$dir/answer")"
[ "$(jq -r .status "$dir/answer")" != "done" ] || fail "a copy to a disk that is gone ended well"
in_vm "! touch $top/$A/x 2>/dev/null" || fail "something can be written in the place of a disk that is gone"
in_vm "for i in \$(seq 60); do [ -e $top/$A ] || exit 0; sleep 1; done; exit 1" || fail "a disk that is gone keeps its folder"
app_runs
until_api 60 /backups-places ".items[] | select(.id == \"$P\") | .error == \"away\""
job_code="$(ask POST /server-apps/notes/copies)"
echo "   without the disk a copy answers $job_code $(head -c 200 "$dir/answer")"
[ "$job_code" != 200 ] || until_api 120 "/server-jobs/$(jq -r '.id // .job.id' "$dir/answer")" '.status != "running" and .status != "done"'
main_is_clean
plug a scsi SERIALA
is "$A" here
until_api 300 /backups-places ".items[] | select(.id == \"$P\") | .error == null"
job "$(api POST /server-apps/notes/copies)"
until_api 60 /server-apps/notes/copies ".copies[0] | .status == \"done\" and .places == [\"$P\"]"
backed_up "$P"
in_vm "rm $data/large"

step "the owner sees another disk than the one that is there now"
disk d 40G
plug d scsi SERIALD
shows SERIALD
in_vm 'for x in /sys/block/sd*; do ! grep -asq SERIALD $x/device/vpd_pg80 || d=${x##*/}; done; mkfs.ext4 -q -L FAMILY /dev/$d; mkdir -p /mnt/f; mount /dev/$d /mnt/f; echo x >/mnt/f/letter; umount /mnt/f'
ends ok POST /disks/look '{}'
until_api 60 /disks '.servers[0].new[] | select(.serial == "SERIALD") | .contents == "files" and .parts[0].label == "FAMILY" and .erase.by == "serial"'
printed="$(new SERIALD print)"
refused typed POST /disks/erase "$(erase "$printed" files Third 1234)"
refused changed POST /disks/erase "$(erase "$printed" empty Third)"
ends ok POST /disks/guest "{\"print\":\"$printed\"}"
until_api 60 /disks '.servers[0].guest.folders | index("letter") != null'
ends ok POST /disks/guest/close '{}'
printed="$(new SERIALD print)"
was="$(sum d)"
pull d
shows SERIALD 0
disk e 40G
printf letters | dd of="$dir/e.raw" bs=1M seek=5 conv=notrunc status=none
other="$(sum e)"
plug e scsi SERIALD
shows SERIALD
refused changed POST /disks/erase "$(erase "$printed" files Third IALD)"
[ "$was $other" = "$(sum d) $(sum e)" ] || fail "a disk was changed"
pull e
shows SERIALD 0

step "two disks that look alike, and one of a group"
plug d scsi SAME
plug e scsi SAME
shows SAME 2
refused double POST /disks/erase "$(erase "$(new SAME print)" files Third SAME)"
pull d
pull e
shows SAME 0
in_vm "apk add -q lvm2 mdadm >/dev/null 2>&1"
for kind in lvm array; do
	disk f 40G
	plug f scsi "GROUP$kind"
	shows "GROUP$kind"
	in_vm "for x in /sys/block/sd*; do ! grep -asq GROUP$kind \$x/device/vpd_pg80 || d=\${x##*/}; done
		case $kind in lvm) pvcreate -q /dev/\$d ;; array) yes | mdadm --create /dev/md9 --level=1 --raid-devices=2 --force /dev/\$d missing && mdadm --stop /dev/md9 ;; esac" >"$dir/group.log" 2>&1 || { cat "$dir/group.log"; fail "no $kind"; }
	ends ok POST /disks/look '{}'
	until_api 60 /disks ".servers[0].new[] | select(.serial == \"GROUP$kind\") | .contents == \"member\""
	refused changed POST /disks/erase "$(erase "$(new "GROUP$kind" print)" empty Third)"
	pull f
	shows "GROUP$kind" 0
done

step "a disk in use is not let go"
in_vm "echo film >$top/$B/apps/data/film; sync; setsid sh -c 'exec 5<$top/$B/apps/data/film; sleep 100000' </dev/null >/dev/null 2>&1 & sleep 1"
signs_in
ends busy POST "/disks/$B/close" '{}'
is "$B" here
in_vm 'for p in /proc/[0-9]*; do case "$(readlink $p/fd/5 2>/dev/null)" in */film) kill ${p#/proc/} ;; esac; done'
refused used-by POST "/disks/$A/close" '{}'
ends ok POST "/disks/$B/close" '{}'
is "$B" closed
in_vm "[ ! -e $top/$B ]" || fail "a closed disk has a folder"
was="$(sum b)"
sleep 10
[ "$was" = "$(sum b)" ] || fail "a closed disk is still written to"
ends ok POST "/disks/$B/use" '{}'
is "$B" here

step "the power goes while a disk is prepared"
for round in 1 2 3; do
	disk g 40G
	plug g scsi SERIALG
	shows SERIALG
	signs_in
	api POST /disks/erase "$(erase "$(new SERIALG print)" empty "Cut $round")" | jq .number >"$dir/number"
	cut_while_erasing $((round * 2))
	at_start a scsi SERIALA
	at_start b usb SERIALB
	at_start g scsi SERIALG
	boot
	answers
	signs_in
	until_api 240 /disks/orders "any(.[]; .number == $(cat "$dir/number") and .code != null)"
	code="$(jq -r ".[] | select(.number == $(cat "$dir/number")) | .code" "$dir/answer")"
	until_api 90 /disks "([.servers[0].new[] | select(.serial == \"SERIALG\")] + [.servers[0].disks[] | select(.name == \"Cut $round\" and .state == \"here\")]) | length == 1"
	is "$A" here
	is "$B" here
	what="$(new SERIALG contents)"
	echo "   after round $round: $code, ${what:-a disk}"
	case "$what" in
	empty) ends ok POST /disks/erase "$(erase "$(new SERIALG print)" empty "Cut $round")" ;;
	unfinished) ends ok POST /disks/erase "$(erase "$(new SERIALG print)" files "Cut $round" IALG)" ;;
	"") made_disk="$(api GET /disks | jq -r ".servers[0].disks[] | select(.name == \"Cut $round\") | .id")" ;;
	*) fail "a disk that was prepared is $what" ;;
	esac
	is "$made_disk" here
	ends ok POST "/disks/$made_disk/close" '{"anyway":true}'
	ends ok POST "/disks/$made_disk/forget"
	pull g
	shows SERIALG 0
done
app_runs

step "the machine starts without one disk, and with the disks at other names"
phone_answers
for missing in a b; do
	off
	if [ "$missing" = a ]; then at_start b scsi SERIALB; else at_start a usb SERIALA; fi
	boot
	answers
	signs_in
	if [ "$missing" = a ]; then is "$A" away && is "$B" here; else is "$B" away && is "$A" here; fi
	app_runs
	phone_answers
	[ "$missing" = b ] || until_api 60 /backups-places ".items[] | select(.id == \"$P\") | .error == \"away\""
	main_is_clean
done
off
at_start b scsi SERIALB
at_start a scsi SERIALA
boot
answers
signs_in
is "$A" here
is "$B" here
holds film "$top/$B/apps/data/film" || fail "a disk shows the files of the other"
backed_up "$P"

step "the kernel of before opens the disks, and so does it after an update that is taken back"
newer="$(in_vm uname -r)"
curl -fsSL -o "$dir/older.iso" "$older"
echo "$older_digest  $dir/older.iso" | sha512sum -c - >/dev/null
scp -q -i "$dir/key" -P "$port" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null "$dir/older.iso" root@127.0.0.1:/root/
rm "$dir/older.iso"
# Alpine keeps no package of an earlier kernel, so the one of an earlier release is made a package again.
in_vm 'set -e; mkdir -p /mnt/iso /mnt/modules; mount -o loop,ro /root/older.iso /mnt/iso; mount -o loop,ro /mnt/iso/boot/modloop-lts /mnt/modules
	r="$(ls /mnt/modules/modules | grep -- -lts)"; p=/root/older; mkdir -p $p/boot $p/lib/modules $p/usr/share/kernel/lts
	cp /mnt/iso/boot/System.map-$r /mnt/iso/boot/config-$r /mnt/iso/boot/vmlinuz-lts $p/boot/; cp -R /mnt/modules/modules/$r $p/lib/modules/; echo "$r" >$p/usr/share/kernel/lts/kernel.release
	umount /mnt/modules /mnt/iso; rm /root/older.iso; cd /root
	apk mkpkg --compression none -I name:linux-lts -I "version:${r%%-*}-r0" -I arch:x86_64 -I origin:linux-lts -I depends:initramfs-generator -F $p -o older.apk
	cp /etc/apk/world world; apk add --no-network --allow-untrusted ./older.apk; cp world /etc/apk/world
	rm -rf $p older.apk; [ "$(cat /usr/share/kernel/lts/kernel.release)" = "$r" ]; mkinitfs -o /boot/initramfs-lts "$r"' >"$dir/kernel.log" 2>&1 || { tail "$dir/kernel.log"; fail "the older kernel does not go in"; }
with_disks() {
	at_start a scsi SERIALA
	at_start b usb SERIALB
	boot
	answers
	signs_in
	is "$A" here
	is "$B" here
	holds film "$top/$B/apps/data/film" || fail "a file is gone"
}
off
with_disks
old="$(in_vm uname -r)"
[ "$old" != "$newer" ] || fail "the machine still runs $newer"
in_vm "echo by-the-older >$top/$B/apps/data/older; sync"
backed_up "$P"
# With the newer kernel binder seems to be missing, so the machine takes it back after ten minutes.
in_vm "printf '%s\n' '#!/sbin/openrc-run' 'start() { [ \"\$(uname -r)\" != $newer ] || mount --bind /dev/null /proc/devices; }' >/etc/init.d/no-binder; chmod 0755 /etc/init.d/no-binder; rc-update -q add no-binder boot"
in_vm 'popcan-system look'
in_vm 'setsid popcan-system restart </dev/null >/dev/null 2>&1 &'
for _ in $(seq 300); do [ "$(in_vm uname -r 2>/dev/null)" != "$newer" ] || break; sleep 2; done
[ "$(in_vm uname -r)" = "$newer" ] || fail "the kernel was not updated: $(in_vm tail -n 20 /var/log/popcan-system.log)"
answers
signs_in
is "$A" here
is "$B" here
holds by-the-older "$top/$B/apps/data/older" && in_vm "echo by-the-newer >$top/$B/apps/data/newer && sync" || fail "the newer kernel does not show the disk"
for _ in $(seq 500); do [ "$(in_vm uname -r 2>/dev/null)" != "$old" ] || break; sleep 2; done
[ "$(in_vm uname -r)" = "$old" ] || fail "the kernel of before did not come back: $(in_vm tail -n 20 /var/log/popcan-system.log)"
answers
signs_in
is "$A" here
is "$B" here
holds by-the-newer "$top/$B/apps/data/newer" || fail "the kernel of before does not show the disk"
in_vm "grep -q ': the machine does not work after kernel' /var/log/popcan-system.log && rc-update -q del no-binder boot && rm /etc/init.d/no-binder" || fail "the kernel of before came back for another reason"
backed_up "$P"

step "erase everything leaves the disks"
api POST /system/reset '{"confirm":"reset"}' >/dev/null
until_api 180 /session '.hasOwner == false'
in_vm "grep -qx film $top/$B/apps/data/film && [ -n \"\$(ls -A $top/$A/backups)\" ]" || fail "erasing everything took files of a disk"

step "the server goes with all it has, and the disks keep their files"
in_vm "popcan-uninstall --purge" >"$dir/purge.log" 2>&1 || { cat "$dir/purge.log"; fail "the purge failed"; }
grep -q 'keep their files' "$dir/purge.log" || fail "the purge says nothing of the disks"
in_vm "[ -z \"\$(ls -A $top 2>/dev/null)\" ] && [ ! -e /var/lib/popcan ] && [ ! -e /var/lib/popcan-disk-list ]" || fail "the purge left something"
was="$(sum a) $(sum b)"

step "a new server comes back from the disk of the old one"
boot_id="$(in_vm cat /proc/sys/kernel/random/boot_id)"
in_vm 'sh /root/host/setup.sh' >"$dir/again.log" 2>&1 || true
# The kernel of before is still here, and setup.sh takes the newer one with a restart.
if grep -q 'restarting now' "$dir/again.log"; then
	for _ in $(seq 120); do [ "$(in_vm cat /proc/sys/kernel/random/boot_id 2>/dev/null || echo "$boot_id")" = "$boot_id" ] || break; sleep 1; done
	until_report '^drive ' 120
fi
server_starts
[ "$was" = "$(sum a) $(sum b)" ] || fail "a new server changed a disk nobody gave it"
token="\"token\":\"$link\""
until_found() {
	for _ in $(seq 300); do
		api POST /session/setup/restore "{$token}" >/dev/null
		! jq -e "$1" "$dir/answer" >/dev/null || return 0
		sleep 1
	done
	fail "the restore never fits $1: $(cat "$dir/answer")"
}
for _ in $(seq 60); do api POST /session/setup/restore/disks "{$token}" >/dev/null; ! jq -e "any(.items[]; .id == \"$A\")" "$dir/answer" >/dev/null || break; sleep 1; done
api POST /session/setup/restore/place "{$token,\"place\":{\"kind\":\"disk\",\"name\":\"Copies\",\"disk\":\"$A\"}}" >/dev/null
until_found '.state == "locked" or .error != null'
api POST /session/setup/restore/key "{$token,\"key\":\"$key\"}" >/dev/null
until_found '.state == "found" or .error != null'
id="$(jq -r '.found[0].id' "$dir/answer")"
api POST /session/setup/restore/show "{$token,\"id\":\"$id\"}" >/dev/null
api POST /session/setup/restore/start "{$token,\"id\":\"$id\"}" >/dev/null
until_found '.state == "ready" or .error != null'
[ "$(jq -r .state "$dir/answer")" = ready ] || fail "the restore failed: $(cat "$dir/answer")"
ask POST /session/setup/restore/restart "{$token}" >/dev/null
answers
rm "$dir/jar"
signs_in
until_api 60 /settings '[.. | objects | select(.key? == "server.name")][0].value == "Before"'
is "$A" here
is "$B" closed
ends ok POST "/disks/$B/use" '{}'
holds film "$top/$B/apps/data/film" || fail "the other disk lost a file"
echo "host-disks: with the server all is as it should be"
