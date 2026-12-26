package helper

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

// areaName is the same for every run, so that they share what the engine remembers of the backups.
const areaName = "phone"

func (h *Helper) dial(ctx context.Context, address string) (net.Conn, error) {
	to, err := netip.ParseAddrPort(address)
	if err != nil {
		return nil, wire.ErrMessage
	}
	h.mu.Lock()
	t := h.tunnel
	h.mu.Unlock()
	if t == nil {
		return nil, wire.ErrAway
	}
	return t.Dial(ctx, to)
}

func (h *Helper) copies(ctx context.Context, e *entry, a wire.Phone, said func(devices.Fetched)) (any, error) {
	v, err := optional[devices.VolumeKeeper](h.o.Phone)
	if err != nil {
		return nil, err
	}
	if e.Order.Kind == wire.PhoneCopyEmpty {
		return v.EmptySnapshot(ctx, a.ID, a.Name, a.Peer)
	}
	if h.backups == nil {
		return nil, devices.ErrUnavailable
	}
	// One that still runs belongs to a main machine that has forgotten it.
	if err := h.endCopies(ctx, e, ""); err != nil {
		return nil, err
	}
	list, err := h.o.Phone.ListSnapshots(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(list, func(s devices.Snapshot) bool { return s.ID == a.Snapshot }) {
		return nil, devices.ErrNotFound
	}
	volume, b := v.SnapshotVolume(a.ID, a.Snapshot), a.Backup
	area := engine.Area{Name: areaName, Key: engine.NewSecret(b.Password), Hint: b.Hint, Reach: engine.Reach{
		URL:  "rest:http://" + netip.AddrPortFrom(wire.Main, wire.PortBackups).String() + "/" + b.Run + "/",
		Ends: []engine.End{{Host: wire.Main.String(), Port: wire.PortBackups}},
	}}
	far := func(p engine.Progress) { said(devices.Fetched{Bytes: max(p.Bytes, 0), Total: max(p.TotalBytes, 0)}) }
	if e.Order.Kind == wire.PhoneBring {
		return nil, h.backups.Restore(ctx, area, b.Snapshot, "", engine.Target{Volume: volume}, far)
	}
	s, err := h.backups.Backup(ctx, area, engine.Source{Volume: volume, At: b.At}, b.Tags, far)
	if err != nil && !errors.Is(err, engine.ErrPartly) {
		return nil, err
	}
	return wire.Saved{Snapshot: s.ID, Files: s.Files, Size: s.Size, Unread: s.Unread}, nil
}

// endCopies ends the runs on the backups that use a copy of the phone, or all of them, before the copy goes.
func (h *Helper) endCopies(ctx context.Context, self *entry, about string) error {
	h.mu.Lock()
	others := h.orders.running()
	h.mu.Unlock()
	for _, e := range others {
		if e == self || e.Order.Kind != wire.PhoneSave && e.Order.Kind != wire.PhoneBring || about != "" && e.copy != about {
			continue
		}
		e.stop()
		select {
		case <-e.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}
