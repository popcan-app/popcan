package housekeeping

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	DirRecordings = "recordings"
	DirLogs       = "logs"
	DirTemp       = "tmp"

	maxWalk     = 200_000
	tempAge     = time.Hour
	auditRowEst = 120
)

var (
	ErrUnknownItem = errors.New("housekeeping: unknown item")
	ErrBusy        = errors.New("housekeeping: a clean-up is running")
)

type Values interface {
	Int(ctx context.Context, key string) int
}

type Pruner interface {
	Prune(ctx context.Context) (int64, error)
}

type Disk func(path string) (total, free int64, ok bool)

type Options struct {
	Q       *db.Queries
	DataDir string
	Values  Values
	Audit   Pruner
	Disk    Disk
	Now     func() time.Time
}

type Service struct {
	o  Options
	mu sync.Mutex

	fullMu sync.Mutex
	full   time.Time
}

// fullEvery is how long the time-based rules may wait for a Tick before Relieve applies them.
const fullEvery = 24 * time.Hour

func New(o Options) *Service {
	if o.Disk == nil {
		o.Disk = statDisk
	}
	return &Service{o: o, full: o.Now()}
}

type StoragePart struct {
	ID    string `json:"id"`
	Bytes int64  `json:"bytes"`
}

type StorageUsage struct {
	Parts      []StoragePart `json:"parts"`
	DiskTotal  int64         `json:"diskTotal"`
	DiskFree   int64         `json:"diskFree"`
	Threshold  int           `json:"threshold"`
	Incomplete bool          `json:"incomplete,omitempty"`
}

type CleanupItem struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Bytes int64  `json:"bytes"`
	Count int64  `json:"count"`
	Days  int    `json:"days,omitempty"`
	Keep  int    `json:"keep,omitempty"`
}

func (s *Service) path(parts ...string) string {
	return filepath.Join(append([]string{s.o.DataDir}, parts...)...)
}

type walked struct {
	bytes, files int64
	partial      bool
}

func walk(root string, f func(path string, info fs.FileInfo)) walked {
	var w walked
	n := 0
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			w.partial = true
			return skipOn(d)
		}
		n++
		if n > maxWalk {
			w.partial = true
			return filepath.SkipAll
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, ok := fileInfo(d)
		if !ok {
			w.partial = true
			return nil
		}
		w.bytes += info.Size()
		w.files++
		if f != nil {
			f(p, info)
		}
		return nil
	})
	return w
}

func (s *Service) Usage(ctx context.Context) (StorageUsage, error) {
	u := StorageUsage{Threshold: s.o.Values.Int(ctx, "retention.diskPercent")}
	u.DiskTotal, u.DiskFree, _ = s.o.Disk(s.o.DataDir)
	var dbBytes int64
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if st, err := os.Stat(s.path("popcan.db" + suffix)); err == nil {
			dbBytes += st.Size()
		}
	}
	artifacts, err := s.o.Q.RunArtifactBytes(ctx)
	if err != nil {
		return StorageUsage{}, err
	}
	kept, err := s.o.Q.SkillArtifactBytes(ctx)
	if err != nil {
		return StorageUsage{}, err
	}
	artifacts = min(artifacts+kept, dbBytes)
	known := map[string]bool{"popcan.db": true, "popcan.db-wal": true, "popcan.db-shm": true}
	parts := []StoragePart{{ID: "database", Bytes: dbBytes - artifacts}, {ID: "artifacts", Bytes: artifacts}}
	for _, d := range []struct{ id, dir string }{
		{"backups", "backups"},
		{"skills", "skills"},
		{"agentdata", "agentdata"},
		{"recordings", DirRecordings},
		{"logs", DirLogs},
	} {
		w := walk(s.path(d.dir), nil)
		u.Incomplete = u.Incomplete || w.partial
		parts = append(parts, StoragePart{ID: d.id, Bytes: w.bytes})
		known[d.dir] = true
	}
	var other int64
	entries, _ := os.ReadDir(s.o.DataDir)
	for _, e := range entries {
		if known[e.Name()] {
			continue
		}
		w := walk(s.path(e.Name()), nil)
		u.Incomplete = u.Incomplete || w.partial
		other += w.bytes
	}
	parts = append(parts, StoragePart{ID: "other", Bytes: other})
	u.Parts = parts
	return u, nil
}

