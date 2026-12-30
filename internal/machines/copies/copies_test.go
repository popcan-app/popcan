package copies_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/copies"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/remote"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

var loopback = netip.MustParseAddr("127.0.0.1")

const much = 1 << 40

type entrance struct {
	*copies.Door
	at   *httptest.Server
	free int64
}

func newDoor(t *testing.T) *entrance {
	t.Helper()
	e := &entrance{free: much}
	e.Door = copies.NewDoor(func(string) (int64, error) { return e.free, nil }, slog.New(slog.DiscardHandler))
	e.at = httptest.NewServer(e.Door)
	t.Cleanup(e.at.Close)
	return e
}

func (e *entrance) ask(t *testing.T, method, path, body string) (int, string) {
	t.Helper()
	q, err := http.NewRequestWithContext(t.Context(), method, e.at.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.at.Client().Do(q)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(b)
}

func hashed(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func folder(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "area")
	for name, text := range map[string]string{"config": "the config", "keys/" + hashed("k"): "k", "data/" + hashed("old")[:2] + "/" + hashed("old"): "old", "snapshots/" + hashed("s0"): "s0"} {
		at := filepath.Join(dir, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o700), os.WriteFile(at, []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func everything(t *testing.T, dir string) string {
	t.Helper()
	var out []string
	if err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		out = append(out, strings.TrimPrefix(p, dir)+"="+string(b))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, "\n")
}

func TestTheDoorLetsAddAndNothingElse(t *testing.T) {
	t.Parallel()
	e, dir := newDoor(t), folder(t)
	run, err := e.Open(loopback, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	at := "/" + run.ID()
	old := "/data/" + hashed("old")
	for _, c := range []struct {
		method, path, body string
		want               int
	}{
		{"GET", at + "/config", "", 200},
		{"HEAD", at + "/config", "", 200},
		{"GET", at + "/keys/" + hashed("k"), "", 200},
		{"GET", at + old, "", 200},
		{"GET", at + "/data/" + hashed("none"), "", 404},
		{"POST", at + "/data/" + hashed("new"), "new", 200},
		{"POST", at + "/data/" + hashed("new"), "new", 200},
		{"POST", at + "/index/" + hashed("i"), "i", 200},
		{"POST", at + "/locks/" + hashed("l"), "l", 200},
		{"POST", at + "/snapshots/" + hashed("s1"), "s1", 200},
		{"POST", at + "/snapshots/" + hashed("s1"), "s1", 200},

		{"POST", at + "/snapshots/" + hashed("s2"), "s2", 403},
		{"POST", at + "/data/" + hashed("other"), "not that", 400},
		{"POST", at + old, "not that", 400},
		{"POST", at + "/keys/" + hashed("mine"), "mine", 403},
		{"POST", at + "/config", "mine", 403},
		{"POST", at + "/?create=true", "", 403},
		{"POST", at + "/locks/" + hashed("big"), strings.Repeat("l", 100<<10), 413},
		{"DELETE", at + "/config", "", 403},
		{"DELETE", at + old, "", 403},
		{"DELETE", at + "/keys/" + hashed("k"), "", 403},
		{"DELETE", at + "/snapshots/" + hashed("s0"), "", 403},
		{"DELETE", at + "/snapshots/" + hashed("s1"), "", 403},
		{"DELETE", at + "/data/" + hashed("new"), "", 403},
		{"DELETE", at + "/locks/" + hashed("another"), "", 403},
		{"PUT", at + old, "x", 403},
		{"GET", at + "/data/..%2f..%2fpopcan%2fconfig", "", 403},
		{"GET", at + "/locks/" + strings.ToUpper(hashed("l")), "", 403},
		{"GET", at + "/unready/", "", 403},
		{"GET", at, "", 403},
		{"GET", "/r_aaaaaaaaaaaaaaaa/config", "", 403},
		{"GET", "/config", "", 403},
		{"GET", "/", "", 403},
	} {
		if got, body := e.ask(t, c.method, c.path, c.body); got != c.want {
			t.Errorf("%s %s: %d %q, want %d", c.method, c.path, got, body, c.want)
		}
	}
	if code, body := e.ask(t, "GET", at+"/data/", ""); code != 200 || !strings.Contains(body, hashed("old")) || !strings.Contains(body, `"size":3`) {
		t.Error(code, body)
	}
	run.Close()
	want := everything(t, dir)
	if strings.Contains(want, "/locks/") || strings.Contains(want, "unready") || !strings.Contains(want, hashed("s0")) || !strings.Contains(want, hashed("old")+"=old") {
		t.Errorf("after the run: %s", want)
	}
	for _, c := range [][3]string{{"GET", "/config", ""}, {"POST", "/data/" + hashed("late"), "late"}} {
		if code, _ := e.ask(t, c[0], at+c[1], c[2]); code != 403 {
			t.Errorf("%v after the end: %d", c, code)
		}
	}
	if everything(t, dir) != want {
		t.Error("a run that is over changed the area")
	}
}

func TestARunThatReadsAddsNothing(t *testing.T) {
	t.Parallel()
	e, dir := newDoor(t), folder(t)
	run, err := e.Open(loopback, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()
	at := "/" + run.ID()
	for _, kind := range []string{"data", "index", "snapshots"} {
		if code, _ := e.ask(t, "POST", at+"/"+kind+"/"+hashed("x"), "x"); code != 403 {
			t.Errorf("%s: %d", kind, code)
		}
	}
	for _, method := range []string{"POST", "DELETE"} {
		if code, _ := e.ask(t, method, at+"/locks/"+hashed("l"), "l"); code != 200 {
			t.Errorf("%s of its own lock: %d", method, code)
		}
	}
}

func TestTheDoorKnowsTheMachine(t *testing.T) {
	t.Parallel()
	e := newDoor(t)
	run, err := e.Open(netip.MustParseAddr("10.77.0.2"), folder(t), true)
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()
	if code, _ := e.ask(t, "GET", "/"+run.ID()+"/config", ""); code != 403 {
		t.Error("another machine came in:", code)
	}
}

func TestAnUploadThatIsCutLeavesNothing(t *testing.T) {
	t.Parallel()
	e, dir := newDoor(t), folder(t)
	run, err := e.Open(loopback, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	was := everything(t, dir)
	r, w := io.Pipe()
	q, err := http.NewRequestWithContext(t.Context(), http.MethodPost, e.at.URL+"/"+run.ID()+"/data/"+hashed("halfwhole"), r)
	if err != nil {
		t.Fatal(err)
	}
	q.ContentLength = 9
	go func() {
		_, _ = io.WriteString(w, "half")
		_ = w.CloseWithError(io.ErrUnexpectedEOF)
	}()
	if res, err := e.at.Client().Do(q); err == nil {
		_ = res.Body.Close()
		t.Error("half a file arrived:", res.StatusCode)
	}
	e.at.CloseClientConnections()
	run.Close()
	if got := everything(t, dir); got != was {
		t.Errorf("%s\nwas\n%s", got, was)
	}
}

func TestAnUploadAfterTheEndBeginsNoFile(t *testing.T) {
	t.Parallel()
	e, dir := newDoor(t), folder(t)
	var run *copies.Run
	e.Door = copies.NewDoor(func(string) (int64, error) { run.Close(); return much, nil }, slog.New(slog.DiscardHandler))
	e.at.Config.Handler = e.Door
	run, err := e.Open(loopback, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := e.ask(t, "POST", "/"+run.ID()+"/data/"+hashed("late"), "late"); code != http.StatusForbidden {
		t.Error(code)
	}
	if _, err := os.Lstat(filepath.Join(dir, "unready")); !errors.Is(err, os.ErrNotExist) {
		t.Error("something was written after the end:", err)
	}
}

// slow is an upload whose first byte has arrived and whose rest waits for more.
func (e *entrance) slow(t *testing.T, run *copies.Run, name string, size int64) (more *io.PipeWriter, ended <-chan int) {
	t.Helper()
	r, w := io.Pipe()
	t.Cleanup(func() { _ = w.Close() })
	q, err := http.NewRequestWithContext(t.Context(), http.MethodPost, e.at.URL+"/"+run.ID()+"/data/"+hashed(name), r)
	if err != nil {
		t.Fatal(err)
	}
	q.ContentLength = size
	out := make(chan int, 1)
	go func() {
		code := 0
		if res, err := e.at.Client().Do(q); err == nil {
			code = res.StatusCode
			_ = res.Body.Close()
		}
		out <- code
	}()
	if _, err := io.WriteString(w, name[:1]); err != nil {
		t.Fatal(err)
	}
	return w, out
}

func TestFilesThatComeTogetherDoNotShareTheSameRoom(t *testing.T) {
	t.Parallel()
	e, dir := newDoor(t), folder(t)
	asked := make(chan struct{}, 8)
	e.Door = copies.NewDoor(func(string) (int64, error) { asked <- struct{}{}; return 1<<30 + 150<<20, nil }, slog.New(slog.DiscardHandler))
	e.at.Config.Handler = e.Door
	run, err := e.Open(loopback, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()
	more, ended := e.slow(t, run, "first", 100<<20)
	<-asked
	for deadline := time.Now().Add(10 * time.Second); ; {
		if left, _ := os.ReadDir(filepath.Join(dir, "unready")); len(left) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the first file does not come")
		}
		time.Sleep(time.Millisecond)
	}
	_, second := e.slow(t, run, "second", 100<<20)
	if code := <-second; code != http.StatusInsufficientStorage {
		t.Errorf("the second file: %d", code)
	}
	_ = more.CloseWithError(io.ErrUnexpectedEOF)
	<-ended
}

func TestTheEndOfARunEndsWhatIsUnderWay(t *testing.T) {
	t.Parallel()
	e, dir := newDoor(t), folder(t)
	run, err := e.Open(loopback, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	more, ended := e.slow(t, run, "first", 100<<20)
	run.Close()
	go func() {
		for b := make([]byte, 1<<10); ; {
			if _, err := more.Write(b); err != nil {
				return
			}
		}
	}()
	if code := <-ended; code == http.StatusOK {
		t.Error("a file arrived after the end")
	}
}

// machine does by itself what the helper does for the orders. order may take its place.
type machine struct {
	disk  *machinetest.Disk
	url   string
	order func(ctx context.Context, b wire.Backup) error
	saved func(wire.Saved) wire.Saved
	last  wire.Backup
}

func (m *machine) Address() netip.Addr { return loopback }

func (m *machine) area(b wire.Backup) engine.Area {
	return engine.Area{Name: "phone", Key: engine.NewSecret(b.Password), Hint: b.Hint, Reach: engine.Reach{URL: "rest:" + m.url + "/" + b.Run + "/", Ends: []engine.End{{Host: "127.0.0.1", Port: 1}}}}
}

func (m *machine) Save(ctx context.Context, id, snap string, b wire.Backup, _ func(devices.Fetched)) (wire.Saved, error) {
	m.last = b
	s, err := m.disk.Backups(nil).Backup(ctx, m.area(b), engine.Source{Volume: m.disk.SnapshotVolume(id, snap), At: b.At}, b.Tags, nil)
	out := wire.Saved{Snapshot: s.ID, Files: s.Files, Size: s.Size, Unread: s.Unread}
	if err == nil && m.order != nil {
		err = m.order(ctx, b)
	}
	if m.saved != nil {
		out = m.saved(out)
	}
	return out, err
}

func (m *machine) Bring(ctx context.Context, id, snap string, b wire.Backup, _ func(devices.Fetched)) error {
	m.last = b
	return m.disk.Backups(nil).Restore(ctx, m.area(b), b.Snapshot, "", engine.Target{Volume: m.disk.SnapshotVolume(id, snap)}, nil)
}

type rig struct {
	*copies.Engine
	door *entrance
	m    *machine
	area engine.Area
	from string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	door, disk := newDoor(t), machinetest.NewDisk(t)
	ctx := t.Context()
	if _, err := disk.Create(ctx, devices.Spec{ID: "phone", Name: "Phone", Kind: devices.Phone, SidecarToken: strings.Repeat("k", 40)}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(disk.Data("phone"), "note"), bytes.Repeat([]byte("words "), 50_000), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := disk.CreateSnapshot(ctx, "phone", "Backup", nil)
	if err != nil {
		t.Fatal(err)
	}
	m := &machine{disk: disk, url: door.at.URL}
	here := restic.New(enginetest.Local{Program: enginetest.Program(t, restic.Version), Cache: t.TempDir()})
	r := &rig{door: door, m: m, from: remote.Volume{Machine: loopback, ID: "phone", Copy: s.ID}.String(), Engine: &copies.Engine{
		Engine: here, Door: door.Door, Scratch: filepath.Join(t.TempDir(), "bring"), Now: time.Now,
		Phone: func(context.Context) (copies.Machine, error) { return m, nil },
	}}
	r.area = engine.Area{Name: "phone", Key: engine.NewSecret("key of all"), Reach: engine.Reach{Folder: filepath.Join(t.TempDir(), "phone")}}
	if err := r.Init(ctx, r.area, nil); err != nil {
		t.Fatal(err)
	}
	return r
}

var tags = []string{"popcan.format:3", "popcan.id:b1"}

func (r *rig) clean(t *testing.T, snapshots int) {
	t.Helper()
	keys, err := r.Keys(t.Context(), r.area)
	if err != nil || len(keys) != 1 {
		t.Errorf("keys that stay: %+v %v", keys, err)
	}
	if l, err := r.List(t.Context(), r.area); err != nil || len(l) != snapshots {
		t.Errorf("snapshots: %+v %v", l, err)
	}
	if locks, _ := os.ReadDir(filepath.Join(r.area.Reach.Folder, "locks")); len(locks) != 0 {
		t.Errorf("%d locks stay", len(locks))
	}
	if _, err := r.Check(t.Context(), r.area, 1, 1); err != nil {
		t.Errorf("the area is not whole: %v", err)
	}
	if _, err := os.Stat(r.Scratch); err == nil {
		t.Error("what was brought here for the restore stays")
	}
}

func (r *rig) back(t *testing.T, a engine.Area, snapshot string) {
	t.Helper()
	empty, err := r.m.disk.EmptySnapshot(t.Context(), "phone", "From a backup", nil)
	if err != nil {
		t.Fatal(err)
	}
	to := remote.Volume{Machine: loopback, ID: "phone", Copy: empty.ID}.String()
	if err := r.Restore(t.Context(), a, snapshot, "", engine.Target{Volume: to}, nil); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.Remove(filepath.Join(r.m.disk.Data("phone"), "note")), r.m.disk.RestoreSnapshot(t.Context(), "phone", empty.ID)); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(r.m.disk.Data("phone"), "note")); err != nil || len(b) != 300_000 {
		t.Fatal(len(b), err)
	}
}

func TestAPhoneElsewhereIsSavedAndBroughtBack(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.Now = func() time.Time { return time.Date(2027, 1, 2, 3, 4, 5, 6, time.UTC) }
	s, err := r.Backup(t.Context(), r.area, engine.Source{Volume: r.from}, tags, nil)
	if err != nil || s.Files != 1 || s.Size != 300_000 || s.Added <= 0 || !s.At.Equal(time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)) || !slices.Equal(s.Tags, tags) {
		t.Fatalf("%+v %v", s, err)
	}
	r.clean(t, 1)
	r.back(t, r.area, s.ID)
	r.clean(t, 1)
	if _, err := r.m.disk.Backups(nil).List(t.Context(), r.m.area(r.m.last)); err == nil {
		t.Error("the machine still reads the backups after its run")
	}
	b := r.area
	b.Key, b.Hint = engine.NewSecret(r.m.last.Password), r.m.last.Hint
	if _, err := r.List(t.Context(), b); err == nil {
		t.Error("the password of the run still opens the area")
	}
}

func TestABackupInAPlaceElsewhereComesThroughThisServer(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	s, err := r.Backup(t.Context(), r.area, engine.Source{Volume: r.from}, tags, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The place is the folder itself behind another door.
	place := newDoor(t)
	run, err := place.Open(loopback, r.area.Reach.Folder, false)
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()
	away := r.area
	away.Name, away.Reach = "place", engine.Reach{URL: "rest:" + place.at.URL + "/" + run.ID() + "/", Ends: []engine.End{{Host: "127.0.0.1", Port: 1}}}
	r.back(t, away, s.ID)
	r.clean(t, 1)
}

func TestARunThatFailsLeavesNoBackup(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	for name, c := range map[string]struct {
		set   func()
		is    error
		place bool
	}{
		"the line": {func() { r.m.order = func(context.Context, wire.Backup) error { return wire.ErrAway } }, engine.ErrInterrupted, false},
		"its disk": {func() { r.m.order = func(context.Context, wire.Backup) error { return engine.ErrNoSpace } }, engine.ErrNoSpace, false},
		"nothing in it": {func() {
			r.m.saved = func(s wire.Saved) wire.Saved { s.Files = 0; return s }
		}, engine.ErrSource, false},
		"our disk": {func() { r.door.free = 1 << 20 }, engine.ErrNoSpace, true},
	} {
		t.Run(name, func(t *testing.T) {
			c.set()
			defer func() { r.m.order, r.m.saved, r.door.free = nil, nil, much }()
			_, err := r.Backup(t.Context(), r.area, engine.Source{Volume: r.from}, tags, nil)
			if !errors.Is(err, c.is) || errors.Is(err, engine.ErrElsewhere) == c.place {
				t.Errorf("%v", err)
			}
			r.clean(t, 0)
		})
	}
	r.Phone = func(context.Context) (copies.Machine, error) { return nil, wire.ErrPlacement }
	if _, err := r.Backup(t.Context(), r.area, engine.Source{Volume: r.from}, tags, nil); !errors.Is(err, engine.ErrInterrupted) || !errors.Is(err, engine.ErrElsewhere) {
		t.Error(err)
	}
}

func TestAKeyOfARunThatWasCutGoesWithTheNext(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	if _, err := r.AddKey(t.Context(), r.area, engine.NewSecret("left behind"), "popcan-run"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Backup(t.Context(), r.area, engine.Source{Volume: r.from}, tags, nil); err != nil {
		t.Fatal(err)
	}
	r.clean(t, 1)
}

func TestTheEngineLooksIntoABackup(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	s, err := r.Backup(t.Context(), r.area, engine.Source{Volume: r.from}, tags, nil)
	if err != nil {
		t.Fatal(err)
	}
	list, err := r.Look(t.Context(), r.area, s.ID, engine.VolumeFolder, 10)
	if err != nil || len(list) != 1 || list[0].Name != "note" || list[0].Size != 300_000 {
		t.Fatalf("%+v %v", list, err)
	}
}
