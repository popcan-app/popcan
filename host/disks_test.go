package host

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/disks"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	diskA   = "0b1e7a52-3c4d-4e5f-8a9b-0c1d2e3f4a5b"
	diskB   = "7f6e5d4c-3b2a-4190-8f7e-6d5c4b3a2918"
	madeID  = "99999999-8888-4777-8666-555555555555"
	aTB     = 1000 << 20
	someday = "apps/data"
)

// Programs for a machine whose drives are files below $ROOT/dev. What they know of each is below $WORLD:
// blkid/<device> its signature, fs/<device> the files on it, age/<id> how often btrfs wrote it.
var diskPrograms = map[string]string{
	"id": "echo 0", "flock": "", "sleep": "", "sync": "", "chown": "", "modprobe": "", "mdev": "", "fstrim": `echo "fstrim $*" >>"$CALLS"`, "logger": "",
	// The one of busybox leaves a watcher behind for up to a second, with every file open that it was given.
	"timeout": `if [ -e "$WORLD/watcher" ] && (: <&8) 2>/dev/null; then mkdir -p "$ROOT/proc/77/fd"; ln -sf "$ROOT/dev/$(cat "$WORLD/watcher")" "$ROOT/proc/77/fd/8"; fi
while :; do case "$1" in -s) shift 2 ;; *) break ;; esac; done; shift; exec "$@"`,
	"setsid":  `exec "$@"`,
	"dmesg":   `cat "$WORLD/dmesg" 2>/dev/null`,
	"df":      `printf 'x\nx 1 5000 %s 1%% x\n' "${FREE:-900000}"`,
	"install": `a=; while [ $# -gt 0 ]; do case "$1" in -o | -g) shift 2 ;; *) a="$a $1"; shift ;; esac; done; exec /usr/bin/install $a`,
	"stat": `n() { f="$(readlink "$1" || echo "$1")"; cat "$ROOT/sys/class/block/${f##*/}/number" 2>/dev/null; }
case "$*" in
"-c %Y "*) /usr/bin/stat -c %Y "$3" 2>/dev/null || /usr/bin/stat -f %m "$3" ;;
"-L -c %t:%T "*) shift 3; for f; do n "$f" || echo 0:0; done ;;
"-L -c %F:%t:%T "*) shift 3; for f; do v="$(n "$f")" && echo "block special file:$v" || echo "regular file:0:0"; done ;;
esac`,
	"blkid": `for last; do :; done; f="$WORLD/blkid/${last##*/}"
[ -f "$f" ] || exit 2
case "$*" in *" -s "*) sed -n "s/^$3=//p" "$f" ;; *) exit "$(cat "$f.code" 2>/dev/null || echo 0)" ;; esac`,
	"blockdev": `echo "blockdev $1 ${2##*/}" >>"$CALLS"
case "$1" in
--rereadpt) [ ! -e "$WORLD/reread" ] || . "$WORLD/reread" ;;
--setro) echo 1 >"$ROOT/sys/class/block/${2##*/}/ro" ;;
--setrw) echo 0 >"$ROOT/sys/class/block/${2##*/}/ro" ;;
esac`,
	"wipefs": `for last; do :; done; n="${last##*/}"; echo "wipefs $n" >>"$CALLS"
[ ! -e "$WORLD/cut-$n" ] || exit 1
[ ! -e "$WORLD/late-$n" ] || { rm "$WORLD/late-$n"; exit 1; }
rm -rf "$WORLD/blkid/$n" "$WORLD/fs/$n"`,
	"sfdisk": `for last; do :; done; n="${last##*/}"; echo "sfdisk $n" >>"$CALLS"; cat >"$WORLD/table"
[ ! -e "$WORLD/cut-sfdisk" ] || exit 1
d="$ROOT/sys/block/$n"; for p in "$d/$n"*; do [ ! -d "$p" ] || { rm -rf "$p"; rm -f "$ROOT/dev/${p##*/}" "$WORLD/blkid/${p##*/}"; }; done
mkdir "$d/${n}1"; echo 1 >"$d/${n}1/partition"; echo 2048 >"$d/${n}1/start"; echo 4000000 >"$d/${n}1/size"; echo f:f >"$d/${n}1/number"
ln -sf "$(readlink -f "$d")/${n}1" "$ROOT/sys/class/block/${n}1"; : >"$ROOT/dev/${n}1"
echo PTTYPE=gpt >"$WORLD/blkid/$n"; echo PART_ENTRY_NAME=popcan >"$WORLD/blkid/${n}1"`,
	"mkfs.btrfs": `for last; do :; done; n="${last##*/}"; echo "mkfs $n $*" >>"$CALLS"
[ ! -e "$WORLD/cut-mkfs" ] || exit 1
[ ! -e "$WORLD/late-mkfs" ] || { rm "$WORLD/late-mkfs"; exit 1; }
while [ "$1" != -U ]; do shift; done
printf 'TYPE=btrfs\nLABEL=popcan\nUUID=%s\n' "$2" >>"$WORLD/blkid/$n"; echo 7 >"$WORLD/age/$2"
[ ! -e "$WORLD/cut-after-mkfs" ] || kill -9 "$PPID"`,
	"mount": `info="$ROOT/proc/self/mountinfo"; kind= opts= ; echo "mount $*" | sed "s|$ROOT||g" >>"$CALLS"
while :; do case "$1" in -t) kind="$2"; shift 2 ;; -o) opts="$2"; shift 2 ;; --make-*) exit 0 ;; *) break ;; esac; done
case "$opts" in remount*) exit 0 ;; esac
n="${1##*/}"; [ ! -e "$WORLD/broken-$n" ] || exit 1
if [ "$kind" = btrfs ]; then
	id="$(sed -n 's/^UUID=//p' "$WORLD/blkid/$n")"; mkdir -p "$ROOT/sys/fs/btrfs/$id/devices"; cp "$WORLD/age/$id" "$ROOT/sys/fs/btrfs/$id/generation"; : >"$ROOT/sys/fs/btrfs/$id/devices/$n"
fi
[ "$kind" = tmpfs ] || { rmdir "$2"; mv "$WORLD/fs/$n" "$2" 2>/dev/null || mkdir "$2"; }
echo "50 1 0:50 / $2 rw,nosuid - $kind $1 $(cat "$WORLD/super" 2>/dev/null || echo "${opts%%,*}" | sed 's/^nosuid$/rw/; s/^size.*/ro/'),ssd" >>"$info"`,
	"umount": `[ "$1" != -l ] || shift; echo "umount $1" | sed "s|$ROOT||g" >>"$CALLS"; info="$ROOT/proc/self/mountinfo"
[ ! -e "$WORLD/busy" ] || exit 1
n="$(awk -v m="$1" '$5 == m { sub(/.*\//, "", $(NF - 1)); print $(NF - 1) }' "$info")"; [ -n "$n" ] || exit 1
awk -v m="$1" '$5 != m' "$info" >"$info.new"; mv "$info.new" "$info"
mkdir -p "$WORLD/fs"; rm -rf "$WORLD/fs/$n"; mv "$1" "$WORLD/fs/$n"; mkdir "$1"
id="$(sed -n 's/^UUID=//p' "$WORLD/blkid/$n" 2>/dev/null)"; [ -z "$id" ] || [ -e "$WORLD/held" ] || rm -rf "$ROOT/sys/fs/btrfs/$id"`,
	"btrfs": `for last; do :; done; n="${last##*/}"
case "$1 $2" in
"inspect-internal dump-super") id="$(sed -n 's/^UUID=//p' "$WORLD/blkid/$n")"; echo "generation $(cat "$WORLD/age/$id")"; echo "num_devices $(cat "$WORLD/devices-$n" 2>/dev/null || echo 1)" ;;
"device stats") cat "$WORLD/stats" 2>/dev/null || echo "[x].write_io_errs 0" ;;
"filesystem usage") cat "$WORLD/usage" 2>/dev/null || printf '    Device unallocated:\t\t  700000000\nData,single: Size:200000000, Used:100000000 (50.00%%)\n' ;;
"scrub status") cat "$WORLD/scrub" 2>/dev/null ;;
"device scan") ;;
*) echo "btrfs $*" | sed "s|$ROOT||g" >>"$CALLS" ;;
esac`,
	"smartctl": `for last; do :; done; n="${last##*/}"; echo "smartctl $n" >>"$CALLS"; cat "$WORLD/smart-$n" 2>/dev/null || exit 2`,
}