func (s *Service) days(ctx context.Context, key string) int { return s.o.Values.Int(ctx, key) }

func (s *Service) older(dir string, cut time.Time) walked {
	var w walked
	r := walk(s.path(dir), func(_ string, info fs.FileInfo) {
		if info.ModTime().Before(cut) {
			w.bytes += info.Size()
			w.files++
		}
	})
	w.partial = r.partial
	return w
}

func (s *Service) temp(now time.Time) walked {
	w := s.older(DirTemp, now.Add(-tempAge))
	entries, _ := os.ReadDir(s.o.DataDir)
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasPrefix(e.Name(), ".export-") {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().Before(now.Add(-tempAge)) {
			w.bytes += info.Size()
			w.files++
		}
	}
	return w
}

func (s *Service) Plan(ctx context.Context) ([]CleanupItem, error) {
	now := s.o.Now()
	runDays := s.days(ctx, "retention.runDays")
	cut := now.AddDate(0, 0, -runDays).Unix()
	runs, err := s.o.Q.CountRunsBefore(ctx, cut)
	if err != nil {
		return nil, err
	}
	runBytes, err := s.o.Q.RunBytesBefore(ctx, cut)
	if err != nil {
		return nil, err
	}
	keep := s.days(ctx, "retention.artifactRuns")
	art, err := s.o.Q.RunArtifactsBeyond(ctx, int64(keep))
	if err != nil {
		return nil, err
	}
	auditOld, err := s.o.Q.CountAuditBefore(ctx, now.AddDate(-1, 0, 0).Unix())
	if err != nil {
		return nil, err
	}
	items := []CleanupItem{
		{ID: "runs", Kind: "other", Count: runs, Bytes: runBytes, Days: runDays},
		{ID: "artifacts", Kind: "artifacts", Count: art.Runs, Bytes: art.Bytes, Keep: keep},
	}
	if d := s.days(ctx, "retention.recordingsDays"); d > 0 {
		w := s.older(DirRecordings, now.AddDate(0, 0, -d))
		items = append(items, CleanupItem{ID: "recordings", Kind: "recordings", Count: w.files, Bytes: w.bytes, Days: d})
	}
	d := s.days(ctx, "retention.logcatDays")
	w := s.older(DirLogs, now.AddDate(0, 0, -d))
	items = append(items, CleanupItem{ID: "logs", Kind: "logs", Count: w.files, Bytes: w.bytes, Days: d})
	t := s.temp(now)
	items = append(items, CleanupItem{ID: "temp", Kind: "caches", Count: t.files, Bytes: t.bytes})
	items = append(items, CleanupItem{ID: "audit", Kind: "logs", Count: auditOld, Bytes: auditOld * auditRowEst, Days: 365})
	return items, nil
}

func removeOlder(root string, cut time.Time) int64 {
	var freed int64
	var victims []string
	walk(root, func(p string, info fs.FileInfo) {
		if info.ModTime().Before(cut) {
			victims = append(victims, p)
			freed += info.Size()
		}
	})
	var got int64
	for _, p := range victims {
		if st, err := os.Lstat(p); err == nil && st.Mode().IsRegular() && os.Remove(p) == nil {
			got += st.Size()
		}
	}
	return got
}

