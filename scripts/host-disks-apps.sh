# shellcheck shell=bash disable=SC2154
# The part of host-disks-server.sh with apps and a storage that lie on a second disk.

cat >"$dir/diary.yaml" <<'YAML'
services:
  db:
    image: docker.io/library/postgres:17-alpine
    environment: {POSTGRES_HOST_AUTH_METHOD: trust}
    volumes: ["./db:/var/lib/postgresql/data"]
    healthcheck: {test: [CMD-SHELL, "pg_isready -U postgres -h 127.0.0.1"], interval: 2s, timeout: 5s, retries: 60}
  writer:
    image: docker.io/library/postgres:17-alpine
    command: ["sh", "-c", "until psql -qh db -U postgres -c 'create table if not exists n (id bigint primary key, at timestamptz default now())'; do sleep 1; done; while :; do psql -qtAh db -U postgres -c 'insert into n select coalesce(max(id), 0) + 1 from n returning id' | sed -n 's/^[0-9][0-9]*$$/wrote &/p'; sleep 0.1; done"]
    depends_on: {db: {condition: service_healthy}}
    stop_grace_period: 1s
YAML
cat >"$dir/stays.yaml" <<'YAML'
services:
  stays:
    image: docker.io/library/alpine:3.25
    command: ["sh", "-c", "while :; do date >/data/last; sleep 1; done"]
    stop_grace_period: 1s
    volumes: ["./data:/data"]
YAML
cat >"$dir/album.yaml" <<'YAML'
services:
  web:
    image: docker.io/library/alpine:3.25
    command: ["sleep", "1000000"]
    stop_grace_period: 1s
x-popcan:
  version: 1
  storage:
    files:
      ask: Pictures
      set:
        web: {AT: $PopcanS3Address, KEY: $PopcanS3Key, SECRET: $PopcanS3Secret, BUCKET: $PopcanBucket_files}
YAML

draft() { api PUT "/server-apps/$1/draft" "$(jq -Rs '{compose: .}' <"$dir/$1.yaml")" >"$dir/draft"; }
# install APP DISK [STORAGE]
install() {
	draft "$1"
	job "$(api POST "/server-apps/$1/apply" "$(jq --arg seat "$2" --arg files "${3:-}" \
		'{plan: .plan.hash, yes: true, seat: $seat} + if $files == "" then {} else {storage: {files: $files}} end' "$dir/draft")")"
}
# app NAME STATE [CODE] [SECONDS]
app() { until_api "${4:-180}" "/server-apps/$1" ".state == \"$2\" and (.code // \"\") == \"${3:-}\""; }
runs() { app "$1" running '' "${2:-300}"; }
# stays NAME fails when the app was stopped or started again since began was called.
stays() { runs "$1" 10; [ "$(jq .since "$dir/answer")" = "$(cat "$dir/since.$1")" ] || fail "$1 was started again"; }
began() { runs "$1"; jq .since "$dir/answer" >"$dir/since.$1"; }
# written prints the last row the database said it has.
written() { api GET '/server-apps/diary/logs?service=writer&most=200' | grep -o 'wrote [0-9]*' | tail -n 1 | cut -d' ' -f2; }
# boxed COMMAND runs a command in the database of the app, beside what Popcan does with it.
boxed() {
	in_vm "p=\$(for p in /proc/[0-9]*; do [ \"\$(tr '\\0' ' ' <\$p/cmdline 2>/dev/null)\" = 'postgres ' ] && echo \${p#/proc/}; done | head -n 1); [ -n \"\$p\" ] && nsenter -t \$p -U -m -n -p -i -u $*"
}
rows() { boxed "psql -h 127.0.0.1 -U postgres -qtA -c \"select count(*), coalesce(max(id), 0), count(*) filter (where id <= $1) from n\""; }
# whole LAST fails unless the database has every row up to the last one that was told, and its files are in order.
whole() {
	runs diary
	for _ in $(seq 60); do got="$(rows "$1" 2>/dev/null || true)"; [ -z "$got" ] || break; sleep 1; done
	echo "   told $1, there are count|last|told $got"
	[ -n "$got" ] || fail "the database does not answer"
	[ "${got##*|}" -ge $(($1 - ${gap:-0})) ] || fail "the database lost rows: $got of $1"
	boxed "pg_amcheck -h 127.0.0.1 -U postgres --install-missing -a" >"$dir/amcheck" 2>&1 || { tail "$dir/amcheck"; fail "the database is damaged"; }
	before="$(written)"
	for _ in $(seq 60); do [ "$(written)" = "$before" ] || return 0; sleep 1; done
	fail "nothing is written any more"
}
# room FILTER waits until a disk counts as empty enough.
room() { until_api 120 /disks ".servers[0].disks[] | select($1) | (.low // \"\") == \"\""; }
# copied APP [PLACE] makes a backup of an app; $copy is its id.
copied() {
	job "$(api POST "/server-apps/$1/copies")"
	until_api 120 "/server-apps/$1/copies" ".copies[0] | .status == \"done\" and .places == [\"$2\"]"
	copy="$(jq -r '.copies[0].id' "$dir/answer")"
}
storage() { until_api "${3:-180}" "/storages/$S" ".state == \"$1\"${2:+ and $2}"; }

