package backup

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	keptRows    = "restore.backups"
	codeDamaged = "damaged"
	maxRows     = 10000
)

type kept struct {
	// Known is false when the database before the restore could not be read.
	Known bool        `json:"known"`
	Rows  []db.Backup `json:"rows"`
}

// saveRows keeps the list of backups of the database a restore replaces. A restore that goes on after it was cut off
// keeps what the first try saved.
func saveRows(ctx context.Context, database, file string) error {
	if _, err := os.Lstat(file); err == nil {
		return nil
	}
	b, err := json.Marshal(rowsOf(ctx, database))
	if err != nil {
		return err
	}
	if err := os.WriteFile(file+".new", b, 0o600); err != nil {
		return err
	}
	return os.Rename(file+".new", file)
}

func rowsOf(ctx context.Context, database string) kept {
	if _, err := os.Stat(database); err != nil {
		return kept{}
	}
	conn, err := sql.Open("sqlite", "file:"+(&url.URL{Path: database}).EscapedPath()+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return kept{}
	}
	defer func() { _ = conn.Close() }()
	rows, err := db.New(conn).BackupRows(ctx, maxRows)
	if err != nil {
		return kept{}
	}
	return kept{Known: true, Rows: rows}
}

// Recover ends what the last run left unfinished. After a restore it puts the list of backups of the replaced database
// back, since the restored one is older than the backup it came from.
func (s *Service) Recover(ctx context.Context) error {
	file := filepath.Join(s.data, keptRows)
	b, err := os.ReadFile(file)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s.interrupted(ctx, s.q)
	case err != nil:
		return err
	}
	var k kept
	_ = json.Unmarshal(b, &k)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := s.q.WithTx(tx)
	if !k.Known {
		if k.Rows, err = q.BackupRows(ctx, maxRows); err != nil {
			return err
		}
	}
	if err := q.BackupClear(ctx); err != nil {
		return err
	}
	for _, r := range k.Rows {
		if r.Status == "done" && r.Device == "" {
			if st, err := os.Lstat(s.file(r.ID)); err != nil || !st.Mode().IsRegular() {
				continue
			}
		}
		if err := q.BackupPut(ctx, db.BackupPutParams(r)); err != nil {
			return err
		}
	}
	if err := s.interrupted(ctx, q); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return os.Remove(file)
}

func (s *Service) interrupted(ctx context.Context, q *db.Queries) error {
	return q.BackupInterrupted(ctx, s.now().UnixMilli())
}

// Adopt lists the archives in the folder of backups that no finished backup stands for, by what each says about itself.
// One that cannot be read is listed as damaged and not read again.
func (s *Service) Adopt(ctx context.Context) error {
	files, err := os.ReadDir(s.dir())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, f := range files {
		id, ok := strings.CutSuffix(f.Name(), ".tar.gz")
		if !ok || !ids.Valid(id, idPrefix) || !f.Type().IsRegular() {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		errs = append(errs, s.adopt(ctx, id))
	}
	return errors.Join(errs...)
}

func (s *Service) adopt(ctx context.Context, id string) error {
	old, err := s.q.BackupGet(ctx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if old.Status == "done" || old.Status == "running" || old.Error == codeDamaged {
		return nil
	}
	r, ok := s.read(ctx, id)
	if !ok {
		return ctx.Err()
	}
	if old.ID != "" {
		r.Trigger, r.CreatedAt, r.Pinned = old.Trigger, old.CreatedAt, old.Pinned
	}
	if !s.exists(id) {
		return nil
	}
	return s.q.BackupPut(ctx, db.BackupPutParams(r))
}

func (s *Service) exists(id string) bool {
	_, err := os.Lstat(s.file(id))
	return err == nil
}

// read is the row of an archive. All the archive says is checked, since a file may have come from anywhere.
func (s *Service) read(ctx context.Context, id string) (db.Backup, bool) {
	f, err := os.Open(s.file(id))
	if err != nil {
		return db.Backup{}, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return db.Backup{}, false
	}
	at := min(st.ModTime().UnixMilli(), s.now().UnixMilli())
	r := db.Backup{ID: id, Trigger: "manual", Status: "done", CreatedAt: at, FinishedAt: at, Size: st.Size(), Parts: "[]", Devices: "[]", Contents: "[]"}
	br := bufio.NewReaderSize(&canceled{ctx: ctx, r: f}, sealedChunk+1)
	if key, ok := ReadKeyID(br); ok {
		r.KeyID = key
		return r, true
	}
	m, err := ReadManifest(br, s.lim)
	if ctx.Err() != nil {
		return db.Backup{}, false
	}
	if err != nil || m.ID != id {
		r.Status, r.Error = "failed", codeDamaged
		return r, true
	}
	m = m.clean(s.taken(ctx, m))
	if m.Created > 0 && m.Created <= at {
		r.CreatedAt = m.Created
	}
	if m.Trigger == "schedule" {
		r.Trigger = m.Trigger
	}
	p := finish(m, r.Size, at)
	r.Parts, r.Devices, r.Contents = p.Parts, p.Devices, p.Contents
	return r, true
}

type canceled struct {
	ctx context.Context //nolint:containedctx // it stops the reading of one archive, which takes no context
	r   *os.File
}

func (c *canceled) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

var (
	manifestParts = []string{"database", "stash-key", "skills", "agent-data", "storage", "app-files", "devices"}
	contentKinds  = []string{ContentDatabase, ContentStorage, ContentApp, ContentBrowser}
	contentMisses = []string{"", MissingFile, MissingPhone, MissingApp, MissingTooLarge, MissingImage, MissingFailed}
)

// taken are the snapshots the phone has for a backup. An archive may name any other, which removing its backup would
// delete, so without an answer none counts.
func (s *Service) taken(ctx context.Context, m Manifest) []string {
	s.mu.Lock()
	devs := s.devices
	s.mu.Unlock()
	if devs == nil || len(m.Devices) == 0 {
		return nil
	}
	refs, err := devs.Taken(ctx, m.ID)
	if err != nil {
		return nil
	}
	return refs
}

// clean leaves of a manifest what may stand in a row and be shown.
func (m Manifest) clean(taken []string) Manifest {
	parts := []string{}
	for _, p := range manifestParts {
		if slices.Contains(m.Parts, p) {
			parts = append(parts, p)
		}
	}
	m.Parts = parts
	devs := []BackupDeviceSnapshot{}
	for _, d := range m.Devices {
		if d.Device == fleet.PhoneID && slices.Contains(taken, d.Ref) && len(devs) == 0 {
			devs = append(devs, BackupDeviceSnapshot{Device: d.Device, Name: textcap.Line(d.Name, 100), Ref: d.Ref, Size: max(d.Size, 0)})
		}
	}
	m.Devices = devs
	contents := []BackupContent{}
	for _, c := range m.Contents {
		if len(contents) == maxContents {
			break
		}
		if !slices.Contains(contentKinds, c.Kind) || !slices.Contains(contentMisses, c.Missing) || c.App != "" && !deviceapi.ValidPackage(c.App) {
			continue
		}
		c.Owner, c.Path = textcap.Line(c.Owner, 200), textcap.Line(c.Path, 1024)
		c.Files, c.Bytes = max(c.Files, 0), max(c.Bytes, 0)
		contents = append(contents, c)
	}
	m.Contents = contents
	return m
}