type aDisksMachine struct {
	t                                *testing.T
	root, world, conf, calls, script string
	number                           int
	env                              []string
}

func disksMachine(t *testing.T) *aDisksMachine {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := &aDisksMachine{t: t, root: root, world: filepath.Join(root, "world"), conf: filepath.Join(root, "etc/conf.d/popcan"), calls: filepath.Join(root, "calls"), script: sbin + "popcan-disks", number: 100}
	for path, text := range map[string]string{
		"etc/conf.d/popcan": "MACHINE=pc\nDATA=" + root + "/data\n", "proc/sys/kernel/random/boot_id": "01234567-89ab-4def-8123-456789abcdef\n", "proc/sys/kernel/random/uuid": madeID + "\n",
		"proc/uptime": "50.11 9.0\n", "proc/swaps": "Filename Type Size Used Priority\n", "calls": "", "world/age/x": "", "world/blkid/x": "", "world/fs/x/x": "",
		"proc/self/mountinfo":    "20 1 fe:2 / / rw,relatime - ext4 " + root + "/dev/vda2 rw\n21 20 0:5 / /proc rw - proc proc rw\n40 20 0:40 / " + root + "/var/lib/popcan-disks rw shared:9 - tmpfs popcan-disks ro\n",
		"var/lib/popcan-disks/x": "", "data/host/x": "",
	} {
		m.write(path, text)
	}
	m.remove("var/lib/popcan-disks/x")
	m.drive("vda", "virtio1", 20*aTB, "", "0x1af4", "", "")
	m.part("vda", 1, "TYPE=vfat", "UUID=1A2B-3C4D")
	m.part("vda", 2, "TYPE=ext4", "UUID=11111111-2222-4333-8444-555555555555")
	return m
}

func (m *aDisksMachine) write(path, text string) {
	m.t.Helper()
	write(m.t, filepath.Join(m.root, path), text, 0o644)
}

func (m *aDisksMachine) remove(path string) {
	m.t.Helper()
	if err := os.RemoveAll(filepath.Join(m.root, path)); err != nil {
		m.t.Fatal(err)
	}
}

func (m *aDisksMachine) has(path string) bool {
	_, err := os.Lstat(filepath.Join(m.root, path))
	return err == nil
}

// drive plugs one in: bus is a part of its path below /sys/devices.
func (m *aDisksMachine) drive(name, bus string, size int64, table, maker, model, serial string) {
	m.t.Helper()
	m.number++
	at := "sys/devices/" + bus + "/" + name
	m.write(at+"/size", strconv.FormatInt(size/512, 10))
	m.write(at+"/diskseq", strconv.Itoa(m.number))
	m.write(at+"/number", fmt.Sprintf("8:%x\n", m.number*16))
	m.write(at+"/ro", "0\n")
	m.write(at+"/queue/rotational", "1\n")
	m.write(at+"/device/vendor", maker+"  \n")
	m.write(at+"/device/model", model+"  \n")
	if serial != "" {
		m.write(at+"/device/vpd_pg80", "\x00\x80\x00\x08"+serial)
	}
	for _, dir := range []string{"sys/block/", "sys/class/block/"} {
		m.link(filepath.Join(m.root, at), dir+name)
	}
	m.write("dev/"+name, "")
	if err := os.Truncate(filepath.Join(m.root, "dev", name), size); err != nil {
		m.t.Fatal(err)
	}
	if table != "" {
		m.write("world/blkid/"+name, table+"\n")
	}
}

