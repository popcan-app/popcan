package helper

import (
	"context"
	"errors"
	"net/netip"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

// Wishes are files root reads. Only these exist, and each has one exact form.
const (
	wishApps      = "apps"
	wishAddresses = "addresses"
	wishImage     = "image"
	wishRole      = "role"
	wishSystem    = "system"
	wishDisks     = "disks"
)

type settingsKey struct{}

func withSettings(ctx context.Context, s wire.PhoneSettings) context.Context {
	return context.WithValue(ctx, settingsKey{}, s)
}

// Settings are those of the order or question a call of the provider belongs to.
func Settings(ctx context.Context) wire.PhoneSettings {
	s, _ := ctx.Value(settingsKey{}).(wire.PhoneSettings)
	return s
}

func optional[T any](p devices.Provider) (T, error) {
	v, ok := p.(T)
	if !ok {
		return v, devices.ErrUnavailable
	}
	return v, nil
}

func (h *Helper) do(ctx context.Context, e *entry, args any) (v any, err error) {
	defer func() {
		if p := recover(); p != nil {
			h.o.Log.Error("an order broke", "order", e.Order.ID, "kind", e.Order.Kind)
			v, err = nil, devices.ErrUnavailable
		}
	}()
	switch a := args.(type) {
	case wire.Phone:
		return h.phone(ctx, e, a)
	case wire.App:
		return h.app(ctx, e, a)
	case wire.Addresses:
		return nil, h.look(a)
	case wire.Wants:
		return nil, Wish(h.o.Wishes, a)
	case wire.Update:
		return nil, files(h.o.Wishes).put(wishImage, []byte(a.Digest+"\n"))
	case wire.SystemWish:
		return nil, WishSystem(h.o.Wishes, a)
	case wire.DiskWish:
		return nil, WishDisks(h.o.Wishes, a)
	case wire.Leave:
		return nil, h.leave(ctx, e, a.Data)
	}
	if h.o.Main != nil {
		return h.main(ctx, e, args)
	}
	switch args.(type) {
	case wire.MainGrounds, wire.MainFetches, wire.MainDrops, wire.MainBegins, wire.MainClears:
		return nil, errors.ErrUnsupported
	}
	return nil, wire.ErrMessage
}

func (h *Helper) said(e *entry, f devices.Fetched) {
	h.mu.Lock()
	defer h.mu.Unlock()
	e.said(f)
}

func (h *Helper) phone(ctx context.Context, e *entry, a wire.Phone) (any, error) {
	p := h.o.Phone
	said := func(f devices.Fetched) { h.said(e, f) }
	switch e.Order.Kind {
	case wire.PhoneCreate:
		return p.Create(ctx, *a.Spec)
	case wire.PhoneStart:
		if a.Trial > 0 {
			return nil, h.phoneTrial(ctx, a)
		}
		return nil, p.Start(ctx, a.ID)
	case wire.PhoneConfirm:
		return nil, h.phoneConfirm(ctx, a)
	case wire.PhoneCarry, wire.PhoneCarryEnd:
		return nil, h.carryPhone(ctx, e, a)
	case wire.PhoneWhole, wire.PhoneCarryDrop, wire.PhoneUsed:
		return nil, h.copied(ctx, e, a)
	case wire.PhoneStop:
		return nil, p.Stop(ctx, a.ID)
	case wire.PhoneCopyEmpty, wire.PhoneSave, wire.PhoneBring:
		return h.copies(ctx, e, a, said)
	case wire.PhoneDelete:
		if err := h.endCopies(ctx, e, ""); err != nil {
			return nil, err
		}
		return nil, p.Delete(ctx, a.ID)
	case wire.PhoneResources:
		return nil, p.Update(ctx, a.ID, *a.Resources)
	case wire.PhoneCopy:
		return p.CreateSnapshot(ctx, a.ID, a.Name, a.Peer)
	case wire.PhoneCopyRemove:
		if err := h.endCopies(ctx, e, a.Snapshot); err != nil {
			return nil, err
		}
		return nil, p.DeleteSnapshot(ctx, a.ID, a.Snapshot)
	case wire.PhoneRestore:
		return nil, p.RestoreSnapshot(ctx, a.ID, a.Snapshot)
	case wire.PhoneFit:
		f, ok := devices.As[devices.DataFitter](p)
		if !ok {
			return nil, errors.ErrUnsupported
		}
		r, err := f.FitData(ctx, a.ID, *a.Fit)
		if err != nil && r.Error != "" {
			// The report has the word for it, which no refusal has.
			err = nil
		}
		return r, err
	case wire.PhoneFetch:
		f, err := optional[devices.ImageFetcher](p)
		if err != nil {
			return nil, err
		}
		return nil, f.FetchImage(ctx, said)
	case wire.PhonePull, wire.PhoneImage:
		u, err := optional[devices.ImageUpdater](p)
		if err != nil {
			return nil, err
		}
		if e.Order.Kind == wire.PhonePull {
			return u.PullImage(ctx, a.ID, said)
		}
		return u.UpdateImage(ctx, a.ID, a.Image)
	case wire.PhoneImageRemove:
		r, err := optional[devices.ImageRemover](p)
		if err != nil {
			return nil, err
		}
		return nil, r.RemoveImage(ctx, a.Image)
	case wire.PhoneSidecarPull, wire.PhoneSidecar:
		u, err := optional[devices.SidecarUpdater](p)
		if err != nil {
			return nil, err
		}
		if e.Order.Kind == wire.PhoneSidecarPull {
			return nil, u.PullSidecar(ctx)
		}
		return u.UpdateSidecar(ctx, a.ID)
	case wire.PhoneToken:
		w, err := optional[devices.TokenWriter](p)
		if err != nil {
			return nil, err
		}
		return nil, w.WriteToken(ctx, a.ID, a.Token)
	}
	return nil, wire.ErrMessage
}

type egressAddr interface {
	EgressAddr(ctx context.Context) (netip.Addr, error)
}

// Ask answers a question about the phone or the apps. It changes nothing.
func (h *Helper) Ask(ctx context.Context, q wire.Question) (v any, err error) {
	defer func() {
		if p := recover(); p != nil {
			h.o.Log.Error("a question broke", "kind", q.Kind)
			v, err = nil, devices.ErrUnavailable
		}
	}()
	if q.Protocol != wire.Protocol {
		return nil, wire.ErrProtocol
	}
	if q.Kind == wire.AskApps || q.Kind == wire.AskAppLogs || q.Kind == wire.AskAppPlan || q.Kind == wire.AskAppFiles {
		return h.askApps(ctx, q)
	}
	ctx = withSettings(ctx, q.Phone.Settings)
	p, id := h.o.Phone, q.Phone.ID
	switch q.Kind {
	case wire.AskPhone:
		return p.Get(ctx, id)
	case wire.AskPhones:
		return p.List(ctx)
	case wire.AskData:
		return p.DataID(ctx, id)
	case wire.AskMark:
		m, ok := devices.As[devices.CopyMarker](p)
		if !ok {
			return devices.Mark{}, nil
		}
		return m.Mark(ctx, id)
	case wire.AskCopies:
		return p.ListSnapshots(ctx, id)
	case wire.AskHasImage:
		f, err := optional[devices.ImageFetcher](p)
		if err != nil {
			return nil, err
		}
		return f.HasImage(ctx)
	case wire.AskStale:
		r, err := optional[devices.StaleReader](p)
		if err != nil {
			return nil, err
		}
		return r.Stale(ctx, id)
	case wire.AskFault:
		r, err := optional[devices.FaultReader](p)
		if err != nil {
			return nil, err
		}
		return r.Fault(ctx, id)
	case wire.AskSize:
		r, err := optional[devices.StorageReader](p)
		if err != nil {
			return nil, err
		}
		return r.DataUsage(ctx, id)
	case wire.AskDisk:
		r, err := optional[devices.DiskReader](p)
		if err != nil {
			return nil, err
		}
		return r.DiskUsage(ctx, q.Phone.Keep)
	case wire.AskEgress:
		r, err := optional[egressAddr](p)
		if err != nil {
			return nil, err
		}
		return r.EgressAddr(ctx)
	}
	return nil, wire.ErrMessage
}

func (h *Helper) look(a wire.Addresses) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	next := h.bond
	next.Last = link.Before(next.Last, wire.Addresses{UDP: next.Joined.UDP, Panel: next.Joined.Panel})
	next.Former = link.Remember(next.Former, next.Last)
	next.Joined.UDP, next.Joined.Panel = a.UDP, a.Panel
	if err := h.files.write(bondFile, next); err != nil {
		return err
	}
	h.bond = next
	if h.tunnel == nil {
		return nil
	}
	return h.tunnel.Look(a)
}

