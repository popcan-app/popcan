package housekeeping_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/housekeeping"
	"github.com/popcan-app/popcan/internal/store/db"
)

type values map[string]int

func (v values) Int(_ context.Context, k string) int { return v[k] }

type pruner struct{ n int }

func (p *pruner) Prune(context.Context) (int64, error) { p.n++; return 0, nil }

var day = 24 * time.Hour

type fixture struct {
	e    *apitest.Env
	svc  *housekeeping.Service
	dir  string
	now  time.Time
	vals values
	disk struct{ total, free int64 }
	pr   *pruner
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{e: apitest.New(t), dir: t.TempDir(), now: time.Unix(1_800_000_000, 0), pr: &pruner{}}
	f.vals = values{"retention.runDays": 30, "retention.artifactRuns": 2, "retention.recordingsDays": 14, "retention.logcatDays": 7, "retention.diskPercent": 85}
	f.disk.total, f.disk.free = 1000, 900
	f.svc = housekeeping.New(housekeeping.Options{
		Q: f.e.Store.Q, DataDir: f.dir, Values: f.vals, Audit: f.pr, Now: func() time.Time { return f.now },
		Disk: func(string) (int64, int64, bool) { return f.disk.total, f.disk.free, true },
	})
	return f
}

func (f *fixture) file(t *testing.T, rel string, size int, age time.Duration) string {
	p := filepath.Join(f.dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Repeat("x", size)), 0o600); err != nil {
		t.Fatal(err)
	}
	at := f.now.Add(-age)
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
	return p
}

func (f *fixture) run(t *testing.T, id, skill, status string, age time.Duration) {
	err := f.e.Store.Q.InsertRun(t.Context(), db.InsertRunParams{ID: id, Ref: "r", Skill: skill, Function: "f", Caller: "c", CallerKind: "owner", Status: status, Steps: `["step"]`, Logs: `["log"]`, Result: "ok", QueuedAt: f.now.Add(-age).Unix()})
	if err != nil {
		t.Fatal(err)
	}
}

func item(items []housekeeping.CleanupItem, id string) housekeeping.CleanupItem {
	for _, it := range items {
		if it.ID == id {
			return it
		}
	}
	return housekeeping.CleanupItem{}
}

func TestPlanAndCleanUp(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	oldRec := f.file(t, "recordings/a.mp4", 100, 20*day)
	newRec := f.file(t, "recordings/b.mp4", 50, day)
	f.file(t, "logs/x/old.log", 10, 8*day)
	f.file(t, "tmp/stale", 5, 2*time.Hour)
	fresh := f.file(t, "tmp/fresh", 5, time.Minute)
	f.file(t, ".export-1.tar.gz", 7, 2*time.Hour)
	for i := range 4 {
		f.run(t, "s"+strconv.Itoa(i), "skill-a", "done", time.Duration(i)*day)
	}
	f.run(t, "old", "skill-b", "failed", 40*day)
	f.run(t, "live", "skill-b", "running", 50*day)
	plan, err := f.svc.Plan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if it := item(plan, "recordings"); it.Count != 1 || it.Bytes != 100 {
		t.Fatalf("recordings %+v", it)
	}
	if it := item(plan, "logs"); it.Count != 1 || it.Bytes != 10 {
		t.Fatalf("logs %+v", it)
	}
	if it := item(plan, "temp"); it.Count != 2 || it.Bytes != 12 {
		t.Fatalf("temp %+v", it)
	}
	if it := item(plan, "runs"); it.Count != 1 {
		t.Fatalf("runs %+v", it)
	}
	if it := item(plan, "artifacts"); it.Count != 2 || it.Keep != 2 {
		t.Fatalf("artifacts %+v", it)
	}
	freed, err := f.svc.CleanUp(ctx, []string{"recordings", "logs", "temp", "runs", "artifacts", "audit"})
	if err != nil || freed < 122 {
		t.Fatalf("freed %d %v", freed, err)
	}
	if _, err := os.Stat(oldRec); !os.IsNotExist(err) {
		t.Fatal("old recording kept")
	}
	for _, p := range []string{newRec, fresh} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s removed", p)
		}
	}
	if _, err := f.e.Store.Q.GetRun(ctx, "old"); err == nil {
		t.Fatal("old run kept")
	}
	if _, err := f.e.Store.Q.GetRun(ctx, "live"); err != nil {
		t.Fatal("running run removed")
	}
	if r, _ := f.e.Store.Q.GetRun(ctx, "s3"); r.Steps != "[]" || r.Logs != "[]" {
		t.Fatalf("artifacts kept on s3: %+v", r)
	}
	if r, _ := f.e.Store.Q.GetRun(ctx, "s0"); r.Steps == "[]" {
		t.Fatal("artifacts of a recent run cleared")
	}
	if f.pr.n != 1 {
		t.Fatal("audit not pruned")
	}
	if _, err := f.svc.CleanUp(ctx, []string{"../etc"}); err == nil {
		t.Fatal("unknown item accepted")
	}
}