func (m *aDisksMachine) link(target, path string) {
	m.t.Helper()
	full := filepath.Join(m.root, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.Symlink(target, full); err != nil {
		m.t.Fatal(err)
	}
}

func (m *aDisksMachine) part(drive string, n int, says ...string) {
	m.t.Helper()
	name := drive + strconv.Itoa(n)
	at := "sys/block/" + drive + "/" + name
	m.write(at+"/partition", strconv.Itoa(n))
	m.write(at+"/start", "2048")
	m.write(at+"/size", strconv.Itoa(4000000+n))
	m.write(at+"/number", fmt.Sprintf("8:%x\n", m.number*16+n))
	full, err := filepath.EvalSymlinks(filepath.Join(m.root, at))
	if err != nil {
		m.t.Fatal(err)
	}
	m.link(full, "sys/class/block/"+name)
	m.write("dev/"+name, "")
	m.write("world/blkid/"+name, strings.Join(says, "\n")+"\n")
}

func (m *aDisksMachine) pull(drive string) {
	m.t.Helper()
	at, err := filepath.EvalSymlinks(filepath.Join(m.root, "sys/block", drive))
	if err != nil {
		m.t.Fatal(err)
	}
	for _, dir := range []string{"sys/block/", "sys/class/block/", "dev/"} {
		for _, p := range []string{"", "1", "2"} {
			m.remove(dir + drive + p)
		}
	}
	if err := os.RemoveAll(at); err != nil {
		m.t.Fatal(err)
	}
}

// popcan plugs in a disk of a Popcan with this id.
func (m *aDisksMachine) popcan(name, id, serial string, age int) {
	m.t.Helper()
	m.drive(name, "pci/ata1", 4*aTB, "PTTYPE=gpt", "ATA", "Example 4000", serial)
	m.part(name, 1, "TYPE=btrfs", "LABEL=popcan", "UUID="+id, "PART_ENTRY_NAME=popcan")
	m.write("world/age/"+id, fmt.Sprintln(age))
}

func (m *aDisksMachine) listed(id string, more ...string) {
	m.t.Helper()
	m.write("var/lib/popcan-disk-list/"+id, "format 1\n"+strings.Join(more, "\n")+"\n")
}

func (m *aDisksMachine) run(word string) string {
	m.t.Helper()
	write(m.t, m.calls, "", 0o644)
	cmd := exec.Command("sh", m.script, word, m.conf, m.root)
	cmd.Env = append(programs(m.t, diskPrograms), append([]string{"CALLS=" + m.calls, "ROOT=" + m.root, "WORLD=" + m.world}, m.env...)...)
	out, err := cmd.CombinedOutput()
	log, _ := os.ReadFile(filepath.Join(m.root, "var/log/popcan-disks.log"))
	if err != nil {
		m.t.Fatal(word, err, string(out), string(log))
	}
	if bytes.Contains(log, []byte("not found")) || bytes.Contains(log, []byte("rror")) {
		m.t.Error("the log:", string(log))
	}
	return read(m.t, m.calls)
}

func (m *aDisksMachine) report() *wire.Disks {
	m.t.Helper()
	text := read(m.t, filepath.Join(m.root, "run/popcan-host/disks"))
	d := disks.Parse([]byte(text))
	if d == nil || d.Fit() == nil {
		m.t.Fatalf("the server cannot read\n%s", text)
	}
	if n := strings.Count(text, "\ndrive "); n != len(d.Drives) {
		m.t.Errorf("the server reads %d of %d drives in\n%s", len(d.Drives), n, text)
	}
	return d
}

func (m *aDisksMachine) see() *wire.Disks {
	m.t.Helper()
	m.run("see")
	return m.report()
}

// wish does what the server wishes, and says how it ended.
func (m *aDisksMachine) wish(words string) (code, calls string) {
	m.t.Helper()
	m.number++
	word, rest, _ := strings.Cut(words, " ")
	m.write("data/host/disks", strings.TrimSpace(fmt.Sprintf("%s %d %s", word, 1798790400000+m.number, rest))+"\n")
	calls = m.run("wish")
	d := m.report()
	if d.Number != 1798790400000+int64(m.number) {
		m.t.Errorf("%s was not taken up", words)
	}
	return d.Ended, calls
}

func (m *aDisksMachine) driveOf(d *wire.Disks, serial string) wire.Drive {
	m.t.Helper()
	for _, v := range d.Drives {
		if v.Serial == serial {
			return v
		}
	}
	m.t.Fatalf("no drive %s in %+v", serial, d.Drives)
	return wire.Drive{}
}

func (m *aDisksMachine) state(d *wire.Disks, id string) wire.DiskState {
	for _, v := range d.Disks {
		if v.ID == id {
			return v.State
		}
	}
	return "not listed"
}

var changes = regexp.MustCompile(`(?m)^(wipefs|sfdisk|mkfs|blockdev --setrw).*$`)

func (m *aDisksMachine) changedNothing(calls string) {
	m.t.Helper()
	if found := changes.FindAllString(calls, -1); found != nil {
		m.t.Errorf("something was changed: %v", found)
	}
}

func TestTheReportNamesEachDriveAsItIs(t *testing.T) {
	t.Parallel()
	m := disksMachine(t)
	m.drive("sdb", "pci/usb2/2-1", 2*aTB, "PTTYPE=dos", "Seagate", "Expansion", "NA8X5678")
	m.part("sdb", 1, "PART_ENTRY_NAME=x")
	m.part("sdb", 2, "TYPE=ntfs", "LABEL=FAMILY Ü 100%\n-", "UUID=01D2C3B4A5968778")
	m.drive("sdc", "pci/ata2", 2*aTB, "TYPE=linux_raid_member\nLABEL=-", "", "", "")
	m.drive("sdd", "pci/ata3", 2*aTB, "PTTYPE=gpt", "", "Locked", "L1")
	m.part("sdd", 1, "TYPE=crypto_LUKS")
	m.drive("sde", "pci/ata4", 2*aTB, "", "", "Noise", "N1")
	write(t, filepath.Join(m.root, "dev/sde"), "noise", 0o644)
	m.drive("loop3", "virtual", 2*aTB, "", "", "", "LOOP")
	m.popcan("sdf", diskA, "ZTT01234", 50)
	m.drive("sdg", "pci/ata5", 2*aTB, "PTTYPE=gpt", "", "Half", "H1")
	m.part("sdg", 1, "TYPE=btrfs", "UUID="+diskB, "PART_ENTRY_NAME=popcan")
	m.write("world/age/"+diskB, "9\n")
	m.write("world/devices-sdg1", "2\n")
	d := m.see()
	if d.Kind != "pc" || d.Boot != "0123456789ab4def" || time.Since(time.Unix(d.At, 0)) > time.Minute || len(d.Drives) != 7 || len(d.Disks) != 0 {
		t.Errorf("%+v", d)
	}
	for serial, want := range map[string]wire.DriveContents{"NA8X5678": wire.DriveFiles, "L1": wire.DriveLocked, "N1": wire.DriveUnknown, "ZTT01234": wire.DrivePopcan, "H1": wire.DriveMember} {
		if got := m.driveOf(d, serial).Contents; got != want {
			t.Errorf("%s is %s and not %s", serial, got, want)
		}
	}
	if d.Drives[len(d.Drives)-1].Contents != wire.DriveSystem {
		t.Errorf("the drive of the system: %+v", d.Drives)
	}
	usb := m.driveOf(d, "NA8X5678")
	if usb.Bus != "usb" || usb.Maker != "Seagate" || usb.Size != 2*aTB || !usb.Turning || len(usb.Parts) != 2 || usb.Parts[1].Type != "ntfs" || usb.Parts[1].Label != "FAMILY Ü 100%" {
		t.Errorf("%+v", usb)
	}
	if v := m.driveOf(d, "ZTT01234"); v.Bus != "sata" || v.Maker != "" || v.Parts[0].ID != diskA {
		t.Errorf("%+v", v)
	}
	again := m.see()
	if m.driveOf(again, "NA8X5678").Print != usb.Print {
		t.Error("a drive has another print at each look")
	}
	m.pull("sdb")
	m.drive("sdb", "pci/usb2/2-1", 2*aTB, "PTTYPE=dos", "Seagate", "Expansion", "NA8X5678")
	m.part("sdb", 1, "PART_ENTRY_NAME=x")
	m.part("sdb", 2, "TYPE=ntfs", "LABEL=FAMILY Ü 100%", "UUID=01D2C3B4A5968778")
	if m.driveOf(m.see(), "NA8X5678").Print == usb.Print {
		t.Error("a drive that was unplugged keeps its print")
	}
}

func TestAnEmptyDriveBecomesADisk(t *testing.T) {
	t.Parallel()
	m := disksMachine(t)
	m.drive("sdb", "pci/ata1", 4*aTB, "", "ATA", "Example 4000", "ZTT01234")
	v := m.driveOf(m.see(), "ZTT01234")
	if v.Contents != wire.DriveEmpty {
		t.Fatalf("%+v", v)
	}
	code, calls := m.wish("erase " + v.Print + " empty")
	d := m.report()
	if code != "ok" || d.Made != madeID || m.state(d, madeID) != wire.DiskHere {
		t.Fatalf("%s %+v\n%s", code, d, read(t, filepath.Join(m.root, "var/log/popcan-disks.log")))
	}
	contains(t, calls, "wipefs sdb\nsfdisk sdb\nmkfs sdb1 -q -K -L popcan -U "+madeID+" -d single -m dup --csum crc32c -n 16384 -s 4096 -O block-group-tree,free-space-tree,no-holes ",
		"mount -t btrfs -o nosuid,nodev,noatime,skip_balance,device=/dev/sdb1 /dev/sdb1 /var/lib/popcan-disks/"+madeID+"\n")
	if strings.Contains(calls, "-f") || strings.Contains(calls, "vda") {
		t.Error("by force, or the wrong drive:", calls)
	}
	contains(t, read(t, filepath.Join(m.world, "table")), fmt.Sprintf("start=2048, size=%d, ", (4*aTB-201<<20)/512), "name=popcan\n")
	if got := read(t, filepath.Join(m.root, "var/lib/popcan-disks", madeID, ".popcan-disk")); got != "popcan-disk 1\nid "+madeID+"\n" {
		t.Error(got)
	}
	for _, f := range []string{"cards", "backups", "apps/data", "apps/shared"} {
		if !m.has("var/lib/popcan-disks/" + madeID + "/" + f) {
			t.Error("no", f)
		}
	}
	if disk := d.Disks[0]; disk.Free != 800000000 || disk.Size != 4000000*512 {
		t.Errorf("%+v", disk)
	}
	m.changedNothing(m.run("wish"))
	m.run("wish")
	if n := strings.Count(read(t, filepath.Join(m.root, "var/log/popcan-disks.log")), ": erasing "); n != 1 {
		t.Error("the same number erased", n, "times")
	}
}

// Each of these is a reason on its own, so everything else speaks for erasing the drive.
func TestWhatSpeaksAgainstErasing(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		before, after func(m *aDisksMachine)
		expect, want  string
		serial        string
	}{
		"nothing speaks against it":     {want: "ok"},
		"the page saw it empty":         {expect: "empty", want: "changed"},
		"another print":                 {after: func(m *aDisksMachine) { m.write("world/blkid/sdb1", "TYPE=ntfs\nLABEL=OTHER\n") }, want: "changed"},
		"exchanged":                     {after: func(m *aDisksMachine) { m.write("sys/block/sdb/diskseq", "999\n") }, want: "changed"},
		"gone":                          {after: func(m *aDisksMachine) { m.pull("sdb") }, want: "changed"},
		"exchanged in the last moment":  {after: func(m *aDisksMachine) { m.write("world/reread", `echo 999 >"$ROOT/sys/block/sdb/diskseq"`) }, want: "changed"},
		"an old wish":                   {after: func(m *aDisksMachine) { m.age(-3 * time.Minute) }, want: "old"},
		"a wish from the future":        {after: func(m *aDisksMachine) { m.age(5 * time.Minute) }, want: "old"},
		"the drive of the system":       {serial: "", want: "used"},
		"mounted":                       {after: func(m *aDisksMachine) { m.mounted("8:1", "/mnt", "ntfs", "/dev/sdb1") }, want: "used"},
		"in a btrfs that no list shows": {after: func(m *aDisksMachine) { m.write("sys/fs/btrfs/"+diskB+"/devices/sdb1", "") }, want: "used"},
		"swap":                          {after: func(m *aDisksMachine) { m.write("proc/swaps", "Filename\n"+m.root+"/dev/sdb1 partition 1 0 -2\n") }, want: "used"},
		"held by another device":        {after: func(m *aDisksMachine) { m.write("sys/block/sdb/sdb1/holders/dm-0", "") }, want: "used"},
		"named in fstab by path":        {after: func(m *aDisksMachine) { m.write("etc/fstab", m.root+"/dev/sdb1 /films ntfs noauto 0 0\n") }, want: "used"},
		"named in fstab by its id":      {after: func(m *aDisksMachine) { m.write("etc/fstab", "# x\nUUID=01D2C3B4A5968778 /films ntfs noauto 0 0\n") }, want: "used"},
		"named in fstab by its label":   {after: func(m *aDisksMachine) { m.write("etc/fstab", "LABEL=\"FAMILY\" /films ntfs noauto 0 0\n") }, want: "used"},
		"the sticks of Alpine's fstab":  {after: func(m *aDisksMachine) { m.write("etc/fstab", "/dev/usbdisk /media/usb vfat noauto 0 0\n") }, want: "ok"},
		"a program has it open":         {after: func(m *aDisksMachine) { m.link(m.root+"/dev/sdb", "proc/77/fd/5") }, want: "used"},
		"the kernel refuses":            {after: func(m *aDisksMachine) { m.write("world/reread", "exit 1") }, want: "used"},
		"wipefs refuses at once":        {after: func(m *aDisksMachine) { m.write("world/cut-sdb1", "") }, want: "used"},
		"the system is not found":       {after: func(m *aDisksMachine) { m.write("proc/self/mountinfo", "20 1 0:3 / / rw - overlay overlay rw\n") }, want: "used"},
		"another one has its number":    {before: func(m *aDisksMachine) { m.drive("sdc", "pci/usb3", 2*aTB, "TYPE=xfs", "x", "y", "NA8X5678") }, want: "double"},
		"on the list": {before: func(m *aDisksMachine) {
			m.write("world/blkid/sdb1", "TYPE=btrfs\nPART_ENTRY_NAME=popcan\nUUID="+diskA+"\n")
			m.write("world/age/"+diskA, "9\n")
			m.listed(diskA, "closed 1")
		}, want: "used"},
		"on the list and open": {before: func(m *aDisksMachine) {
			m.write("world/blkid/sdb1", "TYPE=btrfs\nPART_ENTRY_NAME=popcan\nUUID="+diskA+"\n")
			m.write("world/age/"+diskA, "9\n")
			m.listed(diskA)
		}, want: "used"},
		"too small": {before: func(m *aDisksMachine) { m.write("sys/block/sdb/size", "2000000") }, want: "failed"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := disksMachine(t)
			m.drive("sdb", "pci/usb2/2-1", 2*aTB, "PTTYPE=dos", "Seagate", "Expansion", "NA8X5678")
			m.part("sdb", 1, "TYPE=ntfs", "LABEL=FAMILY", "UUID=01D2C3B4A5968778")
			if tt.before != nil {
				tt.before(m)
			}
			d := m.see()
			serial, expect := "NA8X5678", "files"
			if name == "the drive of the system" {
				serial = ""
			}
			if tt.expect != "" {
				expect = tt.expect
			}
			print := m.driveOf(d, serial).Print
			m.number++
			m.write("data/host/disks", fmt.Sprintf("erase %d %s %s\n", m.number, print, expect))
			if tt.after != nil {
				tt.after(m)
			}
			calls := m.run("wish")
			if got := m.report().Ended; got != tt.want {
				t.Errorf("ended %q and not %q\n%s", got, tt.want, read(t, filepath.Join(m.root, "var/log/popcan-disks.log")))
			}
			if tt.want == "ok" {
				contains(t, calls, "mkfs sdb1")
				return
			}
			if name == "wipefs refuses at once" {
				calls = strings.ReplaceAll(calls, "wipefs sdb1\n", "")
			}
			m.changedNothing(calls)
			if m.has("var/lib/popcan-disk-list/unfinished") || m.has("var/lib/popcan-disk-list/"+madeID) {
				t.Error("something of the order stays")
			}
		})
	}
}

