package backup

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	keptRows    = "restore.backups"
	codeDamaged = "damaged"
	codeNewer   = "newer"
	codeOlder   = "older"
	maxRows     = 10000

	downloadPrefix = "popcan-"
	downloadSuffix = ".tar.gz.pcbk"
)

type kept struct {
	// Known is false when the database before the restore could not be read.
	Known bool        `json:"known"`
	Rows  []db.Backup `json:"rows"`
	// Phone is nil when what the owner wanted of the phone could not be read; then the backup's word stands.
	Phone *db.Device `json:"phone,omitempty"`
	// CA is what the phone's container trusts.
	CA *db.GetDeviceCARow `json:"ca,omitempty"`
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
	var k kept
	if p, err := phoneOf(ctx, conn); err == nil {
		k.Phone = &p
	}
	if ca, err := db.New(conn).GetDeviceCA(ctx, fleet.PhoneID); err == nil {
		k.CA = &ca
	}
	k.Rows, err = db.New(conn).BackupRows(ctx, maxRows)
	k.Known = err == nil
	return k
}

// phoneOf is the phone's row. A server that has none yet never turned a phone on, which counts as off.
func phoneOf(ctx context.Context, conn *sql.DB) (db.Device, error) {
	p, err := db.New(conn).GetDevice(ctx, fleet.PhoneID)
	if errors.Is(err, sql.ErrNoRows) {
		return db.Device{State: string(devices.Stopped)}, nil
	}
	return p, err
}

// KeepPhone puts what the owner wanted of the phone before a restore, on or off, over the word of the restored database.
// When this server has talked to its phone, the container has the token, the CA and the limits of the old row, whichever
// server the backup came from, so these stay too.
// It has to run before anything reads the phone's row; Recover forgets the file.
func KeepPhone(ctx context.Context, st *store.Store, dataDir string) error {
	b, err := os.ReadFile(filepath.Join(dataDir, keptRows))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var k kept
	_ = json.Unmarshal(b, &k)
	if err := fleet.ForgetLists(ctx, st.Q); err != nil {
		return err
	}
	if k.Phone == nil {
		return st.Q.SetDeviceMaintenance(ctx, db.SetDeviceMaintenanceParams{ID: fleet.PhoneID})
	}
	p := *k.Phone
	off := db.SetDeviceOffParams{OffAt: p.OffAt, OffRemindedAt: p.OffRemindedAt, ID: fleet.PhoneID}
	return st.Tx(ctx, func(q *db.Queries) error {
		r, err := q.GetDevice(ctx, fleet.PhoneID)
		switch {
		case errors.Is(err, sql.ErrNoRows) && p.SidecarToken == "":
			return nil
		case errors.Is(err, sql.ErrNoRows):
			if err := q.CreateDevice(ctx, db.CreateDeviceParams{
				ID: p.ID, Name: p.Name, Kind: p.Kind, State: p.State, CpuMillis: p.CpuMillis, MemoryMib: p.MemoryMib,
				Identity: p.Identity, SidecarToken: p.SidecarToken, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
			}); err != nil {
				return err
			}
			if err := q.SetDeviceMaintenance(ctx, db.SetDeviceMaintenanceParams{Maintenance: p.Maintenance, ID: p.ID}); err != nil {
				return err
			}
			if err := keepContainer(ctx, q, p, k.CA); err != nil {
				return err
			}
			return q.SetDeviceOff(ctx, off)
		case err != nil:
			return err
		}
		if err := q.SetDeviceMaintenance(ctx, db.SetDeviceMaintenanceParams{Maintenance: p.Maintenance, ID: fleet.PhoneID}); err != nil {
			return err
		}
		if p.PeerUid.Valid {
			if err := keepContainer(ctx, q, p, k.CA); err != nil {
				return err
			}
		}
		if err := q.SetDeviceState(ctx, db.SetDeviceStateParams{State: p.State, UpdatedAt: max(r.UpdatedAt, p.UpdatedAt), ID: fleet.PhoneID}); err != nil {
			return err
		}
		return q.SetDeviceOff(ctx, off)
	})
}

func keepContainer(ctx context.Context, q *db.Queries, p db.Device, ca *db.GetDeviceCARow) error {
	if err := q.SetDeviceContainer(ctx, db.SetDeviceContainerParams{
		CpuMillis: p.CpuMillis, MemoryMib: p.MemoryMib, Identity: p.Identity, SidecarToken: p.SidecarToken, PeerUid: p.PeerUid, DataID: p.DataID, ID: fleet.PhoneID,
	}); err != nil || ca == nil {
		return err
	}
	if err := q.DeleteDeviceCA(ctx, fleet.PhoneID); err != nil {
		return err
	}
	return q.PutDeviceCA(ctx, db.PutDeviceCAParams{Device: fleet.PhoneID, CertPem: ca.CertPem, KeyPem: ca.KeyPem, CreatedAt: p.UpdatedAt})
}