step "one disk is no question"
draft stays
jq -e 'has("seats") | not' "$dir/draft" >/dev/null || fail "somebody with one disk is asked: $(cat "$dir/draft")"
install stays ''
began stays

step "an app with a database and a storage on the second disk"
for d in a b; do disk "$d" 40G; done
plug a scsi SERIALA
plug b usb SERIALB
shows SERIALA
shows SERIALB
ends ok POST /disks/erase "$(erase "$(new SERIALA print)" empty Copies '' backups)"
A="$made_disk"
ends ok POST /disks/erase "$(erase "$(new SERIALB print)" empty Big)"
B="$made_disk"
is "$A" here
is "$B" here
api POST /backups-places "{\"kind\":\"disk\",\"name\":\"Copies\",\"disk\":\"$A\"}" >"$dir/place"
P="$(jq -r .place.id "$dir/place")"
api POST /backups-key/saved "{\"id\":\"$(api POST /backups-key/reveal | jq -r .id)\"}" >/dev/null
draft diary
jq -e --arg b "$B" '[.seats[].disk] | length == 3 and index($b) != null and index("") != null' "$dir/draft" >/dev/null || fail "the disks to choose from are $(jq -c .seats "$dir/draft")"
install diary "$B"
runs diary
[ "$(jq -r '[.seat, .seatName] | join(" ")' "$dir/answer")" = "$B Big" ] || fail "the app says it lies elsewhere: $(cat "$dir/answer")"
in_vm "[ -e $top/$B/apps/data/diary/db/PG_VERSION ] && [ ! -e /var/lib/popcan-apps/data/diary ]" || fail "the files of the app lie elsewhere"
S="$(api POST /storages "{\"name\":\"Pictures\",\"disk\":\"$B\",\"usual\":true,\"try\":\"\"}" | jq -r .id)"
storage works '' 600
install album '' "$S"
runs album
bucket="$(api GET /buckets | jq -r '[.. | objects | select(has("storage")) | .name][0]')"
head -c 3000000 /dev/urandom >"$dir/picture"
# put NAME writes the picture into the bucket of the app.
put() {
	got="$(curl -sS -m 60 -o "$dir/answer" -w '%{http_code}' -b "$dir/jar" -X PUT -H 'Content-Type: image/jpeg' -H "Origin: $at" -H 'X-Popcan: 1' --data-binary "@$dir/picture" "$at/api/v1/buckets/$bucket/files/content?name=$1" || true)"
	[[ "$got" = 2* ]]
}
same_picture() { curl -sS -m 60 -b "$dir/jar" "$at/api/v1/buckets/$bucket/files/content?name=$1" | cmp -s - "$dir/picture"; }
put one.jpg || fail "the storage takes nothing: $got $(cat "$dir/answer")"
same_picture one.jpg || fail "the storage answers another file"
main_is_clean