func TestAnEraseIsNotInItsOwnWay(t *testing.T) {
	t.Parallel()
	m := disksMachine(t)
	m.popcan("sdb", diskA, "ZTT01234", 7)
	m.write("world/watcher", "sdb")
	v := m.driveOf(m.see(), "ZTT01234")
	if code, calls := m.wish("erase " + v.Print + " files"); code != "ok" {
		t.Fatal(code, calls)
	}
}

func (m *aDisksMachine) age(by time.Duration) {
	m.t.Helper()
	at := time.Now().Add(by)
	if err := os.Chtimes(filepath.Join(m.root, "data/host/disks"), at, at); err != nil {
		m.t.Fatal(err)
	}
}

func (m *aDisksMachine) mounted(number, at, kind, source string) {
	m.t.Helper()
	p := "proc/self/mountinfo"
	m.write(p, read(m.t, filepath.Join(m.root, p))+"60 1 "+number+" / "+at+" rw - "+kind+" "+m.root+source+" rw\n")
}

func TestTwoDrivesThatLookAlike(t *testing.T) {
	t.Parallel()
	m := disksMachine(t)
	for _, name := range []string{"vdb", "vdc"} {
		m.drive(name, "pci/virtio"+name[2:], 2*aTB, "TYPE=ext4", "0x1af4", "", "")
	}
	m.pull("vda")
	m.drive("vda", "virtio1", 20*aTB, "", "0x1af4", "", "SYSTEM")
	m.part("vda", 2, "TYPE=ext4")
	d := m.see()
	if code, calls := m.wish("erase " + m.driveOf(d, "").Print + " files"); code != "double" {
		t.Error(code, calls)
	} else {
		m.changedNothing(calls)
	}
}

