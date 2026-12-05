package devicesync

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/contacts"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	FeatureContacts   = "contacts"
	FeatureVisibility = "contactsVisibility"
	EventChanged      = "contacts.changed"

	Batch       = deviceapi.MaxContactsBatch
	BatchBytes  = 4 << 20
	DefaultTick = 5 * time.Minute
	maxRounds   = 2*contacts.MaxContacts/Batch + 4
	maxApps     = 2000
)

var ErrNoDevice = errors.New("devicesync: device is not connected or has no contacts sync")

type Fleet interface {
	List(ctx context.Context) ([]fleet.Device, error)
	Do(ctx context.Context, id string, f func(*deviceapi.Client) error) error
	Subscribe(ctx context.Context, id string) (<-chan deviceapi.Event, func(), error)
}

type Options struct {
	Contacts *contacts.Service
	Fleet    Fleet
	Log      *slog.Logger
	Every    time.Duration
}

type Engine struct {
	c     *contacts.Service
	fl    Fleet
	log   *slog.Logger
	every time.Duration
	kick  chan struct{}
	runMu sync.Mutex

	mu      sync.Mutex
	watched map[string]bool
	limits  map[string]int
}

func New(o Options) *Engine {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Every <= 0 {
		o.Every = DefaultTick
	}
	return &Engine{c: o.Contacts, fl: o.Fleet, log: o.Log, every: o.Every, kick: make(chan struct{}, 1), watched: map[string]bool{}, limits: map[string]int{}}
}

func (e *Engine) Kick() {
	select {
	case e.kick <- struct{}{}:
	default:
	}
}

func (e *Engine) Run(ctx context.Context) {
	t := time.NewTicker(e.every)
	defer t.Stop()
	for {
		e.Watch(ctx)
		_, _ = e.SyncNow(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-e.kick:
		}
	}
}

func eligible(d fleet.Device) bool {
	return d.Connected && d.State == devices.Running && slices.Contains(d.Features, FeatureContacts)
}

func (e *Engine) Watch(ctx context.Context) {
	list, err := e.fl.List(ctx)
	if err != nil {
		return
	}
	for _, d := range list {
		if !eligible(d) {
			continue
		}
		e.mu.Lock()
		if e.watched[d.ID] {
			e.mu.Unlock()
			continue
		}
		e.watched[d.ID] = true
		e.mu.Unlock()
		ch, stop, err := e.fl.Subscribe(ctx, d.ID)
		if err != nil {
			e.unwatch(d.ID)
			continue
		}
		go e.listen(ctx, d.ID, ch, stop)
	}
}

func (e *Engine) unwatch(id string) {
	e.mu.Lock()
	delete(e.watched, id)
	e.mu.Unlock()
}

func (e *Engine) listen(ctx context.Context, id string, ch <-chan deviceapi.Event, stop func()) {
	defer e.unwatch(id)
	defer stop()
	defer func() { _ = recover() }()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if ev.Name == EventChanged {
				e.c.MarkDirty(ctx, id)
				e.Kick()
			}
		}
	}
}

func (e *Engine) limit(id string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	if n, ok := e.limits[id]; ok {
		return n
	}
	return Batch
}

func (e *Engine) shrink(id string, err error) {
	if !errors.Is(err, deviceapi.ErrTooLarge) {
		return
	}
	e.mu.Lock()
	n := Batch
	if v, ok := e.limits[id]; ok {
		n = v
	}
	e.limits[id] = max(n/10, 1)
	e.mu.Unlock()
}

func code(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, deviceapi.ErrTooLarge):
		return "too_large"
	case errors.Is(err, deviceapi.ErrProtocol):
		return "protocol"
	case errors.Is(err, fleet.ErrNotRunning):
		return "not_running"
	}
	if c := deviceapi.Code(err); c != "" {
		return c
	}
	return "failed"
}

func add(a *contacts.ContactSyncResult, b contacts.ContactSyncResult) {
	a.Added += b.Added
	a.Updated += b.Updated
	a.Removed += b.Removed
	a.Kept += b.Kept
	a.Pushed += b.Pushed
}