// Recover ends what the last run left unfinished. After a restore it puts the list of backups of the replaced database
// back, since the restored one is older than the backup it came from.
func (s *Service) Recover(ctx context.Context) error {
	s.sweep()
	s.recall()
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
// A damaged one is listed as such and not read again until its file changes. One that could not be read, or whose phone
// could not be asked for its snapshot, is an error and left for the next time.
func (s *Service) Adopt(ctx context.Context) error {
	files, err := os.ReadDir(s.dir())
	if errors.Is(err, os.ErrNotExist) {
		return s.adoptCopies(ctx)
	}
	if err != nil {
		return err
	}
	// Archives of another server may lie here before the first start. Listed, they would look like this server's own.
	if err := s.EnsureKey(ctx); err != nil {
		return err
	}
	errs := []error{s.adoptCopies(ctx)}
	for _, f := range files {
		id, ok := s.archiveOf(f)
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

// archiveOf is the id of the backup in a file. One that still has the name it was downloaded under gets the right one,
// unless that is taken.
func (s *Service) archiveOf(f os.DirEntry) (string, bool) {
	if id, ok := strings.CutSuffix(f.Name(), ".tar.gz"); ok {
		return id, true
	}
	id, ok := strings.CutSuffix(strings.TrimPrefix(f.Name(), downloadPrefix), downloadSuffix)
	if !ok || !strings.HasPrefix(f.Name(), downloadPrefix) || !ids.Valid(id, idPrefix) || !f.Type().IsRegular() {
		return "", false
	}
	if _, err := os.Lstat(s.file(id)); !errors.Is(err, os.ErrNotExist) {
		return "", false
	}
	return id, s.rename(filepath.Join(s.dir(), f.Name()), s.file(id)) == nil
}

// adoptCopies lists the copies of the phone that no backup names. They count as made by hand, so nothing removes them.
// What a failed backup left, also one that a crash of the server ended, is deleted. The copy of an update of the
// phone's system is listed with its reason, and leaves the list when a later update replaced it.
func (s *Service) adoptCopies(ctx context.Context) error {
	s.mu.Lock()
	devs := s.devices
	s.mu.Unlock()
	if devs == nil {
		return nil
	}
	s.adopting.Lock()
	defer s.adopting.Unlock()
	asked := s.now().UnixMilli()
	copies, err := devs.Copies(ctx)
	if err != nil || len(copies) == 0 {
		return err
	}
	rows, err := s.q.BackupCopies(ctx, maxRows)
	if err != nil {
		return err
	}
	there := map[string]bool{}
	for _, c := range copies {
		there[c.Ref] = true
	}
	var errs []error
	known, failed := map[string]bool{}, map[string]bool{}
	for _, r := range rows {
		known[r.ID], failed[r.ID] = true, r.Status == "failed"
		var named []BackupDeviceSnapshot
		_ = json.Unmarshal([]byte(r.Devices), &named)
		for _, d := range named {
			known[d.Ref] = true
		}
		gone := !slices.ContainsFunc(named, func(d BackupDeviceSnapshot) bool { return there[d.Ref] })
		if r.Status == "done" && r.Trigger == triggerUpdate && r.Label == labelImage && len(named) > 0 && gone && r.CreatedAt < asked {
			errs = append(errs, s.q.BackupDelete(ctx, r.ID))
		}
	}
	for _, c := range copies {
		if failed[c.Backup] && !known[c.Ref] {
			errs = append(errs, devs.Drop(ctx, []BackupDeviceSnapshot{{Device: fleet.PhoneID, Ref: c.Ref}}))
			continue
		}
		if known[c.Ref] || known[c.Backup] {
			continue
		}
		errs = append(errs, s.putCopy(ctx, c))
	}
	return errors.Join(errs...)
}

// AddCopy lists a copy the phone made by itself, unless it is listed.
func (s *Service) AddCopy(ctx context.Context, c PhoneCopy) error {
	s.adopting.Lock()
	defer s.adopting.Unlock()
	rows, err := s.q.BackupCopies(ctx, maxRows)
	if err != nil {
		return err
	}
	for _, r := range rows {
		var named []BackupDeviceSnapshot
		_ = json.Unmarshal([]byte(r.Devices), &named)
		if slices.ContainsFunc(named, func(d BackupDeviceSnapshot) bool { return d.Ref == c.Ref }) {
			return nil
		}
	}
	return s.putCopy(ctx, c)
}

func (s *Service) putCopy(ctx context.Context, c PhoneCopy) error {
	id := c.Backup
	if !ids.Valid(id, idPrefix) {
		id = ids.New(idPrefix)
	}
	at := min(c.Created.UnixMilli(), s.now().UnixMilli())
	p := finish(Manifest{ID: id, Parts: []string{"devices"}, Contents: []BackupContent{}, Devices: []BackupDeviceSnapshot{{Device: fleet.PhoneID, Name: textcap.Line(c.Name, 100), Ref: c.Ref, Size: c.Size}}}, c.Size, at)
	trigger, label := triggerManual, ""
	if c.Update {
		trigger, label = triggerUpdate, labelImage
	}
	return s.q.BackupPut(ctx, db.BackupPutParams{
		ID: id, Trigger: trigger, Label: label, Status: "done", CreatedAt: at, FinishedAt: at, Size: c.Size, Device: fleet.PhoneID, Parts: p.Parts, Devices: p.Devices, Contents: p.Contents,
	})
}

// AdoptCopies lists the copies of the phone anew.
func (s *Service) AdoptCopies(ctx context.Context) error { return s.adoptCopies(ctx) }

// KeepsCopy says whether the owner pinned a copy of the phone. When that cannot be read, it is kept.
func (s *Service) KeepsCopy(ctx context.Context, ref string) bool {
	rows, err := s.q.BackupCopies(ctx, maxRows)
	return err != nil || slices.ContainsFunc(rows, func(r db.BackupCopiesRow) bool {
		var named []BackupDeviceSnapshot
		_ = json.Unmarshal([]byte(r.Devices), &named)
		return r.Pinned == 1 && slices.ContainsFunc(named, func(d BackupDeviceSnapshot) bool { return d.Ref == ref })
	})
}

func (s *Service) adopt(ctx context.Context, id string) error {
	old, err := s.q.BackupGet(ctx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if old.Status == "done" || old.Status == "running" {
		return nil
	}
	f, err := os.Open(s.file(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if old.Error == codeDamaged && old.Size == st.Size() && old.FinishedAt == st.ModTime().UnixMilli() {
		return nil
	}
	r, err := s.row(ctx, id, f, st.Size(), st.ModTime())
	if err != nil {
		return err
	}
	if old.ID != "" {
		r.Trigger, r.CreatedAt, r.Pinned = old.Trigger, old.CreatedAt, old.Pinned
	}
	if _, err := os.Lstat(s.file(id)); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return s.q.BackupPut(ctx, db.BackupPutParams(r))
}

// row is the row of an archive. All the archive says is checked, since a file may have come from anywhere. A damaged
// one keeps the time of its file, which tells whether the file changed since.
func (s *Service) row(ctx context.Context, id string, file io.Reader, size int64, changed time.Time) (db.Backup, error) {
	at := min(changed.UnixMilli(), s.now().UnixMilli())
	r := db.Backup{ID: id, Trigger: "manual", Status: "done", CreatedAt: at, FinishedAt: at, Size: size, Parts: "[]", Devices: "[]", Contents: "[]"}
	src := &source{ctx: ctx, r: file}
	br := bufio.NewReaderSize(src, sealedChunk+1)
	key, sealed := ReadKeyID(br)
	r.KeyID = key
	m, err := Manifest{}, ErrArchive
	if sealed {
		priv, kerr := s.opening(key, "")
		if kerr != nil {
			return r, nil //nolint:nilerr // without its key an archive tells no more than its header
		}
		var o *opener
		if o, err = newOpener(br, priv); err == nil {
			m, err = ReadManifest(o, s.lim)
		}
	}
	if src.err != nil {
		return db.Backup{}, src.err
	}
	if r.Error = fault(err, m.ID == id); r.Error != "" {
		r.Status, r.FinishedAt = "failed", changed.UnixMilli()
		return r, nil
	}
	m = m.clean()
	if m.Created > 0 && m.Created <= at {
		r.CreatedAt = m.Created
	}
	if m.Trigger == triggerSchedule || m.Trigger == triggerRestore {
		r.Trigger = m.Trigger
	}
	p := finish(m, r.Size, at)
	r.Parts, r.Devices, r.Contents = p.Parts, p.Devices, p.Contents
	return r, nil
}

func fault(err error, own bool) string {
	switch {
	case errors.Is(err, ErrNewer):
		return codeNewer
	case err != nil || !own:
		return codeDamaged
	}
	return ""
}

// source tells an archive that could not be read from one that is damaged.
type source struct {
	ctx context.Context //nolint:containedctx // it stops the reading of one archive, which takes no context
	r   io.Reader
	err error
}

func (s *source) Read(p []byte) (int, error) {
	if s.err == nil {
		s.err = s.ctx.Err()
	}
	if s.err != nil {
		return 0, s.err
	}
	n, err := s.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		s.err = err
	}
	return n, err
}

var (
	manifestParts = []string{"database", "stash-key", "skills", "pictures", "agent-data", "storage", "app-files"}
	contentKinds  = []string{ContentDatabase, ContentStorage, ContentApp, ContentBrowser}
	contentMisses = []string{"", MissingFile, MissingPhone, MissingApp, MissingTooLarge, MissingImage, MissingFailed}
)

// clean leaves of a manifest what may stand in a row and be shown.
func (m Manifest) clean() Manifest {
	parts := []string{}
	for _, p := range manifestParts {
		if slices.Contains(m.Parts, p) {
			parts = append(parts, p)
		}
	}
	m.Parts = parts
	m.Devices = []BackupDeviceSnapshot{}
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