func TestOnlyALineInTheKnownFormIsAWish(t *testing.T) {
	t.Parallel()
	m := disksMachine(t)
	m.see()
	refused := strings.Split(strings.TrimSuffix(read(t, "testdata/disks/wishes-refused.txt"), "\n"), "\n")
	refused = append(refused, "look 1\nlook 2", "look  1", " look 1", "look 1 ", "look\t1", "look 1%00", "look 1\x00", "use 1 "+diskA+" older "+strings.Repeat("x", 4096), "look $(id)", "'look' 1", "", "-n 1", "wish 1", "tell 1", "see 1")
	for _, line := range refused {
		m.write("data/host/disks", line+"\n")
		if m.run("wish"); m.report().Did != "" || m.has("var/lib/popcan-disk-list/asked") {
			t.Fatalf("taken up: %q", line)
		}
	}
	accepted := strings.Split(strings.TrimSpace(read(t, "testdata/disks/wishes.txt")), "\n")
	slices.Reverse(accepted)
	for _, line := range accepted {
		m.write("data/host/disks", line+"\n")
		m.run("wish")
		if d := m.report(); !strings.HasPrefix(line+" ", fmt.Sprintf("%s %d ", d.Did, d.Number)) || d.Ended == "" {
			t.Errorf("not taken up: %q %+v", line, d)
		}
	}
	m.remove("data/host/disks")
	m.write("elsewhere", "look 77\n")
	m.link(filepath.Join(m.root, "elsewhere"), "data/host/disks")
	if m.run("wish"); m.report().Number == 77 {
		t.Error("a link was followed")
	}
}

func TestAnEraseThatIsCutOff(t *testing.T) {
	t.Parallel()
	for cut, want := range map[string]string{"cut-sdb": "failed", "cut-sfdisk": "failed", "cut-mkfs": "failed"} {
		t.Run(cut, func(t *testing.T) {
			t.Parallel()
			m := disksMachine(t)
			m.drive("sdb", "pci/ata1", 2*aTB, "PTTYPE=dos", "", "Example", "S1")
			m.part("sdb", 1, "TYPE=ntfs")
			write(t, filepath.Join(m.root, "dev/sdb"), "x", 0o644)
			v := m.driveOf(m.see(), "S1")
			m.write("world/"+cut, "")
			if code, _ := m.wish("erase " + v.Print + " files"); code != want {
				t.Error(code)
			}
			d := m.report()
			v = m.driveOf(d, "S1")
			if v.Contents != wire.DriveUnfinished || len(d.Disks) != 0 {
				t.Fatalf("%+v", d)
			}
			m.remove("world/" + cut)
			if code, _ := m.wish("erase " + v.Print + " files"); code != "ok" || m.driveOf(m.report(), "S1").Contents != wire.DrivePopcan {
				t.Error(code, "does not go the second time")
			}
			if m.has("var/lib/popcan-disk-list/unfinished") {
				t.Error("it stays unfinished")
			}
		})
	}
}

func TestAnEraseWaitsForThePartsToComeBack(t *testing.T) {
	t.Parallel()
	for _, late := range []string{"late-sdb1", "late-mkfs"} {
		m := disksMachine(t)
		m.drive("sdb", "pci/ata1", 2*aTB, "PTTYPE=dos", "", "Example", "S1")
		m.part("sdb", 1, "TYPE=ntfs")
		v := m.driveOf(m.see(), "S1")
		m.write("world/"+late, "")
		if code, _ := m.wish("erase " + v.Print + " files"); code != "ok" || m.has("world/"+late) {
			t.Error(late, code)
		}
	}
}

func TestAnEraseThatTheEndOfTheMachineCutsOff(t *testing.T) {
	t.Parallel()
	for _, made := range []bool{true, false} {
		m := disksMachine(t)
		m.popcan("sdb", madeID, "S1", 7)
		who := fmt.Sprintf("%d sata - Example%%204000 S1", 4*aTB)
		if !made {
			m.write("world/blkid/sdb1", "PART_ENTRY_NAME=popcan\n")
		}
		m.write("var/lib/popcan-disk-list/doing", "erase 5 writes "+madeID+" "+who+"\n")
		m.write("var/lib/popcan-disk-list/wish", "erase 5\n")
		calls := m.run("see")
		m.changedNothing(calls)
		d := m.report()
		if made && (d.Ended != "ok" || d.Made != madeID || m.state(d, madeID) != wire.DiskHere) {
			t.Errorf("%+v", d)
		}
		if !made && (d.Ended != "cut-off" || len(d.Disks) != 0 || m.driveOf(d, "S1").Contents != wire.DriveUnfinished) {
			t.Errorf("%+v", d)
		}
		if m.has("var/lib/popcan-disk-list/doing") {
			t.Error("the order goes on")
		}
		if !made {
			continue
		}
		// The script was stopped once the new disk was open.
		m.write("var/lib/popcan-disk-list/doing", "erase 6 writes "+madeID+" "+who+"\n")
		m.write("var/lib/popcan-disk-list/wish", "erase 6\n")
		m.write("world/broken-sdb1", "")
		if d := m.see(); d.Ended != "ok" || d.Number != 6 || m.state(d, madeID) != wire.DiskHere {
			t.Errorf("open already: %+v", d)
		}
	}
	m := disksMachine(t)
	m.write("var/lib/popcan-disk-list/doing", "erase 5 begun\n")
	if d := m.see(); d.Ended != "cut-off" || m.has("var/lib/popcan-disk-list/unfinished") {
		t.Errorf("%+v", d)
	}
}

