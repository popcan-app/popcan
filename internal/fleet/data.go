package fleet

import (
	"context"
	"database/sql"
	"errors"
	"math"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/phonefit"
	"github.com/popcan-app/popcan/internal/store/db"
)

// known is the phone's row as it fits the data the phone has now. What the row holds of other data goes: the pinned uid
// of the helper app, which Android gives anew, and the lists of ForgetLists.
func (m *Manager) known(ctx context.Context) (db.Device, error) {
	r, err := m.row(ctx)
	if err != nil {
		return db.Device{}, err
	}
	id, err := m.p.DataID(ctx, PhoneID)
	if err != nil || id == r.DataID {
		return r, err
	}
	if err := ForgetLists(ctx, m.q); err != nil {
		return db.Device{}, err
	}
	if err := m.q.SetDeviceData(ctx, db.SetDeviceDataParams{DataID: id, ID: PhoneID}); err != nil {
		return db.Device{}, err
	}
	m.log.Info("the phone has new data", "device", PhoneID)
	return m.row(ctx)
}

// ForgetLists drops what the server noted of the data of another phone: which contacts that one held under which
// number, its apps and the notifications it showed.
func ForgetLists(ctx context.Context, q *db.Queries) error {
	_, err := q.NotificationSeenPrune(ctx, math.MaxInt64)
	return errors.Join(err,
		q.PruneDevicePackages(ctx, db.PruneDevicePackagesParams{Device: PhoneID, SeenAt: math.MaxInt64}),
		relist(ctx, q))
}

func relist(ctx context.Context, q *db.Queries) error {
	return q.ContactSyncDeviceListed(ctx, db.ContactSyncDeviceListedParams{Device: PhoneID})
}

func peerOf(r db.Device) *uint32 {
	if !r.PeerUid.Valid || r.PeerUid.Int64 < 0 || r.PeerUid.Int64 > math.MaxUint32 {
		return nil
	}
	return new(uint32(r.PeerUid.Int64))
}

// restoreData puts a copy back with the uid its helper app has: the copy may be of data this phone no longer has.
func (m *Manager) restoreData(ctx context.Context, snap string) error {
	if _, err := m.known(ctx); err != nil {
		return err
	}
	list, err := m.p.ListSnapshots(ctx, PhoneID)
	if err != nil {
		return err
	}
	var peer sql.NullInt64
	for _, s := range list {
		if s.ID == snap && s.Peer != nil {
			peer = sql.NullInt64{Int64: int64(*s.Peer), Valid: true}
		}
	}
	r, err := m.row(ctx)
	if err != nil {
		return err
	}
	// Stored first: a server that ends in the middle must not take the data for whole.
	c, noted := leftover(r)
	was := c.Half
	if c.Half = true; noted && !was {
		if err := m.write(ctx, c); err != nil {
			return err
		}
	}
	if err := m.p.RestoreSnapshot(ctx, PhoneID, snap); err != nil {
		if !errors.Is(err, devices.ErrNotFound) && !errors.Is(err, devices.ErrState) && !refused(err) {
			return errors.Join(ErrHalf, err)
		}
		if c.Half = was; noted && !was {
			err = errors.Join(err, m.write(ctx, c))
		}
		return err
	}
	if err := m.fitHere(ctx); err != nil {
		return errors.Join(ErrHalf, err)
	}
	err = errors.Join(m.q.SetDeviceCopyPeer(ctx, db.SetDeviceCopyPeerParams{PeerUid: peer, ID: PhoneID}), relist(ctx, m.q))
	// A look at the phone that began before the restore may have left a connection with the old uid.
	m.drop(PhoneID)
	return err
}

// fitHere makes data that may come from a server with another type of processor run on this one. It changes nothing in
// data that does already.
func (m *Manager) fitHere(ctx context.Context) error {
	f, ok := m.p.(devices.DataFitter)
	arch := m.arch()
	if !ok || arch == "" {
		return nil
	}
	r, err := f.FitData(ctx, PhoneID, phonefit.Job{Look: true, Arch: arch})
	if ctx.Err() != nil || waits(err) {
		return errors.Join(ctx.Err(), err)
	}
	if err != nil {
		m.log.Warn("it is not known whether the apps of a copy fit this processor", "device", PhoneID, "error", err)
		return nil
	}
	if !r.Changed {
		return nil
	}
	r, err = f.FitData(ctx, PhoneID, phonefit.Job{Arch: arch})
	if r.Changed {
		off := 0
		for _, a := range r.Apps {
			if a.Fate == phonefit.Off {
				off++
			}
		}
		m.log.Info("a copy was made for another processor and fits this one now", "device", PhoneID, "switchedOff", off)
	}
	return err
}
