package serverapps

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	// CodeStorage is an app whose bucket could not be made or given to it, CodeStorageAway one whose storage does not answer.
	CodeStorage     = "storage"
	CodeStorageAway = "storage-away"
)

// ErrStorage says that files of the app need a storage and none was chosen that can take them.
var ErrStorage = errors.New("serverapps: files of the app need a storage")

// inBuckets are the slots of a plan whose files go into a bucket.
func inBuckets(p spec.Plan) []spec.Storage {
	return slices.DeleteFunc(slices.Clone(p.Storage), func(s spec.Storage) bool { return !s.Use })
}

// given makes the buckets of a plan and answers what its services get. at has a storage for each slot the owner chose
// one for. A bucket that is there stays where it is.
func (m *Manager) given(ctx context.Context, p spec.Plan, at map[string]string) (map[string]string, error) {
	want := inBuckets(p)
	if len(want) == 0 {
		return nil, nil
	}
	if m.o.Storage == nil {
		return nil, ErrNotBuilt
	}
	chosen := map[string][]spec.Storage{}
	for _, s := range want {
		if id := at[s.Name]; id != "" {
			chosen[id] = append(chosen[id], s)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(chosen)) {
		if _, err := m.o.Storage.Give(ctx, p.App, chosen[id], id); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrStorage, err)
		}
	}
	v, err := m.o.Storage.Give(ctx, p.App, want, "")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrStorage, err)
	}
	return v.Given(), nil
}

// secretsGiven are the values that must not stand in a log of the app: those of every plan it may have run with.
func (m *Manager) secretsGiven(ctx context.Context, app string) ([]string, error) {
	row, err := found(m.o.Store.Q.ServerAppGet(ctx, app))
	if err != nil {
		return nil, err
	}
	r, err := m.record(ctx, row)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, k := range []*kept{r.runs, r.newest} {
		if k == nil || k == r.newest && k.ApprovedAt == 0 {
			continue
		}
		v, err := m.given(ctx, k.plan, nil)
		if errors.Is(err, ErrNotBuilt) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, name := range []string{"PopcanS3Key", "PopcanS3Secret"} {
			if v[name] != "" {
				out = append(out, v[name])
			}
		}
	}
	return out, nil
}

// placed writes where the owner wants the files of an app to go into its override, and answers the plan of that. The
// plan the owner looked at has to be the same in everything else.
func (m *Manager) placed(ctx context.Context, r record, chosen map[string]string, yes bool, by By) (hash string, changed bool, err error) {
	p, uses := r.newest.plan, map[string]bool{}
	for name, id := range chosen {
		i := slices.IndexFunc(p.Storage, func(s spec.Storage) bool { return s.Name == name })
		if i < 0 || id != "" && p.Storage[i].Browser {
			return "", false, ErrInvalid
		}
		if s := p.Storage[i]; s.Use != (id != "") {
			uses[name] = id != ""
		}
	}
	if len(uses) == 0 {
		return r.newest.Hash, false, nil
	}
	if needsYes(r, p) && !yes {
		return "", false, ErrYes
	}
	f, err := m.o.Files.Get(ctx, r.ID, r.newest.Tree)
	if err != nil {
		return "", false, err
	}
	over, err := compose.SetStorage([]byte(f.Override), uses)
	if err != nil {
		return "", false, ErrInvalid
	}
	f.Override = string(over)
	now, _, err := m.read(ctx, r.ID, f)
	if err != nil {
		return "", false, err
	}
	if now == nil {
		return "", false, ErrInvalid
	}
	if !slices.Equal(images(*now), images(p)) {
		return "", false, ErrChanged
	}
	out, err := m.putDraft(ctx, r.ID, f, by, r.newest.Tree)
	if err != nil {
		return "", false, err
	}
	if out.Plan == nil {
		return "", false, ErrInvalid
	}
	return out.Plan.Hash, true, nil
}