func TestHowADiskOfTheListIs(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		world func(m *aDisksMachine)
		more  []string
		want  wire.DiskState
	}{
		"there":                       {want: wire.DiskHere},
		"not there":                   {world: func(m *aDisksMachine) { m.pull("sdb") }, want: wire.DiskAway},
		"closed":                      {more: []string{"closed 1"}, want: wire.DiskClosed},
		"does not open":               {world: func(m *aDisksMachine) { m.write("world/broken-sdb1", "") }, want: wire.DiskBroken},
		"one behind after a cut":      {more: []string{"seen 51"}, want: wire.DiskHere},
		"older than last time":        {more: []string{"seen 52"}, want: wire.DiskOlder},
		"two of them":                 {world: func(m *aDisksMachine) { m.popcan("sdc", diskA, "S2", 50) }, want: wire.DiskDouble},
		"turned read-only":            {world: func(m *aDisksMachine) { m.write("world/super", "ro") }, want: wire.DiskReadOnly},
		"a link in place of a folder": {world: func(m *aDisksMachine) { m.link("/etc", "world/fs/sdb1/apps") }, want: wire.DiskBroken},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := disksMachine(t)
			m.popcan("sdb", diskA, "S1", 50)
			m.listed(diskA, tt.more...)
			if tt.world != nil {
				tt.world(m)
			}
			for range 2 {
				m.changedNothing(m.run("see"))
				if got := m.state(m.report(), diskA); got != tt.want {
					t.Errorf("%s and not %s", got, tt.want)
				}
			}
			open := tt.want == wire.DiskHere || tt.want == wire.DiskReadOnly
			if m.has("var/lib/popcan-disks/"+diskA) != open {
				t.Error("the folder is there:", !open)
			}
			if tt.want == wire.DiskBroken {
				if calls := m.run("see"); strings.Contains(calls, "mount -t") {
					t.Error("it is tried again and again:", calls)
				}
			}
		})
	}
}

func TestAFullDiskIsLookedAtSoon(t *testing.T) {
	t.Parallel()
	m := disksMachine(t)
	m.popcan("sdb", diskA, "S1", 50)
	m.listed(diskA)
	for usage, want := range map[string]bool{"100000000": true, "40000000000": false} {
		m.write("world/usage", "    Device unallocated:\t\t  "+usage+"\nData,single: Size:200000000, Used:100000000 (50.00%)\n")
		m.see()
		if got := m.has("run/popcan-disks/again"); got != want {
			t.Errorf("with %s free somebody looks again soon: %v", usage, got)
		}
	}
}

func TestADiskThatIsPulledAndComesBack(t *testing.T) {
	t.Parallel()
	m := disksMachine(t)
	m.popcan("sdb", diskA, "S1", 50)
	m.listed(diskA)
	m.see()
	m.write("world/held", "")
	m.pull("sdb")
	if got := m.state(m.see(), diskA); got != wire.DiskAway {
		t.Error(got)
	}
	if got := strings.TrimSpace(read(t, filepath.Join(m.root, "run/popcan-disks/again"))); got != "10" {
		t.Error("nobody looks again soon:", got)
	}
	m.popcan("sdc", diskA, "S1", 50)
	if calls := m.run("see"); strings.Contains(calls, "mount -t btrfs") {
		t.Error("the kernel still has the one of before:", calls)
	}
	m.write("run/popcan-disks/gone."+diskA, fmt.Sprintln(time.Now().Unix()-301))
	if got := m.state(m.see(), diskA); got != wire.DiskHeld {
		t.Error(got)
	}
	m.remove("world/held")
	m.remove("sys/fs/btrfs/" + diskA)
	if got := m.state(m.see(), diskA); got != wire.DiskHere {
		t.Error(got)
	}
}

func TestADiskIsClosedOnlyWithProof(t *testing.T) {
	t.Parallel()
	m := disksMachine(t)
	m.popcan("sdb", diskA, "S1", 50)
	m.listed(diskA)
	m.see()
	for _, why := range []string{"world/busy", "world/held"} {
		m.write(why, "")
		if code, _ := m.wish("close " + diskA); code != "busy" {
			t.Errorf("%s: %s", why, code)
		}
		if got := m.state(m.report(), diskA); got != wire.DiskHere {
			t.Errorf("%s: a disk in use is %s", why, got)
		}
		m.remove(why)
	}
	m.write("world/scrub", "Status:           running\nBytes scrubbed:   4.00GiB  (41.90%)\n")
	if code, calls := m.wish("check " + diskA); code != "ok" || !strings.Contains(calls, "btrfs scrub start -c 3 /var/lib/popcan-disks/"+diskA) {
		t.Error(code, calls)
	}
	if w := m.report().Works; len(w) != 1 || w[0].Percent != 41 || w[0].Disk != diskA {
		t.Errorf("%+v", w)
	}
	if code, calls := m.wish("check " + diskA); code != "ok" || strings.Contains(calls, "scrub start") {
		t.Error("a second check:", code, calls)
	}
	if code, _ := m.wish("close " + diskA); code != "working" {
		t.Error(code)
	}
	m.listed(diskA, "check "+strconv.FormatInt(time.Now().Unix()-60, 10))
	m.write("world/scrub", "Status:           finished\n")
	if d := m.see(); len(d.Works) != 0 || d.Disks[0].Checked == 0 {
		t.Errorf("%+v", d)
	}
	if code, _ := m.wish("forget " + diskA); code != "busy" {
		t.Error(code)
	}
	if code, _ := m.wish("close " + diskA); code != "ok" || m.state(m.report(), diskA) != wire.DiskClosed || m.has("var/lib/popcan-disks/"+diskA) {
		t.Error(code, m.state(m.report(), diskA))
	}
	if got := m.state(m.see(), diskA); got != wire.DiskClosed {
		t.Error("a closed disk opens by itself:", got)
	}
	if code, _ := m.wish("check " + diskA); code != "away" {
		t.Error(code)
	}
	if code, _ := m.wish("use " + diskA); code != "ok" || m.state(m.report(), diskA) != wire.DiskHere {
		t.Error(code)
	}
	if code, _ := m.wish("close " + diskA); code != "ok" {
		t.Error(code)
	}
	m.pull("sdb")
	m.see()
	m.popcan("sdb", diskA, "S1", 50)
	if got := m.state(m.see(), diskA); got != wire.DiskHere {
		t.Error("it was away in between:", got)
	}
}