step "a backup of the app goes straight to the other disk, and the app comes back from it"
api PUT /server-apps/diary/copies/plan "{\"preset\":\"full\",\"places\":[\"$P\"]}" >/dev/null
last="$(written)"
copied diary "$P"
sleep 5
[ "$(written)" -gt "$last" ] || fail "the app does not write after its backup"
before="$(written)"
signs_in
job "$(api POST /server-apps/diary/restore "{\"copy\":\"$copy\"}")"
runs diary
[ "$(jq -r .seat "$dir/answer")" = "$B" ] || fail "the restored app lies elsewhere: $(cat "$dir/answer")"
whole "$last"
echo "   before the restore $before, in the backup at least $last"
in_vm "[ ! -e /var/lib/popcan-apps/data/diary ]" || fail "the restore left files on the main disk"

step "the machine starts without the second disk, and the disk comes back"
last="$(written)"
off
at_start a scsi SERIALA
boot
answers
signs_in
is "$B" away
app diary failing disk-away
storage disk-away
runs stays
refused disk-away POST /server-apps/diary/start
refused disk-away POST /server-apps/diary/copies
in_vm "[ ! -e $top/$B ] && [ ! -e /var/lib/popcan-apps/data/diary ]" || fail "something was made for a disk that is away"
main_is_clean
began stays
plug b usb SERIALB
is "$B" here
whole "$last"
storage works
same_picture one.jpg || fail "the storage lost a file"
stays stays

step "the disk is pulled while the database writes, and comes back after some minutes"
for minutes in 0 4; do
	last="$(written)"
	pull b
	is "$B" away
	app diary failing disk-away
	storage disk-away
	! put "away$minutes.jpg" || fail "a storage without its disk takes a file"
	in_vm "! pidof postgres >/dev/null" || fail "the database still runs without its disk"
	sleep $((minutes * 60))
	app diary failing disk-away 10
	main_is_clean
	in_vm "[ ! -e $top/$B ] && [ ! -e /var/lib/popcan-apps/data/diary ]" || fail "something was made for a disk that is away"
	stays stays
	plug b usb SERIALB
	is "$B" here
	whole "$last"
	storage works
	put "back$minutes.jpg" && same_picture one.jpg && same_picture "back$minutes.jpg" || fail "the storage does not go on: $got"
done

step "the second disk gets full"
began stays
# fill FILE FOLDER LEFT makes a file so large that this much is left.
fill() { in_vm "f=\$(df -B1 $2 | awk 'NR == 2 { print \$4 }'); fallocate -l \$((f - $3)) $1 && sync && df -h $2"; }
last="$(written)"
fill "$top/$B/apps/data/diary/db/ballast" "$top/$B" 3221225472
app diary failing disk 300
is "$B" here
until_api 120 "/storages/$S" '.state == "no-writes" or .state == "nearly-full"'
echo "   the storage says $(jq -r .state "$dir/answer")"
! put three.jpg || fail "a storage on a full disk takes a file"
same_picture one.jpg || fail "a storage on a full disk does not answer"
sed 's/diary/journal/' "$dir/diary.yaml" >"$dir/journal.yaml"
until_api 30 /disks ".servers[0].disks[] | select(.id == \"$B\") | .low == \"full\""
draft journal
jq -e --arg b "$B" 'any(.seats[]; .disk == $b and .why == "full")' "$dir/draft" >/dev/null || fail "a full disk can be chosen: $(jq -c .seats "$dir/draft")"
got="$(ask POST /server-apps/journal/apply "$(jq --arg b "$B" '{plan: .plan.hash, yes: true, seat: $b}' "$dir/draft")")"
[[ "$got" = 4* ]] || fail "an app goes to a full disk: $got $(cat "$dir/answer")"
stays stays
in_vm "rm $top/$B/apps/data/diary/db/ballast; sync"
room ".id == \"$B\""
job "$(api POST /server-apps/diary/start)"
whole "$last"
storage works
put three.jpg || fail "the storage takes nothing any more: $got"

step "the main disk gets full"
began diary
fill /var/lib/popcan-apps/data/stays/data/ballast /var/lib/popcan-apps 1400000000
app stays failing disk 300
stays diary
storage works
before="$(written)"
sleep 5
[ "$(written)" -gt "$before" ] || fail "an app on the second disk writes nothing while the main one is full"
in_vm "rm /var/lib/popcan-apps/data/stays/data/ballast; sync"
room .main
job "$(api POST /server-apps/stays/start)"
began stays

