package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/disks"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// copiesRead is how many of the newest backups of a thing are looked at for the best place.
const copiesRead = 50

var errPlacesBroken = errors.New("the list of backup places cannot be read")

// backupRank orders where a backup lies, the best last.
var backupRank = map[string]int{"none": 0, "same": 1, "disk": 2, "outside": 3}

// onDisks is what each part of Popcan keeps on the disks of a machine. When one cannot say it, every disk is kept in.
func (a *App) onDisks(ctx context.Context, machine string) ([]disks.Lying, error) {
	k, err := a.keptAt(ctx, machine)
	if err != nil {
		return nil, err
	}
	out, errs := []disks.Lying{}, []error{}
	for _, part := range []func(context.Context, string, *keptPlaces) ([]disks.Lying, error){a.ownOnDisks, a.phoneOnDisks, a.backupsOnDisks, a.appsOnDisks, a.sharedOnDisks, a.storagesOnDisks} {
		all, err := part(ctx, machine, k)
		out, errs = append(out, all...), append(errs, err)
	}
	return out, errors.Join(errs...)
}

// keptPlaces is where the backup places lie, seen from one machine.
type keptPlaces struct {
	a       *App
	machine string
	places  []backup.BackupPlace
	shares  map[[2]string]bool
}

func (a *App) keptAt(ctx context.Context, machine string) (*keptPlaces, error) {
	k := &keptPlaces{a: a, machine: machine, shares: map[[2]string]bool{}}
	if a.Surfaces.Own == nil {
		return k, nil
	}
	all, err := a.Surfaces.Own.Places(ctx)
	if err != nil {
		return nil, err
	}
	if all.Broken {
		return nil, errPlacesBroken
	}
	k.places = all.Items
	return k, nil
}

// placeAt is the machine and the disk a place is on; outside is one on none of ours.
func placeAt(p backup.BackupPlace) (machine, disk string, outside bool) {
	switch p.Kind {
	case "here":
		return "", "", false
	case "disk":
		return "", p.Disk, false
	case "machine":
		return p.Machine, "", false
	}
	return "", "", true
}

// of says where a thing on this disk is backed up best.
func (k *keptPlaces) of(ctx context.Context, disk string, copies []backup.OwnBackup) disks.DiskThing {
	out := disks.DiskThing{Backup: "none"}
	for _, c := range copies {
		if c.Status != "done" {
			continue
		}
		for _, spot := range c.Places {
			if spot.State != "done" && spot.State != "kept" {
				continue
			}
			for _, p := range k.places {
				if p.ID != spot.Place {
					continue
				}
				if is := k.from(ctx, disk, p); backupRank[is] > backupRank[out.Backup] {
					out.Backup, out.BackupAt, out.BackupOn = is, c.Created, p.Name
				}
			}
		}
	}
	return out
}

func (k *keptPlaces) from(ctx context.Context, disk string, p backup.BackupPlace) string {
	machine, at, outside := placeAt(p)
	if outside || machine != k.machine {
		return "outside"
	}
	pair := [2]string{disk, at}
	same, known := k.shares[pair]
	if !known {
		var err error
		if same, err = k.a.Disks.SharesDrive(ctx, machine, disk, at); err != nil {
			same = true
		}
		k.shares[pair] = same
	}
	if same {
		return "same"
	}
	return "disk"
}

func lies(disk, kind, id, title string, bytes int64, t disks.DiskThing) disks.Lying {
	t.Kind, t.ID, t.Title, t.Bytes = kind, id, title, bytes
	return disks.Lying{Disk: disk, DiskThing: t}
}

func sizeOr(n int64) int64 {
	if n <= 0 {
		return -1
	}
	return n
}

func (a *App) ownOnDisks(ctx context.Context, machine string, k *keptPlaces) ([]disks.Lying, error) {
	if machine != "" || a.Surfaces.Own == nil {
		return nil, nil
	}
	all, err := a.Surfaces.Own.List(ctx, "", copiesRead)
	if err != nil {
		return nil, err
	}
	return []disks.Lying{lies("", "popcan", "", "Popcan", newestSize(all.Items), k.of(ctx, "", all.Items))}, nil
}

func newestSize(all []backup.OwnBackup) int64 {
	for _, c := range all {
		if c.Status == "done" {
			return sizeOr(c.Size)
		}
	}
	return -1
}