func (s *Service) CleanUp(ctx context.Context, ids []string) (int64, error) {
	for _, id := range ids {
		if !slices.Contains([]string{"runs", "artifacts", "recordings", "logs", "temp", "audit"}, id) {
			return 0, ErrUnknownItem
		}
	}
	if !s.mu.TryLock() {
		return 0, ErrBusy
	}
	defer s.mu.Unlock()
	plan, err := s.Plan(ctx)
	if err != nil {
		return 0, err
	}
	sizes := map[string]int64{}
	for _, it := range plan {
		sizes[it.ID] = it.Bytes
	}
	now := s.o.Now()
	var freed int64
	for _, id := range ids {
		switch id {
		case "runs":
			if _, err := s.o.Q.PruneRunsBefore(ctx, now.AddDate(0, 0, -s.days(ctx, "retention.runDays")).Unix()); err != nil {
				return freed, err
			}
			freed += sizes[id]
		case "artifacts":
			if _, err := s.o.Q.ClearRunArtifacts(ctx, int64(s.days(ctx, "retention.artifactRuns"))); err != nil {
				return freed, err
			}
			freed += sizes[id]
		case "recordings":
			if d := s.days(ctx, "retention.recordingsDays"); d > 0 {
				freed += removeOlder(s.path(DirRecordings), now.AddDate(0, 0, -d))
			}
		case "logs":
			freed += removeOlder(s.path(DirLogs), now.AddDate(0, 0, -s.days(ctx, "retention.logcatDays")))
		case "temp":
			freed += removeOlder(s.path(DirTemp), now.Add(-tempAge))
			entries, _ := os.ReadDir(s.o.DataDir)
			for _, e := range entries {
				if e.Type().IsRegular() && strings.HasPrefix(e.Name(), ".export-") {
					if info, err := e.Info(); err == nil && info.ModTime().Before(now.Add(-tempAge)) && os.Remove(s.path(e.Name())) == nil {
						freed += info.Size()
					}
				}
			}
		case "audit":
			if s.o.Audit != nil {
				if _, err := s.o.Audit.Prune(ctx); err != nil {
					return freed, err
				}
				freed += sizes[id]
			}
		}
	}
	return freed, nil
}

func (s *Service) overThreshold(ctx context.Context) bool {
	total, free, ok := s.o.Disk(s.o.DataDir)
	if !ok || total <= 0 {
		return false
	}
	return (total-free)*100/total >= int64(s.o.Values.Int(ctx, "retention.diskPercent"))
}

func (s *Service) Tick(ctx context.Context) (int64, error) {
	freed, err := s.CleanUp(ctx, []string{"runs", "artifacts", "recordings", "logs", "temp", "audit"})
	if err != nil {
		return freed, err
	}
	s.fullMu.Lock()
	s.full = s.o.Now()
	s.fullMu.Unlock()
	if !s.overThreshold(ctx) {
		return freed, nil
	}
	type file struct {
		path string
		mod  time.Time
		size int64
	}
	var files []file
	walk(s.path(DirRecordings), func(p string, info fs.FileInfo) {
		files = append(files, file{p, info.ModTime(), info.Size()})
	})
	slices.SortFunc(files, func(a, b file) int {
		if c := a.mod.Compare(b.mod); c != 0 {
			return c
		}
		return strings.Compare(a.path, b.path)
	})
	for _, f := range files {
		if !s.overThreshold(ctx) {
			break
		}
		if os.Remove(f.path) == nil {
			freed += f.size
		}
	}
	return freed, nil
}

// Relieve cleans up as Tick does, but only while the disk is fuller than the owner allows or no Tick ran for a day.
func (s *Service) Relieve(ctx context.Context) (int64, error) {
	s.fullMu.Lock()
	due := s.o.Now().Sub(s.full) >= fullEvery
	s.fullMu.Unlock()
	if !due && !s.overThreshold(ctx) {
		return 0, nil
	}
	return s.Tick(ctx)
}

func (s *Service) Run(ctx context.Context, every time.Duration, tick func(context.Context)) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func skipOn(d fs.DirEntry) error {
	if d != nil && d.IsDir() {
		return filepath.SkipDir
	}
	return nil
}

func fileInfo(d fs.DirEntry) (fs.FileInfo, bool) {
	info, err := d.Info()
	return info, err == nil
}
