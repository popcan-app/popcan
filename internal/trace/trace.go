package trace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
)

var (
	ErrNotFound = errors.New("trace: not found")
	ErrInvalid  = errors.New("trace: invalid work id")
	ErrStorage  = errors.New("trace: storage failure")
)

const (
	MaxTraceBytes   = 8 << 20
	MaxDataBytes    = 16 << 10
	DefaultKeepDays = 7
	DefaultMaxMiB   = 512
	maxList         = 500
)

var workID = regexp.MustCompile(`^wk_[A-Za-z0-9_-]{1,64}$`)

type TraceRecord struct {
	ID   int64           `json:"id"`
	At   int64           `json:"at" doc:"Unix milliseconds"`
	Kind string          `json:"kind"`
	Data json.RawMessage `json:"data"`
	Blob bool            `json:"blob"`
	Size int64           `json:"size"`
}

type TraceSummary struct {
	Work    string `json:"work"`
	Started int64  `json:"started"`
	Last    int64  `json:"last"`
	Records int64  `json:"records"`
	Bytes   int64  `json:"bytes"`
}

type Limits struct {
	Keep     time.Duration
	MaxBytes int64
}

type Store struct {
	q   *db.Queries
	dir string
	now func() time.Time
	// Hide is applied to everything that is written.
	Hide func([]byte) []byte
}

func New(q *db.Queries, dir string, now func() time.Time) *Store {
	return &Store{q: q, dir: dir, now: now}
}

func ValidWork(id string) bool { return workID.MatchString(id) }

// Add appends a record to a work's trace. data is stored as JSON up to 16 KiB; a blob is
// kept on disk unless it would take the trace over 8 MiB, then the record says so.
func (s *Store) Add(ctx context.Context, work, kind string, data any, blob []byte) error {
	if !ValidWork(work) || kind == "" || len(kind) > 40 {
		return ErrInvalid
	}
	b, err := json.Marshal(data)
	if err != nil || len(b) > MaxDataBytes {
		b = []byte(`{"dropped":true}`)
	}
	if s.Hide != nil {
		b, blob = s.Hide(b), s.Hide(blob)
	}
	name := ""
	size := int64(len(b))
	if len(blob) > 0 {
		used, err := s.q.TraceBytes(ctx, work)
		if err != nil {
			return ErrStorage
		}
		if used+int64(len(blob)) <= MaxTraceBytes {
			name = ids.New("b_")
			dir := filepath.Join(s.dir, work)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return ErrStorage
			}
			if err := os.WriteFile(filepath.Join(dir, name), blob, 0o600); err != nil {
				return ErrStorage
			}
			size += int64(len(blob))
		}
	}
	if _, err := s.q.InsertTraceRecord(ctx, db.InsertTraceRecordParams{Work: work, At: s.now().UnixMilli(), Kind: kind, Data: string(b), Blob: name, Size: size}); err != nil {
		return ErrStorage
	}
	return nil
}

func (s *Store) Records(ctx context.Context, work string, after int64, limit int) ([]TraceRecord, error) {
	if !ValidWork(work) {
		return nil, ErrInvalid
	}
	if limit <= 0 || limit > maxList {
		limit = 200
	}
	rows, err := s.q.ListTraceRecords(ctx, db.ListTraceRecordsParams{Work: work, After: after, Lim: int64(limit)})
	if err != nil {
		return nil, ErrStorage
	}
	out := make([]TraceRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, TraceRecord{ID: r.ID, At: r.At, Kind: r.Kind, Data: json.RawMessage(r.Data), Blob: r.Blob != "", Size: r.Size})
	}
	return out, nil
}

func (s *Store) Blob(ctx context.Context, work string, id int64) ([]byte, error) {
	if !ValidWork(work) {
		return nil, ErrInvalid
	}
	r, err := s.q.GetTraceRecord(ctx, db.GetTraceRecordParams{Work: work, ID: id})
	if errors.Is(err, sql.ErrNoRows) || (err == nil && r.Blob == "") {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, ErrStorage
	}
	b, err := os.ReadFile(filepath.Join(s.dir, work, filepath.Base(r.Blob)))
	if err != nil {
		return nil, ErrNotFound
	}
	return b, nil
}

func (s *Store) List(ctx context.Context, limit int) ([]TraceSummary, error) {
	if limit <= 0 || limit > maxList {
		limit = 100
	}
	rows, err := s.q.ListTraces(ctx, int64(limit))
	if err != nil {
		return nil, ErrStorage
	}
	out := make([]TraceSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, TraceSummary{Work: r.Work, Started: r.StartedAt, Last: r.LastAt, Records: r.Records, Bytes: r.Bytes})
	}
	return out, nil
}

// Delete removes a trace with its blobs.
func (s *Store) Delete(ctx context.Context, work string) error {
	if !ValidWork(work) {
		return ErrInvalid
	}
	if err := s.q.DeleteTrace(ctx, work); err != nil {
		return ErrStorage
	}
	if err := os.RemoveAll(filepath.Join(s.dir, work)); err != nil {
		return ErrStorage
	}
	return nil
}

// Prune deletes traces older than l.Keep, then the oldest ones while all traces together
// take more than l.MaxBytes.
func (s *Store) Prune(ctx context.Context, l Limits) error {
	if l.Keep <= 0 {
		l.Keep = DefaultKeepDays * 24 * time.Hour
	}
	if l.MaxBytes <= 0 {
		l.MaxBytes = DefaultMaxMiB << 20
	}
	stale, err := s.q.StaleTraces(ctx, s.now().Add(-l.Keep).UnixMilli())
	if err != nil {
		return ErrStorage
	}
	for _, w := range stale {
		if err := s.Delete(ctx, w); err != nil {
			return err
		}
	}
	for range maxList {
		total, err := s.q.TotalTraceBytes(ctx)
		if err != nil {
			return ErrStorage
		}
		if total <= l.MaxBytes {
			return nil
		}
		w, err := s.q.OldestTrace(ctx)
		if err != nil {
			return ErrStorage
		}
		if err := s.Delete(ctx, w); err != nil {
			return err
		}
	}
	return nil
}

// Shed deletes traces last written before a time, oldest first, until enough says so, and returns their size.
func (s *Store) Shed(ctx context.Context, before time.Time, enough func() bool) (int64, error) {
	old, err := s.q.StaleTraces(ctx, before.UnixMilli())
	if err != nil {
		return 0, ErrStorage
	}
	var freed int64
	for _, w := range old {
		if enough() {
			break
		}
		size, err := s.q.TraceBytes(ctx, w)
		if err != nil {
			return freed, ErrStorage
		}
		if err := s.Delete(ctx, w); err != nil {
			return freed, err
		}
		freed += size
	}
	return freed, nil
}
