package carry

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func needsRoot(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath(program); err != nil || os.Getuid() != 0 {
		t.Skip("needs root and rsync")
	}
}

func quietLog() *slog.Logger { return slog.New(slog.DiscardHandler) }

func random(n int, seed uint64) []byte {
	b := make([]byte, n)
	c := rand.NewChaCha8([32]byte(bytes.Repeat(binary.LittleEndian.AppendUint64(nil, seed), 4)))
	_, _ = c.Read(b)
	return b
}

func put(t *testing.T, path string, b []byte, uid int, mode uint32, at time.Time) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(path), 0o751))
	must(t, os.WriteFile(path, b, 0o600))
	must(t, os.Lchown(path, uid, uid+1))
	must(t, unix.Chmod(path, mode))
	must(t, os.Chtimes(path, at, at))
}

func acl(entries ...[3]uint32) []byte {
	b := binary.LittleEndian.AppendUint32(nil, 2)
	for _, e := range entries {
		b = binary.LittleEndian.AppendUint16(b, uint16(e[0]))
		b = binary.LittleEndian.AppendUint16(b, uint16(e[1]))
		b = binary.LittleEndian.AppendUint32(b, e[2])
	}
	return b
}

// phone makes what the data of a phone and of apps can hold.
func phone(t *testing.T, dir string, files int) {
	t.Helper()
	old := time.Unix(1700000000, 123456789)
	for i := range files {
		put(t, fmt.Sprintf("%s/data/app%d/files/%d.bin", dir, i%7, i), random(i*131%70000, uint64(i)), 10000+i%7, 0o660, old.Add(time.Duration(i)*time.Second))
	}
	put(t, dir+"/data/app1/databases/main.db", random(3<<20, 1), 10001, 0o660, old)
	odd := dir + "/odd"
	put(t, odd+"/linked", random(1<<20, 2), 1000, 0o644, old)
	must(t, os.Link(odd+"/linked", odd+"/linked-too"))
	must(t, os.Link(odd+"/linked", dir+"/data/app2/files/far"))
	for to, name := range map[string]string{"/etc/passwd": "outside", "../../../../x": "climbs", "nowhere": "dangling", "linked": "inside", strings.Repeat("x", 3000): "long"} {
		must(t, os.Symlink(to, odd+"/"+name))
	}
	must(t, os.Lchown(odd+"/dangling", 10001, 10002))
	must(t, unix.Mkfifo(odd+"/fifo", 0o620))
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: odd + "/sock"})
	must(t, err)
	l.SetUnlinkOnClose(false)
	_ = l.Close()
	put(t, odd+"/setuid", []byte("x"), 0, 0o6755, time.Unix(-5, 0))
	put(t, odd+"/closed", []byte("x"), 5, 0, time.Unix(0, 1))
	put(t, odd+"/later", []byte("x"), 5, 0o1644, time.Unix(4102444800, 123456789))
	must(t, os.MkdirAll(odd+"/sticky", 0o755))
	must(t, unix.Chmod(odd+"/sticky", 0o3777))
	must(t, os.MkdirAll(odd+"/deep/"+strings.Repeat("d/", 100), 0o700))
	for _, n := range []string{"new\nline", "tab\t", " space ", "-rf", "--delete", "*?[a]", "\xff\xfe", "\u043f", "quo\"te's", `back\slash`, `\#012`, "#c", ";c", "!", "~", "..x", ".hid", strings.Repeat("a", 255), "\x01\x7f"} {
		put(t, dir+"/"+n+"/"+n, []byte(n), 10003, 0o600, old)
	}
	sparse, err := os.Create(odd + "/sparse")
	must(t, err)
	must(t, sparse.Truncate(200<<20))
	_, err = sparse.WriteAt([]byte("rows"), 100<<20)
	must(t, errors.Join(err, sparse.Close()))
	must(t, unix.Setxattr(odd+"/linked", "user.a", []byte{0, 1, 2}, 0))
	must(t, unix.Setxattr(odd+"/linked", "user.empty", nil, 0))
	must(t, unix.Setxattr(odd+"/sticky", "user.large", random(3000, 3), 0))
	put(t, odd+"/capable", []byte("x"), 0, 0o755, old)
	must(t, unix.Setxattr(odd+"/capable", "security.capability", []byte{1, 0, 0, 2, 0, 4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, 0))
	const none = 0xffffffff
	list := acl([3]uint32{1, 7, none}, [3]uint32{2, 7, 10070}, [3]uint32{4, 5, none}, [3]uint32{16, 7, none}, [3]uint32{32, 0, none})
	must(t, unix.Setxattr(dir+"/data", "system.posix_acl_access", list, 0))
	must(t, unix.Setxattr(dir+"/data", "system.posix_acl_default", list, 0))
}