// lacksStorage says that a slot the app cannot do without has no bucket.
func lacksStorage(p spec.Plan) bool {
	return slices.ContainsFunc(p.Storage, func(s spec.Storage) bool { return s.Needed && !s.Use })
}

func (m *Manager) asksStorage(ctx context.Context, r record, p spec.Plan) *ServerAppStorage {
	out := &ServerAppStorage{Asks: []ServerAppStorageAsk{}, Offers: []objects.StorageOffer{}}
	for _, s := range p.Storage {
		if s.Browser {
			continue
		}
		lies := !r.isNew() && !slices.ContainsFunc(r.runs.plan.Storage, func(was spec.Storage) bool { return was.Name == s.Name && was.Use })
		out.Asks = append(out.Asks, ServerAppStorageAsk{Slot: s.Name, Ask: s.Ask, Needed: s.Needed, Folder: lies})
	}
	if len(out.Asks) == 0 || m.o.Storage == nil {
		return nil
	}
	if m.o.Storages == nil {
		return out
	}
	page, err := m.o.Storages.Page(ctx)
	if err != nil {
		m.warn(ctx, "the storages for an app were not read", r.ID, err)
		return out
	}
	out.Offers = offers(page.Storages)
	return out
}

func offers(cards []objects.StorageCard) []objects.StorageOffer {
	out := []objects.StorageOffer{}
	for _, c := range cards {
		o := objects.StorageOffer{ID: c.ID, Name: c.Name, Kind: c.Kind, Free: c.Free, Usual: c.Usual, Warning: c.Warning, Provider: c.Provider}
		switch {
		case c.State == objects.Away || c.State == objects.Refused || c.State == objects.Making:
			o.Why = "away"
		case c.State == objects.NoWrites:
			o.Why = "room"
		case c.Only != "" && c.Buckets > 0:
			o.Why = "one-bucket"
		case c.Can.Parts == objects.No:
			o.Why = "parts"
		}
		out = append(out, o)
	}
	slices.SortStableFunc(out, func(a, b objects.StorageOffer) int {
		rank := func(o objects.StorageOffer) int {
			switch {
			case o.Why != "":
				return 2
			case o.Usual:
				return 0
			}
			return 1
		}
		return cmp.Compare(rank(a), rank(b))
	})
	return out
}

func (m *Manager) bucketsOf(ctx context.Context, app string, p spec.Plan) []ServerAppBucket {
	if m.o.Buckets == nil {
		return nil
	}
	cards, err := m.o.Buckets.Cards(ctx)
	if err != nil {
		m.warn(ctx, "the buckets of an app were not read", app, err)
		return nil
	}
	var out []ServerAppBucket
	for _, c := range cards {
		if c.App != app || c.Gone != 0 {
			continue
		}
		b := ServerAppBucket{Ask: c.For, Bucket: c.Name, Storage: c.Storage, StorageName: c.StorageName, Kind: c.Kind, Bytes: c.Bytes, Measured: c.Measured, Warning: c.Warning}
		if i := slices.IndexFunc(p.Storage, func(s spec.Storage) bool { return s.Ask == c.For }); i >= 0 {
			b.Slot = p.Storage[i].Name
		}
		out = append(out, b)
	}
	return out
}

// endBuckets takes the key of an app that is gone, and with files its buckets too. It can be repeated.
func (w *work) endBuckets(ctx context.Context, files bool) error {
	if w.m.o.Storage == nil {
		return nil
	}
	if err := w.m.o.Storage.End(ctx, w.app, files); err != nil && !errors.Is(err, objects.ErrNotFound) {
		return fmt.Errorf("%w: %w", ErrStorage, err)
	}
	return nil
}

// storageAway says that a storage did not answer, or not clearly, so that the same may work later.
func storageAway(err error) bool {
	return errors.Is(err, objects.ErrAway) || errors.Is(err, objects.ErrUnclear) || errors.Is(err, objects.ErrSlow)
}