func (e *Engine) SyncNow(ctx context.Context) (contacts.ContactSyncResult, error) {
	e.runMu.Lock()
	defer e.runMu.Unlock()
	list, err := e.fl.List(ctx)
	if err != nil {
		return contacts.ContactSyncResult{}, err
	}
	slices.SortFunc(list, func(a, b fleet.Device) int { return strings.Compare(a.ID, b.ID) })
	var res contacts.ContactSyncResult
	var active []fleet.Device
	failed := map[string]error{}
	seen := map[string]int64{}
	for _, d := range list {
		if !eligible(d) {
			continue
		}
		st, err := e.c.DeviceState(ctx, d.ID)
		if err != nil || !st.Enabled {
			continue
		}
		active = append(active, d)
		seen[d.ID] = st.DirtyAt
		res.Devices++
		r, err := e.pull(ctx, d, st)
		add(&res, r)
		if err != nil {
			failed[d.ID] = err
		}
	}
	for _, d := range active {
		if failed[d.ID] == nil {
			n, err := e.push(ctx, d)
			res.Pushed += n
			failed[d.ID] = err
		}
		err := failed[d.ID]
		e.shrink(d.ID, err)
		if err != nil {
			e.log.Warn("contacts sync failed", "device", d.ID, "error", code(err))
		}
		e.c.FinishSync(ctx, d.ID, code(err), seen[d.ID])
	}
	return res, nil
}

func (e *Engine) pull(ctx context.Context, d fleet.Device, st contacts.DeviceState) (contacts.ContactSyncResult, error) {
	var res contacts.ContactSyncResult
	groups := slices.Contains(d.Features, FeatureVisibility)
	lim := e.limit(d.ID)
	err := e.fl.Do(ctx, d.ID, func(cl *deviceapi.Client) error {
		if !st.Listed {
			if err := e.reconcile(ctx, cl, d.ID, lim); err != nil {
				return err
			}
		}
		if err := e.pullRounds(ctx, cl, d.ID, lim, groups, &res); err != nil {
			return err
		}
		if st.Listed {
			return e.relistIfWiped(ctx, cl, d.ID, lim)
		}
		return nil
	})
	return res, err
}

func (e *Engine) pullRounds(ctx context.Context, cl *deviceapi.Client, device string, lim int, groups bool, res *contacts.ContactSyncResult) error {
	for range maxRounds {
		r, err := cl.ContactsPull(ctx, lim)
		if err != nil {
			return err
		}
		changes := make([]contacts.DeviceChange, 0, len(r.Changes))
		for _, ch := range r.Changes {
			changes = append(changes, changeOf(ch, groups))
		}
		acks, got, err := e.c.ApplyPulled(ctx, device, changes)
		if err != nil {
			return err
		}
		add(res, got)
		if err := ack(ctx, cl, acks); err != nil {
			return err
		}
		if err := e.dropUnknown(ctx, cl, device, acks); err != nil {
			return err
		}
		if !r.More || len(r.Changes) == 0 {
			return nil
		}
	}
	return nil
}