func TestForeverAndSymlinks(t *testing.T) {
	f := newFixture(t)
	f.vals["retention.recordingsDays"] = 0
	outside := filepath.Join(t.TempDir(), "keep.txt")
	if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := f.now.Add(-100 * day)
	_ = os.Chtimes(outside, old, old)
	_ = os.MkdirAll(filepath.Join(f.dir, "logs"), 0o755)
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(f.dir, "logs", "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(f.dir, "tmp")); err != nil {
		t.Fatal(err)
	}
	rec := f.file(t, "recordings/a.mp4", 1, 400*day)
	if _, err := f.svc.CleanUp(t.Context(), []string{"recordings", "logs", "temp"}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{outside, rec} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s removed", p)
		}
	}
}

func TestThresholdRemovesOldestRecordings(t *testing.T) {
	f := newFixture(t)
	f.vals["retention.recordingsDays"] = 0
	a := f.file(t, "recordings/a", 10, 3*day)
	b := f.file(t, "recordings/b", 10, 2*day)
	c := f.file(t, "recordings/c", 10, day)
	f.disk.free = 100
	removed := 0
	f.svc = housekeeping.New(housekeeping.Options{
		Q: f.e.Store.Q, DataDir: f.dir, Values: f.vals, Audit: f.pr, Now: func() time.Time { return f.now },
		Disk: func(string) (int64, int64, bool) {
			free := f.disk.free
			for _, p := range []string{a, b, c} {
				if _, err := os.Stat(p); os.IsNotExist(err) {
					free += 50
				}
			}
			removed++
			return 1000, free, true
		},
	})
	if _, err := f.svc.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	for p, gone := range map[string]bool{a: true, b: true, c: false} {
		_, err := os.Stat(p)
		if os.IsNotExist(err) != gone {
			t.Fatalf("%s gone=%v", p, !gone)
		}
	}
}

func TestUsageAndAPI(t *testing.T) {
	f := newFixture(t)
	f.file(t, "backups/b1.tar.gz", 300, 0)
	f.file(t, "recordings/r", 20, 0)
	f.file(t, "elsewhere/z", 9, 0)
	u, err := f.svc.Usage(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, p := range u.Parts {
		got[p.ID] = p.Bytes
	}
	if got["backups"] != 300 || got["recordings"] != 20 || got["other"] != 9 || u.DiskTotal != 1000 || u.Threshold != 85 {
		t.Fatalf("usage %+v", u)
	}
	housekeeping.Register(f.e.API, f.svc)
	f.e.Start()
	if code, _ := f.e.Do(http.MethodGet, "/api/v1/storage", ""); code != http.StatusUnauthorized {
		t.Fatalf("anonymous %d", code)
	}
	f.e.Owner()
	code, body := f.e.Do(http.MethodPost, "/api/v1/storage/cleanup", `{"items":["temp"]}`)
	var res housekeeping.CleanupResult
	if code != 200 || json.Unmarshal([]byte(body), &res) != nil || len(res.Items) == 0 {
		t.Fatalf("%d %s", code, body)
	}
	if code, _ := f.e.Do(http.MethodPost, "/api/v1/storage/cleanup", `{"items":["/"]}`); code != http.StatusUnprocessableEntity {
		t.Fatalf("bad item %d", code)
	}
	_, tok, _ := f.e.Auth.CreateAPIToken(t.Context(), "ro", []string{"settings.read"})
	f.e.Token = tok
	if code, _ := f.e.Do(http.MethodPost, "/api/v1/storage/cleanup", `{"items":["temp"]}`); code != http.StatusForbidden {
		t.Fatalf("read-only token %d", code)
	}
}

func TestUsageCountsSkillArtifacts(t *testing.T) {
	f := newFixture(t)
	f.file(t, "popcan.db", 5000, 0)
	if err := f.e.Store.Q.PutSkill(t.Context(), db.PutSkillParams{Slug: "demo", Meta: "{}"}); err != nil {
		t.Fatal(err)
	}
	if err := f.e.Store.Q.PutSkillArtifact(t.Context(), db.PutSkillArtifactParams{Slug: "demo", Name: "a", Kind: "text", Content: []byte("x"), SizeBytes: 1200}); err != nil {
		t.Fatal(err)
	}
	u, err := f.svc.Usage(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, p := range u.Parts {
		got[p.ID] = p.Bytes
	}
	if got["artifacts"] != 1200 || got["database"] != 3800 {
		t.Fatalf("%v", got)
	}
}

func TestRelieveOnlyWhenFull(t *testing.T) {
	f := newFixture(t)
	old := f.file(t, "logs/old", 10, 30*day)
	if _, err := f.svc.Relieve(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); err != nil || f.pr.n != 0 {
		t.Fatal("cleaned up with room on the disk", err, f.pr.n)
	}
	f.disk.free = 100
	if _, err := f.svc.Relieve(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) || f.pr.n != 1 {
		t.Fatal("a full disk was not relieved", err, f.pr.n)
	}
}

func TestRetentionDoesNotWaitAWeekForTheWindow(t *testing.T) {
	f := newFixture(t)
	old := f.file(t, "logs/old", 10, 8*day)
	f.now = f.now.Add(23 * time.Hour)
	if _, err := f.svc.Relieve(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal("cleaned up within a day of the last clean-up", err)
	}
	f.now = f.now.Add(time.Hour)
	if _, err := f.svc.Relieve(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("a day without a clean-up kept a log past its days", err)
	}
	again := f.file(t, "logs/again", 10, 8*day)
	f.now = f.now.Add(time.Hour)
	if _, err := f.svc.Relieve(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(again); err != nil {
		t.Fatal("cleaned up again an hour later", err)
	}
}