func TestUsingADiskOfSomebodyElse(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		world func(m *aDisksMachine)
		word  string
		want  string
	}{
		"a disk of a Popcan":    {want: "ok"},
		"not there":             {world: func(m *aDisksMachine) { m.pull("sdb") }, want: "away"},
		"two of them":           {world: func(m *aDisksMachine) { m.popcan("sdc", diskA, "S2", 50) }, want: "double"},
		"a btrfs of a stranger": {world: func(m *aDisksMachine) { m.write("world/blkid/sdb1", "TYPE=btrfs\nUUID="+diskA+"\n") }, want: "foreign"},
		"one half of two":       {world: func(m *aDisksMachine) { m.write("world/devices-sdb1", "2\n") }, want: "foreign"},
		"a link named apps":     {world: func(m *aDisksMachine) { m.link("/etc", "world/fs/sdb1/apps") }, want: "foreign"},
		"a file named backups":  {world: func(m *aDisksMachine) { m.write("world/fs/sdb1/backups", "") }, want: "foreign"},
		"a pipe as its mark": {world: func(m *aDisksMachine) {
			if err := syscall.Mkfifo(filepath.Join(m.root, "world/fs/sdb1/.popcan-disk"), 0o644); err != nil {
				m.t.Fatal(err)
			}
		}, want: "foreign"},
		"a huge mark": {world: func(m *aDisksMachine) {
			m.write("world/fs/sdb1/.popcan-disk", "")
			if err := os.Truncate(filepath.Join(m.root, "world/fs/sdb1/.popcan-disk"), 100*aTB); err != nil {
				m.t.Fatal(err)
			}
		}, want: "ok"},
		"does not open":     {world: func(m *aDisksMachine) { m.write("world/broken-sdb1", "") }, want: "broken"},
		"older":             {world: func(m *aDisksMachine) { m.listed(diskA, "seen 60") }, want: "older"},
		"older, with a yes": {world: func(m *aDisksMachine) { m.listed(diskA, "seen 60") }, word: " older", want: "ok"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := disksMachine(t)
			m.popcan("sdb", diskA, "S1", 50)
			m.write("world/fs/sdb1/cards/card", "x")
			if tt.world != nil {
				tt.world(m)
			}
			was := m.state(m.see(), diskA)
			code, calls := m.wish("use " + diskA + tt.word)
			m.changedNothing(calls)
			d := m.report()
			if code != tt.want {
				t.Errorf("%s and not %s", code, tt.want)
			}
			if got := m.state(d, diskA); tt.want == "ok" && got != wire.DiskHere || tt.want != "ok" && got != was {
				t.Errorf("it was %s and is %s", was, got)
			}
			if tt.want != "ok" {
				return
			}
			if read(t, filepath.Join(m.root, "var/lib/popcan-disks", diskA, "cards/card")) != "x" {
				t.Error("its files")
			}
			if code, _ := m.wish("close " + diskA); code != "ok" {
				t.Error(code)
			}
			if code, _ := m.wish("forget " + diskA); code != "ok" || m.state(m.report(), diskA) != "not listed" {
				t.Error(code)
			}
			if got := m.driveOf(m.see(), "S1").Contents; got != wire.DrivePopcan {
				t.Error("after that it is", got)
			}
		})
	}
}

func TestAForeignDiskIsOnlyLookedAt(t *testing.T) {
	t.Parallel()
	m := disksMachine(t)
	m.drive("sdb", "pci/usb2/2-1", 2*aTB, "PTTYPE=gpt", "Seagate", "Expansion", "S1")
	m.part("sdb", 1, "TYPE=vfat")
	m.part("sdb", 2, "TYPE=ext4", "LABEL=FAMILY")
	for _, f := range []string{"world/fs/sdb2/Photos/x", "world/fs/sdb2/Tax/x", "world/fs/sdb2/.hidden/x", "world/fs/sdb2/a\nguest b", "world/fs/sdb2/-"} {
		m.write(f, "")
	}
	m.popcan("sdc", diskA, "S2", 9)
	m.listed(diskA)
	d := m.see()
	v := m.driveOf(d, "S1")
	code, calls := m.wish("guest " + v.Print)
	m.changedNothing(calls)
	contains(t, calls, "blockdev --setro sdb2\nblockdev --setro sdb\n", "mount -t ext4 -o ro,nosuid,nodev,noexec,noload /dev/sdb2 /var/lib/popcan-disks/guest/drive\n")
	g := m.report().Guest
	if code != "ok" || g == nil || g.Print != v.Print || g.Type != "ext4" || g.Count != 5 || !slices.Equal(g.Folders, []string{".hidden", "Photos", "Tax", "-", "a?guest b"}) {
		t.Fatalf("%s %+v", code, g)
	}
	if again := m.see(); again.Guest == nil || m.driveOf(again, "S1").Contents != wire.DriveFiles || m.driveOf(again, "S1").Print != v.Print {
		t.Errorf("%+v", again)
	}
	if code, calls = m.wish("guest"); code != "ok" || m.report().Guest != nil || m.has("var/lib/popcan-disks/guest") {
		t.Error(code, calls)
	}
	contains(t, calls, "blockdev --setrw sdb\n", "blockdev --setrw sdb2\n")
	for serial, want := range map[string]string{"": "used", "S2": "used"} {
		if code, calls = m.wish("guest " + m.driveOf(m.report(), serial).Print); code != want || strings.Contains(calls, "--setro") {
			t.Errorf("%s: %s %s", serial, code, calls)
		}
	}
	m.write("world/broken-sdb2", "")
	if code, _ = m.wish("guest " + v.Print); code != "unreadable" || read(t, filepath.Join(m.root, "sys/block/sdb/ro")) != "0\n" {
		t.Error(code, "the drive stays read-only")
	}
	m.remove("world/broken-sdb2")
	m.wish("guest " + v.Print)
	m.pull("sdb")
	if d := m.see(); d.Guest != nil {
		t.Error("it was unplugged")
	}
}

func TestACloneIsNotOpenedBesideItsOriginal(t *testing.T) {
	t.Parallel()
	m := disksMachine(t)
	m.popcan("sdb", diskA, "S1", 50)
	m.listed(diskA)
	m.see()
	m.popcan("sdc", diskA, "S2", 50)
	d := m.see()
	if got := m.state(d, diskA); got != wire.DiskHere {
		t.Error("the open one:", got)
	}
	if code, calls := m.wish("guest " + m.driveOf(d, "S2").Print); code != "double" || strings.Contains(calls, "mount -t") {
		t.Error(code, calls)
	}
}

func TestWhatADriveSaysOfItsHealth(t *testing.T) {
	t.Parallel()
	m := disksMachine(t)
	m.popcan("sdb", diskA, "S1", 50)
	m.write("world/smart-sdb", `{"smart_status":{"passed":true}}`)
	file := "run/popcan-host/disk-health/" + m.driveOf(m.see(), "S1").Print + ".json"
	if got := read(t, filepath.Join(m.root, file)); got != `{"smart_status":{"passed":true}}` {
		t.Error(got)
	}
	if calls := m.run("see"); strings.Contains(calls, "smartctl") {
		t.Error("it asks at each look:", calls)
	}
	m.remove("world/smart-sdb")
	if _, calls := m.wish("look"); !strings.Contains(calls, "smartctl sdb\n") || !m.has(file) {
		t.Error("the answer of before is gone:", calls)
	}
	if calls := m.run("wish"); strings.Contains(calls, "smartctl") {
		t.Error("a number was done twice:", calls)
	}
	if files, _ := filepath.Glob(filepath.Join(m.root, "run/popcan-host/disk-health/*")); len(files) != 1 {
		t.Error("a drive without an answer has a file:", files)
	}
	m.pull("sdb")
	if m.see(); m.has(file) {
		t.Error("the file of a drive that is gone stays")
	}
}