type sides struct{ from, to string }

// serve starts both ends and answers how to reach them.
func serve(t *testing.T, s sides) (from, to Dial) { return served(t, s, nil) }

func served(t *testing.T, s sides, sync func(string) error) (from, to Dial) {
	t.Helper()
	dir, err := os.MkdirTemp("", "carry")
	must(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	self, err := os.Executable()
	must(t, err)
	one := func(name, data string) Dial {
		path := dir + "/" + name
		l, err := net.Listen("unix", path)
		must(t, err)
		e := &End{Gives: name == Give, Dir: data, Join: self + " join", Log: quietLog(), sync: sync}
		ctx, stop := context.WithCancel(context.Background())
		over := make(chan struct{})
		go func() { defer close(over); _ = e.Serve(ctx, l) }()
		t.Cleanup(func() { stop(); <-over })
		return func(ctx context.Context) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", path)
		}
	}
	return one(Give, s.from), one(Take, s.to)
}

func warm(t *testing.T, c *Carrier) (since int64) {
	t.Helper()
	from, _, err := c.Sizes(t.Context())
	must(t, err)
	must(t, c.Warm(t.Context()))
	return from.Now
}

func some(r Report) string {
	r.Differences = r.Differences[:min(len(r.Differences), 8)]
	return fmt.Sprintf("%+v", r)
}

func same(t *testing.T, s sides) {
	t.Helper()
	r, err := Compare(t.Context(), s.from, s.to, true)
	must(t, err)
	if !r.Same() {
		t.Fatal(some(r))
	}
}

