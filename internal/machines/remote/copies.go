package remote

import (
	"context"
	"net/netip"
	"strings"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

var _ devices.VolumeKeeper = (*Provider)(nil)

// Volume is a copy of the phone on another machine, written as a name no engine takes for one of its own volumes.
type Volume struct {
	Machine  netip.Addr
	ID, Copy string
}

func (v Volume) String() string { return v.Machine.String() + "/" + v.ID + "/" + v.Copy }

func ParseVolume(name string) (Volume, bool) {
	parts := strings.Split(name, "/")
	if len(parts) != 3 || !devices.ValidID(parts[1]) || !devices.ValidID(parts[2]) {
		return Volume{}, false
	}
	at, err := netip.ParseAddr(parts[0])
	return Volume{Machine: at, ID: parts[1], Copy: parts[2]}, err == nil
}

func (p *Provider) Address() netip.Addr { return p.o.Address }

// DataVolume is empty: the phone would stay off for as long as the line takes.
func (p *Provider) DataVolume(string) string { return "" }

func (p *Provider) SnapshotVolume(id, snap string) string {
	return Volume{Machine: p.o.Address, ID: id, Copy: snap}.String()
}

func (p *Provider) EmptySnapshot(ctx context.Context, id, name string, peer *uint32) (devices.Snapshot, error) {
	return order(ctx, p, wire.PhoneCopyEmpty, wire.Phone{ID: id, Name: name, Peer: peer}, nil, func(s devices.Snapshot) bool {
		return validCopy(id)(s) && s.Name == name && (s.Peer == nil) == (peer == nil) && (peer == nil || *s.Peer == *peer)
	})
}

// Save is not repeated: a run that was cut off left the backups as they were, and the next one finds what it wrote.
func (p *Provider) Save(ctx context.Context, id, snap string, b wire.Backup, said func(devices.Fetched)) (wire.Saved, error) {
	return order(ctx, p, wire.PhoneSave, wire.Phone{ID: id, Snapshot: snap, Backup: &b}, said, func(s wire.Saved) bool {
		return engine.CheckIDs(s.Snapshot) == nil && s.Files >= 0 && s.Size >= 0 && s.Size <= maxBytes && s.Unread >= 0
	})
}

func (p *Provider) Bring(ctx context.Context, id, snap string, b wire.Backup, said func(devices.Fetched)) error {
	_, err := order(ctx, p, wire.PhoneBring, wire.Phone{ID: id, Snapshot: snap, Backup: &b}, said, nothing)
	return err
}