func (e *Engine) dropUnknown(ctx context.Context, cl *deviceapi.Client, device string, acks []contacts.DeviceAck) error {
	var del []deviceapi.Contact
	for _, a := range acks {
		if a.Delete && deviceapi.ValidContactID(a.ID) {
			del = append(del, deviceapi.Contact{ID: a.ID, Deleted: true})
		}
	}
	for chunk := range slices.Chunk(del, Batch) {
		done, err := e.send(ctx, cl, chunk, nil)
		if err != nil {
			return err
		}
		if err := e.c.RecordPushed(ctx, device, done); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) relistIfWiped(ctx context.Context, cl *deviceapi.Client, device string, lim int) error {
	r, err := cl.ContactsList(ctx, 0, 1)
	if err != nil {
		return err
	}
	n, err := e.c.SyncedCount(ctx, device)
	if err != nil || r.Total >= n {
		return err
	}
	return e.reconcile(ctx, cl, device, lim)
}

func ack(ctx context.Context, cl *deviceapi.Client, acks []contacts.DeviceAck) error {
	for chunk := range slices.Chunk(acks, Batch) {
		items := make([]deviceapi.ContactAck, 0, len(chunk))
		for _, a := range chunk {
			items = append(items, deviceapi.ContactAck{LocalID: deviceapi.Ref(a.LocalID), LocalVersion: deviceapi.Ref(a.LocalVersion), ID: a.ID, Version: a.Version})
		}
		if _, err := cl.ContactsAck(ctx, items); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) reconcile(ctx context.Context, cl *deviceapi.Client, device string, lim int) error {
	var entries []contacts.DeviceEntry
	offset := 0
	for range maxRounds {
		r, err := cl.ContactsList(ctx, offset, lim)
		if err != nil {
			return err
		}
		for _, c := range r.Contacts {
			entries = append(entries, contacts.DeviceEntry{LocalID: string(c.LocalID), ID: c.ID, Version: c.Version})
		}
		offset += len(r.Contacts)
		if len(r.Contacts) == 0 || offset >= r.Total || len(entries) >= 2*contacts.MaxContacts {
			break
		}
	}
	gone, err := e.c.Reconcile(ctx, device, entries)
	if err != nil {
		return err
	}
	for chunk := range slices.Chunk(gone, Batch) {
		del := make([]deviceapi.Contact, 0, len(chunk))
		for _, id := range chunk {
			if deviceapi.ValidContactID(id) {
				del = append(del, deviceapi.Contact{ID: id, Deleted: true})
			}
		}
		if len(del) == 0 {
			continue
		}
		if _, err := cl.ContactsPush(ctx, del); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) push(ctx context.Context, d fleet.Device) (int, error) {
	groups := slices.Contains(d.Features, FeatureVisibility)
	total := 0
	err := e.fl.Do(ctx, d.ID, func(cl *deviceapi.Client) error {
		for range maxRounds {
			items, gone, err := e.c.Outgoing(ctx, d.ID, Batch)
			if err != nil {
				return err
			}
			if len(items) == 0 && len(gone) == 0 {
				return nil
			}
			batch, versions := build(items, gone, groups)
			if len(batch) == 0 {
				return nil
			}
			done, err := e.send(ctx, cl, batch, versions)
			if err != nil {
				return err
			}
			if err := e.c.RecordPushed(ctx, d.ID, done); err != nil {
				return err
			}
			total += len(done)
			if len(done) == 0 {
				return nil
			}
		}
		return nil
	})
	return total, err
}

func build(items []contacts.ContactItem, gone []string, groups bool) ([]deviceapi.Contact, map[string]int64) {
	batch := make([]deviceapi.Contact, 0, min(len(items)+len(gone), Batch))
	versions := map[string]int64{}
	size := 0
	for _, id := range gone {
		if len(batch) == Batch {
			break
		}
		if deviceapi.ValidContactID(id) {
			batch = append(batch, deviceapi.Contact{ID: id, Deleted: true})
			size += len(id) + 32
		}
	}
	for _, it := range items {
		if len(batch) == Batch {
			break
		}
		c := ToDevice(it, groups)
		b, _ := json.Marshal(c)
		if size+len(b) > BatchBytes && len(batch) > 0 {
			break
		}
		size += len(b)
		batch = append(batch, c)
		versions[it.ID] = it.Version
	}
	return batch, versions
}

func (e *Engine) send(ctx context.Context, cl *deviceapi.Client, batch []deviceapi.Contact, versions map[string]int64) ([]contacts.Pushed, error) {
	r, err := cl.ContactsPush(ctx, batch)
	if errors.Is(err, deviceapi.ErrInvalid) && len(batch) > 1 {
		var out []contacts.Pushed
		for _, c := range batch {
			got, err := e.send(ctx, cl, []deviceapi.Contact{c}, versions)
			if err != nil && !errors.Is(err, deviceapi.ErrInvalid) {
				return out, err
			}
			out = append(out, got...)
		}
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	sent := map[string]bool{}
	for _, c := range batch {
		sent[c.ID] = true
	}
	out := make([]contacts.Pushed, 0, len(r.Items))
	for _, it := range r.Items {
		if !sent[it.ID] {
			continue
		}
		delete(sent, it.ID)
		v, upserted := versions[it.ID]
		switch {
		case it.Deleted:
			out = append(out, contacts.Pushed{ID: it.ID, Deleted: true})
		case upserted:
			out = append(out, contacts.Pushed{ID: it.ID, LocalID: string(it.LocalID), Version: v})
		}
	}
	return out, nil
}

func (e *Engine) find(ctx context.Context, id string) (fleet.Device, error) {
	list, err := e.fl.List(ctx)
	if err != nil {
		return fleet.Device{}, err
	}
	for _, d := range list {
		if d.ID == id && eligible(d) {
			return d, nil
		}
	}
	return fleet.Device{}, ErrNoDevice
}

func (e *Engine) PushOne(ctx context.Context, device, id string) error {
	d, err := e.find(ctx, device)
	if err != nil {
		return err
	}
	it, err := e.c.Get(ctx, id)
	if err != nil {
		return err
	}
	batch, versions := build([]contacts.ContactItem{it}, nil, slices.Contains(d.Features, FeatureVisibility))
	return e.fl.Do(ctx, d.ID, func(cl *deviceapi.Client) error {
		done, err := e.send(ctx, cl, batch, versions)
		if err != nil {
			return err
		}
		return e.c.RecordPushed(ctx, d.ID, done)
	})
}

func (e *Engine) Devices(ctx context.Context) ([]contacts.ContactSyncDevice, error) {
	list, err := e.fl.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]contacts.ContactSyncDevice, 0, len(list))
	for _, d := range list {
		out = append(out, contacts.ContactSyncDevice{
			ID: d.ID, Name: d.Name, Kind: string(d.Kind), Connected: d.Connected && d.State == devices.Running,
			Supported: slices.Contains(d.Features, FeatureContacts), Visibility: slices.Contains(d.Features, FeatureVisibility),
		})
	}
	return out, nil
}

func (e *Engine) visibilityDevice(ctx context.Context, device string) (fleet.Device, error) {
	list, err := e.fl.List(ctx)
	if err != nil {
		return fleet.Device{}, err
	}
	for _, d := range list {
		if d.ID == device && d.Connected && slices.Contains(d.Features, FeatureVisibility) {
			return d, nil
		}
	}
	return fleet.Device{}, ErrNoDevice
}

func access(v deviceapi.ContactsVisibility) contacts.ContactAppAccess {
	a := contacts.ContactAppAccess{Package: v.Package, Label: v.Package, Mode: v.Mode, Contacts: v.Contacts, Groups: v.Groups, Installed: v.Installed, Visible: v.Visible}
	if a.Contacts == nil {
		a.Contacts = []string{}
	}
	if a.Groups == nil {
		a.Groups = []string{}
	}
	if a.Mode != "none" && a.Mode != "some" {
		a.Mode = "all"
	}
	return a
}

func (e *Engine) Apps(ctx context.Context, device string) (contacts.ContactDeviceApps, error) {
	out := contacts.ContactDeviceApps{Device: device, Apps: []contacts.ContactAppAccess{}}
	d, err := e.visibilityDevice(ctx, device)
	if errors.Is(err, ErrNoDevice) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Supported = true
	err = e.fl.Do(ctx, d.ID, func(cl *deviceapi.Client) error {
		apps, err := cl.Apps(ctx, false)
		if err != nil {
			return err
		}
		vis, err := cl.ContactsVisibilityList(ctx)
		if err != nil {
			return err
		}
		out.Ready = vis.Ready
		byPkg := map[string]int{}
		for _, a := range apps {
			if a.System || !deviceapi.ValidPackage(a.Package) || len(out.Apps) >= maxApps {
				continue
			}
			if _, dup := byPkg[a.Package]; dup {
				continue
			}
			label := textcap.Line(a.Label, 200)
			if label == "" {
				label = a.Package
			}
			byPkg[a.Package] = len(out.Apps)
			out.Apps = append(out.Apps, contacts.ContactAppAccess{Package: a.Package, Label: label, Mode: "all", Contacts: []string{}, Groups: []string{}, Installed: true})
		}
		for _, v := range vis.Apps {
			if v.Package == "" {
				continue
			}
			a := access(v)
			if i, ok := byPkg[v.Package]; ok {
				a.Label, a.Installed = out.Apps[i].Label, true
				out.Apps[i] = a
				continue
			}
			if len(out.Apps) < maxApps {
				byPkg[v.Package] = len(out.Apps)
				out.Apps = append(out.Apps, a)
			}
		}
		return nil
	})
	slices.SortFunc(out.Apps, func(a, b contacts.ContactAppAccess) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)), strings.Compare(a.Package, b.Package))
	})
	return out, err
}

func (e *Engine) SetVisibility(ctx context.Context, device, pkg string, in contacts.ContactVisibilityInput) (contacts.ContactAppAccess, error) {
	if !deviceapi.ValidPackage(pkg) {
		return contacts.ContactAppAccess{}, contacts.ErrInvalid
	}
	d, err := e.visibilityDevice(ctx, device)
	if err != nil {
		return contacts.ContactAppAccess{}, err
	}
	var out contacts.ContactAppAccess
	err = e.fl.Do(ctx, d.ID, func(cl *deviceapi.Client) error {
		v, err := cl.ContactsVisibilitySet(ctx, deviceapi.ContactsVisibility{Package: pkg, Mode: in.Mode, Contacts: in.Contacts, Groups: in.Groups})
		if errors.Is(err, deviceapi.ErrInvalid) {
			return contacts.ErrInvalid
		}
		if err != nil {
			return err
		}
		if v.Package == "" {
			v.Package = pkg
		}
		if v.Mode == "" {
			v.Mode = in.Mode
		}
		out = access(v)
		return nil
	})
	return out, err
}