// Wish writes what root shall do for server apps into dir. The server writes it for its own machine.
func Wish(dir string, w wire.Wants) error {
	apps := "off\n"
	if w.Apps {
		apps = "on\n"
	}
	var addresses strings.Builder
	for _, a := range w.Public {
		addresses.WriteString(a.Unmap().String() + "\n")
	}
	f := files(dir)
	if err := f.put(wishAddresses, []byte(addresses.String())); err != nil {
		return err
	}
	return f.put(wishApps, []byte(apps))
}

// WishSystem asks root to look for updates of the machine, to install them or to restart it.
func WishSystem(dir string, w wire.SystemWish) error {
	if err := w.Check(); err != nil {
		return err
	}
	return files(dir).put(wishSystem, []byte(string(w.Do)+" "+strconv.FormatInt(w.Number, 10)+"\n"))
}

// WishDisks gives root an order about a disk.
func WishDisks(dir string, w wire.DiskWish) error {
	if err := w.Check(); err != nil {
		return err
	}
	return files(dir).put(wishDisks, []byte(w.Line()+"\n"))
}

// leave stops what runs here for the main machine and with data removes it. The bond ends later, in Serve.
func (h *Helper) leave(ctx context.Context, self *entry, data bool) error {
	h.mu.Lock()
	others, phone := h.orders.running(), h.placed.Phone
	h.mu.Unlock()
	for _, e := range others {
		if e == self {
			continue
		}
		e.stop()
		select {
		case <-e.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := h.endApps(ctx, data); err != nil {
		return err
	}
	if err := emptied(ctx, h.o.Phone, phone, data); err != nil || !data || h.o.Main == nil {
		return err
	}
	side := h.o.Main.Side()
	if side == nil {
		return nil
	}
	h.mu.Lock()
	main := h.bond.Joined.Term.Machine()
	h.mu.Unlock()
	if side.Keeps && (side.After == "" || side.After != main) {
		h.o.Log.Warn("the database of the time as the main machine stays, since the one that removes this machine did not get it from here")
		return nil
	}
	h.o.Log.Warn("the database and the key of the time as the main machine are deleted; backups and what lies in replaced/ stay")
	return h.o.Main.Clear(ctx)
}

// emptied stops every phone here and with data removes it and its copies. phone is the one the last order named.
func emptied(ctx context.Context, p devices.Provider, phone string, data bool) error {
	list, err := p.List(ctx)
	if err != nil {
		return err
	}
	for _, d := range list {
		if err := p.Stop(ctx, d.ID); err != nil && !errors.Is(err, devices.ErrNotFound) {
			return err
		}
		if !data {
			continue
		}
		copies, err := p.ListSnapshots(ctx, d.ID)
		if err != nil && !errors.Is(err, devices.ErrNotFound) {
			return err
		}
		for _, c := range copies {
			if err := p.DeleteSnapshot(ctx, d.ID, c.ID); err != nil && !errors.Is(err, devices.ErrNotFound) {
				return err
			}
		}
		if err := p.Delete(ctx, d.ID); err != nil && !errors.Is(err, devices.ErrNotFound) {
			return err
		}
	}
	// A deletion that was cut off leaves data without a phone, which no list has.
	if data && phone != "" {
		if err := p.Delete(ctx, phone); err != nil && !errors.Is(err, devices.ErrNotFound) {
			return err
		}
	}
	return nil
}