func TestAFolderArrivesAsItWas(t *testing.T) {
	needsRoot(t)
	s := sides{t.TempDir(), t.TempDir()}
	phone(t, s.from, 300)
	from, to := serve(t, s)
	c := &Carrier{From: from, To: to, Streams: 4, Log: quietLog()}
	since := warm(t, c)

	put(t, s.from+"/data/app1/databases/main.db", random(3<<20, 9), 10001, 0o660, time.Unix(1700000000, 123456789))
	put(t, s.from+"/data/new", []byte("new"), 1, 0o600, time.Now())
	must(t, os.RemoveAll(s.from+"/data/app3"))
	must(t, os.Remove(s.from+"/odd/inside"))
	must(t, os.Mkdir(s.from+"/odd/inside", 0o700))
	put(t, s.to+"/too/much", []byte("x"), 1, 0o600, time.Now())
	r, err := c.Last(t.Context(), since)
	if err != nil {
		t.Fatal(err, some(r))
	}
	same(t, s)
	if r, err := c.Compare(t.Context(), true); err != nil || !r.Deep || r.Files < 300 {
		t.Fatal(r, err)
	}
	var st unix.Stat_t
	must(t, unix.Stat(s.to+"/odd/sparse", &st))
	if st.Blocks*512 > 1<<20 {
		t.Fatal("a hole was filled", st.Blocks*512)
	}
	before := c.Moved()
	if _, err := c.Last(t.Context(), time.Now().Add(time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	if moved := c.Moved() - before; moved > 1<<20 {
		t.Fatal("nothing changed, and this went over:", moved)
	}
}

func TestAnOlderFolderIsComparedWhileThePhoneRuns(t *testing.T) {
	needsRoot(t)
	s := sides{t.TempDir(), t.TempDir()}
	phone(t, s.from, 60)
	from, to := serve(t, s)
	c := &Carrier{From: from, To: to, Streams: 4, Log: quietLog()}
	since := warm(t, c)
	if _, err := c.Last(t.Context(), since); err != nil {
		t.Fatal(err)
	}
	old := time.Unix(1700000000, 123456789)
	put(t, s.from+"/data/same-size", random(1<<20, 1), 7, 0o600, old)
	put(t, s.to+"/data/same-size", random(1<<20, 2), 7, 0o600, old)

	again := &Carrier{From: from, To: to, Streams: 4, Over: true, Log: quietLog()}
	since = warm(t, again)
	a, err := os.ReadFile(s.from + "/data/same-size")
	must(t, err)
	b, err := os.ReadFile(s.to + "/data/same-size")
	must(t, err)
	if !bytes.Equal(a, b) {
		t.Fatal("a file that differs only in what is in it is left for the time without a phone")
	}
	before := again.Moved()
	if r, err := again.Last(t.Context(), since); err != nil {
		t.Fatal(err, some(r))
	}
	if moved := again.Moved() - before; moved > 1<<20 {
		t.Fatal("the last pass read everything again:", moved)
	}
	same(t, s)
}

func TestADiskThatDidNotTakeTheCopyIsNoCutLine(t *testing.T) {
	needsRoot(t)
	s := sides{t.TempDir(), t.TempDir()}
	phone(t, s.from, 5)
	failed := false
	from, to := served(t, s, func(string) error {
		if !failed {
			failed = true
			return unix.EIO
		}
		return nil
	})
	c := &Carrier{From: from, To: to, Log: quietLog()}
	if _, err := c.Last(t.Context(), 0); !errors.Is(err, ErrBroken) {
		t.Fatal("the next flush says yes to what the disk never took:", err)
	}
}

func TestWithoutACopyBeforeEverythingGoesAtOnce(t *testing.T) {
	needsRoot(t)
	s := sides{t.TempDir(), t.TempDir()}
	phone(t, s.from, 30)
	from, to := serve(t, s)
	c := &Carrier{From: from, To: to, Log: quietLog()}
	if r, err := c.Last(t.Context(), 0); err != nil {
		t.Fatal(err, some(r))
	}
	same(t, s)
}

func TestWhatDiffersIsNamed(t *testing.T) {
	needsRoot(t)
	s := sides{t.TempDir(), t.TempDir()}
	phone(t, s.from, 30)
	from, to := serve(t, s)
	c := &Carrier{From: from, To: to, Log: quietLog()}
	if _, err := c.Last(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	old := time.Unix(1700000000, 123456789)
	must(t, os.Lchown(s.to+"/odd/dangling", 1, 1))
	must(t, unix.Chmod(s.to+"/odd/closed", 0o600))
	must(t, os.Remove(s.to+"/odd/fifo"))
	put(t, s.to+"/zz", nil, 0, 0o600, old)
	must(t, unix.Setxattr(s.to+"/odd/capable", "user.b", []byte("x"), 0))
	must(t, os.Remove(s.to+"/odd/linked-too"))
	put(t, s.to+"/odd/linked-too", random(1<<20, 2), 1000, 0o644, old)
	put(t, s.to+"/data/app1/databases/main.db", random(3<<20, 8), 10001, 0o660, old)
	r, err := c.Compare(t.Context(), true)
	if !errors.Is(err, ErrDiffers) {
		t.Fatal(r, err)
	}
	got := map[string]string{}
	for _, d := range r.Differences {
		got[d.Name] = d.What
	}
	for name, what := range map[string]string{
		"odd/dangling": "owner", "odd/closed": "mode", "odd/fifo": "missing", "zz": "extra", "odd/capable": "attributes",
		"odd/linked-too": "link", "data/app1/databases/main.db": "contents",
	} {
		if got[name] != what {
			t.Errorf("%s: %q, not %q", name, got[name], what)
		}
	}
}

func TestLabelsOfTheMachineStayThere(t *testing.T) {
	needsRoot(t)
	s := sides{t.TempDir(), t.TempDir()}
	put(t, s.from+"/a", []byte("a"), 1, 0o600, time.Unix(1700000000, 0))
	put(t, s.to+"/a", []byte("b"), 1, 0o600, time.Unix(1600000000, 0))
	for path, label := range map[string]string{s.from: "from", s.to: "to"} {
		if err := unix.Setxattr(path+"/a", "security.selinux", []byte(label), 0); err != nil {
			t.Skip(err)
		}
	}
	from, to := serve(t, s)
	c := &Carrier{From: from, To: to, Log: quietLog()}
	if r, err := c.Last(t.Context(), 0); err != nil {
		t.Fatal(err, some(r))
	}
	b := make([]byte, 16)
	if n, err := unix.Getxattr(s.to+"/a", "security.selinux", b); err != nil || string(b[:n]) != "to" {
		t.Fatal(string(b[:max(n, 0)]), err)
	}
}

func TestALinkInTheWayLeadsNowhere(t *testing.T) {
	needsRoot(t)
	s := sides{t.TempDir(), t.TempDir()}
	outside := t.TempDir()
	old := time.Unix(1700000000, 0)
	put(t, outside+"/secret", []byte("secret"), 0, 0o600, old)
	put(t, s.from+"/app/files/secret", []byte("own"), 1, 0o600, old)
	put(t, s.from+"/app/files/new", []byte("new"), 1, 0o600, old)
	put(t, s.from+"/file", []byte("own"), 1, 0o600, old)
	must(t, os.Symlink(outside, s.from+"/leads-out"))
	must(t, os.Symlink(outside, s.to+"/app"))
	must(t, os.Symlink(outside+"/secret", s.to+"/file"))
	must(t, os.Symlink(outside, s.to+"/too-much"))
	from, to := serve(t, s)
	c := &Carrier{From: from, To: to, Streams: 3, Log: quietLog()}
	since := warm(t, c)
	if r, err := c.Last(t.Context(), since); err != nil {
		t.Fatal(err, some(r))
	}
	same(t, s)
	left, err := os.ReadDir(outside)
	must(t, err)
	b, err := os.ReadFile(outside + "/secret")
	must(t, err)
	if len(left) != 1 || string(b) != "secret" {
		t.Fatal("something outside was changed", left, string(b))
	}
}

func TestNamesThatWereOneFileOrAnotherKind(t *testing.T) {
	needsRoot(t)
	s := sides{t.TempDir(), t.TempDir()}
	old := time.Unix(1700000000, 0)
	put(t, s.from+"/now", random(1<<20, 1), 1, 0o600, old)
	must(t, os.Link(s.from+"/now", s.from+"/before"))
	must(t, os.Link(s.from+"/now", s.from+"/third"))
	put(t, s.from+"/folder/with/names", []byte("x"), 1, 0o600, old)
	put(t, s.from+"/file", []byte("x"), 1, 0o600, old)
	from, to := serve(t, s)
	c := &Carrier{From: from, To: to, Streams: 4, Log: quietLog()}
	since := warm(t, c)

	put(t, s.from+"/new", random(1<<20, 2), 1, 0o600, old)
	must(t, os.Rename(s.from+"/new", s.from+"/now"))
	must(t, os.RemoveAll(s.from+"/folder"))
	put(t, s.from+"/folder", []byte("a file"), 1, 0o600, time.Now())
	must(t, os.Remove(s.from+"/file"))
	put(t, s.from+"/file/is/a/folder", []byte("x"), 1, 0o600, time.Now())
	warm(t, c)
	if r, err := c.Last(t.Context(), since); err != nil {
		t.Fatal(err, some(r))
	}
	same(t, s)
}

func TestManyLongNamesThatDiffer(t *testing.T) {
	needsRoot(t)
	s := sides{t.TempDir(), t.TempDir()}
	for i := range 2 * maxDifferences {
		put(t, fmt.Sprintf("%s/%s/%s%d", s.from, strings.Repeat("<", 250), strings.Repeat("\xff", 200), i), nil, 1, 0o600, time.Now())
	}
	from, to := serve(t, s)
	c := &Carrier{From: from, To: to, Log: quietLog()}
	if r, err := c.Compare(t.Context(), false); !errors.Is(err, ErrDiffers) || len(r.Differences) != maxDifferences {
		t.Fatal(err, some(r))
	}
}

func TestAFullDiskIsSaidAsSuch(t *testing.T) {
	needsRoot(t)
	s := sides{t.TempDir(), t.TempDir()}
	if err := unix.Mount("tmpfs", s.to, "tmpfs", 0, "size=4m"); err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { _ = unix.Unmount(s.to, unix.MNT_DETACH) })
	put(t, s.from+"/large", random(8<<20, 1), 1, 0o600, time.Now())
	from, to := serve(t, s)
	c := &Carrier{From: from, To: to, Streams: 2, Log: quietLog()}
	if err := c.Warm(t.Context()); !errors.Is(err, ErrRoom) || c.Moved() > 0 {
		t.Fatal(err, c.Moved())
	}
	for _, k := range []kind{part, whole} {
		if _, err := c.round(t.Context(), k, 1, 0); !errors.Is(err, ErrRoom) {
			t.Fatal(k, err)
		}
	}
}

// TestThroughTheTunnel moves a folder from a helper to the main machine on a line that loses packets and is cut.
func TestThroughTheTunnel(t *testing.T) {
	needsRoot(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	s := sides{t.TempDir(), t.TempDir()}
	phone(t, s.from, 100)
	from, to := serve(t, s)
	w := machinetest.New(t)
	w.Net.Delay(5 * time.Millisecond)
	w.Net.Lose(1)
	w.Net.Rate(4 << 20)

	l, err := w.Main.Listen(netip.AddrPortFrom(wire.Main, wire.PortCopies))
	must(t, err)
	h := &Hub{}
	go func() { _ = h.Serve(ctx, l) }()
	lent, end := h.Open("j", w.Helper.Address)
	over := make(chan error, 1)
	main := func(ctx context.Context) (net.Conn, error) {
		return w.Helper.Dial(ctx, netip.AddrPortFrom(wire.Main, wire.PortCopies))
	}
	var mu sync.Mutex
	var lines []net.Conn
	go func() {
		over <- Lend(ctx, "j", func(ctx context.Context) (net.Conn, error) {
			c, err := main(ctx)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				lines = append(lines, c)
			}
			return c, err
		}, from)
	}()
	c := &Carrier{From: lent, To: to, Streams: 4, Log: quietLog()}
	go func() {
		for c.Moved() < 2<<20 && ctx.Err() == nil {
			time.Sleep(10 * time.Millisecond)
		}
		w.Net.Cut(w.Helper.At, true)
		mu.Lock()
		for _, l := range lines {
			_ = l.Close()
		}
		mu.Unlock()
		time.Sleep(time.Second)
		w.Net.Cut(w.Helper.At, false)
	}()
	since := warm(t, c)
	if r, err := c.Last(ctx, since); err != nil {
		t.Fatal(err, some(r))
	}
	same(t, s)
	end()
	if err := <-over; !errors.Is(err, ErrEnded) {
		t.Fatal(err)
	}
}