step "the disk is taken out while the app runs"
last="$(written)"
signs_in
refused used-by POST "/disks/$B/close" '{}'
runs diary 10
ends ok POST "/disks/$B/close" '{"anyway":true}'
is "$B" closed
until_api 60 /server-apps/diary '.state == "failing" and (.code == "disk-away" or .code == "disk-trouble")'
echo "   the app says $(jq -r .code "$dir/answer")"
in_vm "[ ! -e $top/$B ] && ! pidof postgres >/dev/null" || fail "something still uses a disk that was taken out"
was="$(sum b)"
sleep 20
[ "$was" = "$(sum b)" ] || fail "a disk that was taken out is still written to"
stays stays
ends ok POST "/disks/$B/use" '{}'
whole "$last"
storage works

step "a disk is forgotten, and its app comes back on the main disk"
last="$(written)"
copied diary "$P"
signs_in
ends ok POST "/disks/$B/close" '{"anyway":true}'
ends ok POST "/disks/$B/forget"
until_api 60 /server-apps/diary '.code == "no-data"'
was="$(sum b)"
job "$(api POST /server-apps/diary/restore "{\"copy\":\"$copy\"}")"
whole "$last"
[ "$(jq -r '.seat // ""' <<<"$(api GET /server-apps/diary)")" = "" ] || fail "the app says it lies on a disk that is forgotten"
in_vm "[ -e /var/lib/popcan-apps/data/diary/db/PG_VERSION ]" || fail "the app is not on the main disk"
[ "$was" = "$(sum b)" ] || fail "a forgotten disk was written to"
ends ok POST "/disks/$B/use" '{"name":"Big"}'
is "$B" here
storage works
same_picture one.jpg || fail "the storage lost a file on a disk that was forgotten"
in_vm "[ -e $top/$B/apps/data/diary/db/PG_VERSION ]" || fail "the files on a forgotten disk are gone"

step "erase everything ends the apps and leaves what lies on the disks"
draft journal
install journal "$B"
runs journal
signs_in
api POST /system/reset '{"confirm":"reset"}' >/dev/null
until_api 300 /session '.hasOwner == false'
in_vm "for i in \$(seq 60); do pidof postgres >/dev/null || exit 0; sleep 1; done; exit 1" || fail "an app still runs after everything was erased"
in_vm "[ -e $top/$B/apps/data/journal/db/PG_VERSION ] && [ -e $top/$B/apps/data/diary/db/PG_VERSION ] && [ -n \"\$(ls -A $top/$A/backups)\" ]" || fail "erasing everything took files of a disk"
in_vm "[ -z \"\$(ls -A /var/lib/popcan-apps/data 2>/dev/null)\" ]" || fail "erasing everything left apps on the main disk"
main_is_clean
link="$(in_vm 'podman logs popcan 2>&1; podman exec popcan popcan setup-link 2>&1' | sed -n 's|.*/setup#\([A-Za-z0-9_-]*\).*|\1|p' | tail -n 1)"
rm "$dir/jar"
api POST /session/setup "{\"token\":\"$link\",\"name\":\"Owner\",\"password\":\"$word\"}" >/dev/null
api PUT /settings/serverapps.enabled '{"value":"true"}' >/dev/null
[ "$(api GET /server-apps | jq length)" = 0 ] || fail "an app is left in the list: $(cat "$dir/answer")"
until_api 120 /disks '.servers[0].state == "works"'
echo "   the disks of the new owner: $(jq -c '[.servers[0].disks[] | [.name, .state]]' "$dir/answer")"
draft journal
id="$(api POST /server-apps/journal/apply "$(jq --arg b "$B" '{plan: .plan.hash, yes: true, seat: $b}' "$dir/draft")" | jq -r .job.id)"
until_api 300 "/server-jobs/$id" '.status != "running" and .code == "disk-left"'
in_vm "[ -e $top/$B/apps/data/journal/db/PG_VERSION ]" || fail "a new app took files of an old one away"
install journal "$A"
runs journal
echo "host-disks: apps on a second disk are as they should be"