func TestRootKeepsWhatTheDiskForgets(t *testing.T) {
	t.Parallel()
	m := disksMachine(t)
	m.popcan("sdb", diskA, "S1", 50)
	m.listed(diskA)
	for i, tt := range []struct{ write, damage, errors, sum int64 }{{2, 1, 2, 1}, {2, 1, 2, 1}, {5, 1, 5, 1}, {1, 0, 6, 1}} {
		m.write("world/stats", fmt.Sprintf("[/dev/sdb1].write_io_errs    %d\n[/dev/sdb1].corruption_errs  %d\n", tt.write, tt.damage))
		if d := m.see().Disks[0]; d.Errors != tt.errors || d.Damage != tt.sum {
			t.Errorf("%d: %+v", i, d)
		}
	}
}

func TestDamagedFilesAreNamedOnce(t *testing.T) {
	t.Parallel()
	m := disksMachine(t)
	m.popcan("sdb", diskA, "S1", 50)
	m.listed(diskA)
	m.see()
	line := func(at int, dev, path string) string {
		return fmt.Sprintf("[  %d.123] BTRFS warning (device %s): checksum error at logical 1 on dev /dev/%s, physical 1, root 5, inode 2, offset 0, length 4096, links 1 (path: %s)\n", at, dev, dev, path)
	}
	m.write("world/dmesg", line(3, "sdb1", someday+"/before")+line(60, "sdb1", someday+"/summer party.jpg")+line(61, "sdb1", someday+"/summer party.jpg")+line(62, "sdc1", someday+"/other")+line(63, "sdb1", "root/x")+"[ 64.1] usb 1-1: (path: apps/data/usb)\n")
	m.write("world/scrub", "Status:           running\n")
	m.wish("check " + diskA)
	d := m.see()
	if len(d.Damaged) != 1 || d.Damaged[0].Path != someday+"/summer party.jpg" {
		t.Errorf("%+v", d.Damaged)
	}
}

func TestLeavingClosesAllDisksUntilThereIsAServerAgain(t *testing.T) {
	t.Parallel()
	m := disksMachine(t)
	m.popcan("sdb", diskA, "S1", 50)
	m.listed(diskA)
	m.see()
	m.changedNothing(m.run("leave"))
	if m.has("var/lib/popcan-disks/"+diskA) || m.state(m.see(), diskA) != wire.DiskClosed {
		t.Error("the disk is open")
	}
	m.run("wake")
	if got := m.state(m.see(), diskA); got != wire.DiskHere {
		t.Error(got)
	}
}

func TestTheGroundIsMadeOnce(t *testing.T) {
	t.Parallel()
	m := disksMachine(t)
	if calls := m.run("ground"); calls != "" {
		t.Error("mounted over an engine that runs:", calls)
	}
	m.write("proc/self/mountinfo", "20 1 fe:2 / / rw - ext4 "+m.root+"/dev/vda2 rw\n")
	if calls := m.run("ground"); calls != "mount -t tmpfs -o size=1m,nr_inodes=1k,mode=0755,nosuid,nodev,noexec popcan-disks /var/lib/popcan-disks\nmount --make-private /var/lib/popcan-disks\nmount --make-rshared /var/lib/popcan-disks\nmount -o remount,ro /var/lib/popcan-disks\n" {
		t.Error(calls)
	}
	m.write("proc/self/mountinfo", "20 1 fe:2 / / rw - ext4 "+m.root+"/dev/vda2 rw\n")
	m.popcan("sdb", diskA, "S1", 50)
	m.listed(diskA)
	if calls := m.run("see"); strings.Contains(calls, "mount -t btrfs") || m.has("var/lib/popcan-disks/"+diskA) {
		t.Error("a disk was opened on the main disk:", calls)
	}
}

func TestTheServerSeesDisksThatComeLater(t *testing.T) {
	t.Parallel()
	for _, grounded := range []string{"", "exit 1"} {
		dir := t.TempDir()
		if err := os.CopyFS(filepath.Join(dir, "sbin"), os.DirFS(sbin)); err != nil {
			t.Fatal(err)
		}
		conf, calls := filepath.Join(dir, "conf"), filepath.Join(dir, "calls")
		write(t, conf, read(t, "popcan.conf")+"DATA="+dir+"/data\n", 0o644)
		write(t, filepath.Join(dir, "sbin/popcan-disks"), "#!/bin/sh\necho \"popcan-disks $*\" >>\"$CALLS\"\n"+grounded+"\n", 0o755)
		cmd := exec.Command("sh", filepath.Join(dir, "sbin/popcan-server"), conf)
		cmd.Env = append(programs(t, map[string]string{"podman": podman, "getent": "echo docker:x:101:", "chown": "", "ip": ""}), "CALLS="+calls, "LINK=", "KEPT=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(err, string(out))
		}
		if got := strings.Contains(read(t, calls), " -v /var/lib/popcan-disks:/var/lib/popcan-disks:rslave "); got != (grounded == "") {
			t.Errorf("the folder for disks is there: %v, the server sees it: %v", grounded == "", got)
		}
		if woke := strings.Contains(read(t, calls), "popcan-disks wake "+conf); woke != (grounded == "") {
			t.Error("disks that popcan-uninstall closed stay closed")
		}
	}
}

func TestTheLoopAsksForDisksByAWordAlone(t *testing.T) {
	t.Parallel()
	h := helperMachine(t)
	for wish, want := range map[string]string{"": "see", "erase 7 $(reboot) files\n": "wish"} {
		write(t, h.log, "", 0o644)
		if wish != "" {
			write(t, filepath.Join(h.data, "host/disks"), wish, 0o600)
		}
		cmd := exec.Command("sh", sbin+"popcan-wishes", h.conf, "once")
		cmd.Env = append(programs(t, map[string]string{"setsid": `echo "$*" >>"$CALLS"`, "timeout": `shift; exec "$@"`, "rc-service": "exit 1", "podman": "exit 1", "sleep": "", "ip": ""}), "CALLS="+h.log)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
		for deadline := time.Now().Add(5 * time.Second); read(t, h.log) == "" && time.Now().Before(deadline); {
			time.Sleep(20 * time.Millisecond)
		}
		if got := read(t, h.log); got != sbin+"popcan-disks "+want+" "+h.conf+"\n" {
			t.Errorf("%q: %q", wish, got)
		}
		if err := os.RemoveAll(filepath.Join(h.data, "host/disks")); err != nil {
			t.Fatal(err)
		}
	}
}
