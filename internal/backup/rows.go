package backup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	keptRows = "restore.backups"
	maxRows  = 10000
)

type kept struct {
	// Own is the list of Popcan's own backups with its areas and plan: it tells of places, which a restore leaves alone.
	Own *ownRows `json:"own,omitempty"`
	// Phone is nil when what the owner wanted of the phone could not be read; then the backup's word stands.
	Phone *db.Device `json:"phone,omitempty"`
	// CA is what the phone's container trusts.
	CA *db.GetDeviceCARow `json:"ca,omitempty"`
	// Machines are the servers joined now and the key they know. They are as real as the phone, whatever a backup says.
	Machines *machineRows `json:"machines,omitempty"`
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
	k.Own, k.Machines = ownRowsOf(ctx, db.New(conn)), machineRowsOf(ctx, db.New(conn))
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
	if k.Machines != nil {
		if err := st.Tx(ctx, func(q *db.Queries) error { return k.Machines.put(ctx, q, time.Now()) }); err != nil {
			return err
		}
	}
	if k.Phone == nil {
		return st.Q.SetDeviceMaintenance(ctx, db.SetDeviceMaintenanceParams{ID: fleet.PhoneID})
	}
	p := *k.Phone
	off := db.SetDeviceOffParams{OffAt: p.OffAt, OffRemindedAt: p.OffRemindedAt, ID: fleet.PhoneID}
	keep := func(q *db.Queries) error {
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
		if p.PeerUid.Valid || k.Machines != nil && p.SidecarToken != "" {
			if err := keepContainer(ctx, q, p, k.CA); err != nil {
				return err
			}
		}
		if err := q.SetDeviceState(ctx, db.SetDeviceStateParams{State: p.State, UpdatedAt: max(r.UpdatedAt, p.UpdatedAt), ID: fleet.PhoneID}); err != nil {
			return err
		}
		return q.SetDeviceOff(ctx, off)
	}
	return st.Tx(ctx, func(q *db.Queries) error {
		if err := keep(q); err != nil || k.Machines == nil && !p.PeerUid.Valid {
			return err
		}
		return q.PhoneKeep(ctx, db.PhoneKeepParams{Machine: p.Machine, Placement: max(p.Placement, 1), Last: p.PlacedLast, ID: fleet.PhoneID})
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
	if k.Own != nil {
		if err := k.Own.put(ctx, q); err != nil {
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
	_, err := q.BackupItemsCut(ctx, s.now().UnixMilli())
	return err
}

var (
	manifestParts = []string{"database", "stash-key", "skills", "pictures", partSound, "agent-data", "storage", "app-files"}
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
	m.Owner, m.Address, m.Version = textcap.Line(m.Owner, 80), textcap.Line(m.Address, 300), textcap.Line(m.Version, 80)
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