func (a *App) phoneOnDisks(ctx context.Context, machine string, k *keptPlaces) ([]disks.Lying, error) {
	r, err := a.Store.Q.GetDevice(ctx, fleet.PhoneID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil || r.Machine != machine || a.Surfaces.Own == nil {
		return nil, err
	}
	all, err := a.Surfaces.Own.ListPhone(ctx, "", copiesRead)
	if err != nil {
		return nil, err
	}
	copies := []backup.OwnBackup{}
	for _, c := range all.Items {
		copies = append(copies, backup.OwnBackup{Status: c.Status, Created: c.Created, Size: c.Size, Places: c.Places})
	}
	return []disks.Lying{lies("", "phone", "", "Phone", newestSize(copies), k.of(ctx, "", copies))}, nil
}

func (a *App) backupsOnDisks(_ context.Context, machine string, k *keptPlaces) ([]disks.Lying, error) {
	var out []disks.Lying
	for _, p := range k.places {
		at, disk, outside := placeAt(p)
		if outside || at != machine || p.Kind == "here" && p.Bytes == 0 {
			continue
		}
		title := p.Name
		if p.Kind != "disk" {
			title = "Backups"
		}
		out = append(out, lies(disk, "backups", "", title, p.Bytes, disks.DiskThing{Backup: "none"}))
	}
	return out, nil
}

func (a *App) copiesOf(ctx context.Context, thing string) ([]backup.OwnBackup, error) {
	if a.Surfaces.Own == nil {
		return nil, nil
	}
	st, err := a.Surfaces.Own.AppCopies(ctx, thing)
	if err != nil {
		return nil, err
	}
	out := []backup.OwnBackup{}
	for _, c := range st.Copies {
		out = append(out, c.OwnBackup)
	}
	return out, nil
}

func (a *App) appsOnDisks(ctx context.Context, machine string, k *keptPlaces) ([]disks.Lying, error) {
	rows, err := a.Store.Q.ServerAppList(ctx)
	if err != nil {
		return nil, err
	}
	sizes := map[string]int64{}
	if m := a.serverSide.manager; m != nil && len(rows) > 0 {
		all, err := m.List(ctx)
		if err != nil {
			return nil, err
		}
		for _, x := range all {
			sizes[x.ID] = x.Disk
		}
	}
	var out []disks.Lying
	for _, r := range rows {
		if r.Machine != machine || r.State == string(serverapps.Draft) {
			continue
		}
		copies, err := a.copiesOf(ctx, r.ID)
		if err != nil {
			return nil, err
		}
		title := r.Title
		if title == "" {
			title = r.ID
		}
		out = append(out, lies(r.Seat, "app", r.ID, title, sizeOr(sizes[r.ID]), k.of(ctx, r.Seat, copies)))
	}
	left, err := a.leftOnDisks(ctx, machine, rows)
	return append(out, left...), err
}

// leftOnDisks is what apps that moved to another server left on the further disks of a machine. The owner can go back to it
// for some days. What is left on the main disk was never in the list.
func (a *App) leftOnDisks(ctx context.Context, machine string, rows []db.ServerApp) ([]disks.Lying, error) {
	ways, err := a.Store.Q.WaysBackAt(ctx, machine)
	if err != nil {
		return nil, err
	}
	var out []disks.Lying
	for _, w := range ways {
		app := strings.TrimPrefix(w.Thing, "app:")
		i := slices.IndexFunc(rows, func(r db.ServerApp) bool { return r.ID == app })
		if w.Seat == "" || i >= 0 && rows[i].Machine == machine && rows[i].Seat == w.Seat {
			continue
		}
		title := app
		if i >= 0 && rows[i].Title != "" {
			title = rows[i].Title
		}
		out = append(out, lies(w.Seat, "app", app, title+", as it was before it moved", -1, disks.DiskThing{Backup: "none"}))
	}
	return out, nil
}

func (a *App) sharedOnDisks(ctx context.Context, machine string, k *keptPlaces) ([]disks.Lying, error) {
	m := a.serverSide.manager
	if m == nil {
		return nil, nil
	}
	all, err := m.Shared(ctx)
	if errors.Is(err, serverapps.ErrNotBuilt) {
		return nil, nil
	}
	var out []disks.Lying
	for _, x := range all {
		if x.Machine != machine || x.Size <= 0 {
			continue
		}
		copies, err := a.copiesOf(ctx, spec.SharedOf(machine))
		if err != nil {
			return nil, err
		}
		out = append(out, lies("", "shared", "", "Shared folders", x.Size, k.of(ctx, "", copies)))
	}
	return out, err
}

func (a *App) storagesOnDisks(ctx context.Context, machine string, k *keptPlaces) ([]disks.Lying, error) {
	rows, err := a.Store.Q.StoragePlaces(ctx)
	if err != nil {
		return nil, err
	}
	buckets, err := a.Store.Q.StorageBuckets(ctx)
	if err != nil {
		return nil, err
	}
	var out []disks.Lying
	for _, r := range rows {
		if r.Kind != "own" || r.Machine != machine {
			continue
		}
		bytes, t, err := a.storageKept(ctx, k, r, buckets)
		if err != nil {
			return nil, err
		}
		out = append(out, lies(r.Disk, "storage", r.ID, r.Name, bytes, t))
	}
	return out, nil
}

// storageKept is the backup of the bucket that is kept worst.
func (a *App) storageKept(ctx context.Context, k *keptPlaces, r db.StoragePlace, buckets []db.StorageBucket) (int64, disks.DiskThing, error) {
	bytes, worst, any := int64(0), disks.DiskThing{Backup: "none"}, false
	for _, b := range buckets {
		if b.Storage != r.ID {
			continue
		}
		bytes += b.Bytes
		copies, err := a.copiesOf(ctx, spec.BucketOf(b.Name))
		if err != nil {
			return 0, worst, err
		}
		if t := k.of(ctx, r.Disk, copies); !any || backupRank[t.Backup] < backupRank[worst.Backup] || backupRank[t.Backup] == backupRank[worst.Backup] && t.BackupAt < worst.BackupAt {
			worst, any = t, true
		}
	}
	return bytes, worst, nil
}
