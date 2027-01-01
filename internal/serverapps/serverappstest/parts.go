package serverappstest

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strconv"
	"sync"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// Copier keeps the copies in memory and their data where the runtime of the app keeps its backups. The zero value works.
type Copier struct {
	// Trying goes on in a trial after the copy came back.
	Trying func(ctx context.Context) error
	// Turn is waited for before a copy that stops its app begins.
	Turn func(ctx context.Context) error
	// Saving is waited for before any copy.
	Saving func(ctx context.Context) error

	// Room is what Free answers.
	Room int64

	mu            sync.Mutex
	kept          map[string][]kept
	plans         map[string]serverapps.ServerAppCopyPlan
	fail          error
	cold          error
	bring, forget error
	trouble       string
	due           bool
	tried         []error
	saves         []serverapps.CopyOrder
}

type kept struct {
	serverapps.ServerAppCopy
	snapshot string
}

var (
	_ serverapps.Copier       = (*Copier)(nil)
	_ serverapps.Trier        = (*Copier)(nil)
	_ serverapps.SharedCopier = (*Copier)(nil)
)

// Fail makes Save and Bring fail until it is told nil.
func (c *Copier) Fail(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fail = err
}

// FailCold makes only a copy of an app that stands still fail.
func (c *Copier) FailCold(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cold = err
}

// FailBring makes only what puts a copy back fail.
func (c *Copier) FailBring(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.bring = err
}

func (c *Copier) FailForget(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.forget = err
}

// Trouble is what List says is in the way of a copy.
func (c *Copier) Trouble(problem string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.trouble = problem
}

// Due makes a trial of the newest copy due, once.
func (c *Copier) Due() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.due = true
}

func (c *Copier) Trial(_ context.Context, app string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if all := c.kept[app]; c.due && len(all) > 0 {
		return all[len(all)-1].ID
	}
	return ""
}

func (c *Copier) Try(ctx context.Context, rt run.Runtime, app string, placement int64, job, id string) error {
	err := c.Bring(ctx, rt, app, placement, job, id, func(devices.Fetched) {})
	if c.Trying != nil {
		return c.Trying(ctx)
	}
	return err
}

func (c *Copier) Tried(_ context.Context, _, _ string, err error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.due, c.tried = false, append(c.tried, err)
	return nil
}

func (c *Copier) LastTrial(context.Context, string) serverapps.CopyTrial {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case len(c.tried) == 0:
		return serverapps.TrialNone
	case c.tried[len(c.tried)-1] == nil:
		return serverapps.TrialWorks
	}
	return serverapps.TrialFails
}

// Trials is how each trial ended.
func (c *Copier) Trials() []error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.tried)
}

// Saves are all copies that were asked for, warm ones too.
func (c *Copier) Saves() []serverapps.CopyOrder {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.saves)
}

func (c *Copier) Save(ctx context.Context, rt run.Runtime, o serverapps.CopyOrder, said func(devices.Fetched)) (serverapps.ServerAppCopy, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.saves = append(c.saves, o)
	if c.fail != nil {
		return serverapps.ServerAppCopy{}, c.fail
	}
	if hold := c.Saving; hold != nil {
		c.mu.Unlock()
		err := hold(ctx)
		c.mu.Lock()
		if err != nil {
			return serverapps.ServerAppCopy{}, err
		}
	}
	if hold := c.Turn; o.Begins != nil {
		c.mu.Unlock()
		err := error(nil)
		if hold != nil {
			err = hold(ctx)
		}
		if err == nil {
			err = o.Begins(ctx)
		}
		c.mu.Lock()
		if err != nil {
			return serverapps.ServerAppCopy{}, err
		}
	}
	if c.cold != nil && o.Mode == serverapps.CopyCold {
		return serverapps.ServerAppCopy{}, c.cold
	}
	for _, k := range c.kept[o.App] {
		if k.ID == o.ID && o.ID != "" {
			return k.ServerAppCopy, nil
		}
	}
	f, err := run.CopiesOf(rt)
	if err != nil {
		return serverapps.ServerAppCopy{}, err
	}
	s, err := f.Save(ctx, o.App, o.Placement, run.Vault{}, said)
	if err != nil || o.Mode == serverapps.CopyWarm {
		return serverapps.ServerAppCopy{}, err
	}
	k := kept{serverapps.ServerAppCopy{
		ID: o.ID, Created: int64(len(c.saves)), Trigger: o.Trigger, Status: "done", Size: s.Size, Plan: o.Plan, Images: slices.Clone(o.Images), Tree: o.Tree, Places: []string{"here"},
	}, s.Snapshot}
	if o.Days > 0 {
		k.Until = k.Created + int64(o.Days)*24*3600
	}
	if c.kept == nil {
		c.kept = map[string][]kept{}
	}
	c.kept[o.App] = append(c.kept[o.App], k)
	return k.ServerAppCopy, nil
}

func (c *Copier) Bring(ctx context.Context, rt run.Runtime, app string, placement int64, job, id string, said func(devices.Fetched)) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := cmp.Or(c.fail, c.bring); err != nil {
		return err
	}
	i := slices.IndexFunc(c.kept[app], func(k kept) bool { return k.ID == id })
	if i < 0 {
		return serverapps.ErrNotFound
	}
	f, err := run.CopiesOf(rt)
	if err != nil {
		return err
	}
	return f.Bring(ctx, app, placement, job, run.Vault{Snapshot: c.kept[app][i].snapshot}, said)
}

func (c *Copier) RoomFor(context.Context, string) int64 { return c.Room }

func (c *Copier) Shared(context.Context) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.DeleteFunc(slices.Collect(maps.Keys(c.kept)), func(name string) bool { _, ok := spec.SharedIn(name); return !ok }), nil
}

func (c *Copier) List(_ context.Context, app string) (serverapps.ServerAppCopies, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := serverapps.ServerAppCopies{Copies: []serverapps.ServerAppCopy{}, Plan: serverapps.ServerAppCopyPlan{Preset: "light", Places: []string{}}, Problem: c.trouble}
	if p, ok := c.plans[app]; ok {
		out.Plan = p
	}
	for _, k := range slices.Backward(c.kept[app]) {
		out.Copies = append(out.Copies, k.ServerAppCopy)
	}
	return out, nil
}

func (c *Copier) SetPlan(_ context.Context, app string, in serverapps.ServerAppCopyPlan) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.plans == nil {
		c.plans = map[string]serverapps.ServerAppCopyPlan{}
	}
	c.plans[app] = in
	return nil
}

func (c *Copier) Delete(_ context.Context, app, id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	was := len(c.kept[app])
	if c.kept[app] == nil {
		return serverapps.ErrNotFound
	}
	if c.kept[app] = slices.DeleteFunc(c.kept[app], func(k kept) bool { return k.ID == id }); len(c.kept[app]) == was {
		return serverapps.ErrNotFound
	}
	return nil
}

func (c *Copier) Forget(_ context.Context, app string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.forget != nil {
		return c.forget
	}
	delete(c.kept, app)
	delete(c.plans, app)
	return nil
}

func (c *Copier) PutAway(_ context.Context, _ *db.Queries, app, name string, _ []string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rename(app, name)
	return "", nil
}

func (c *Copier) TakeBack(_ context.Context, _ *db.Queries, name, app, _ string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rename(name, app)
	return nil
}

func (c *Copier) rename(from, to string) {
	if all, ok := c.kept[from]; ok {
		c.kept[to] = append(c.kept[to], all...)
		delete(c.kept, from)
	}
}

// Tags answers the tags it was given for a source, "1" to "3" for any other.
type Tags map[string][]string

var _ serverapps.Tags = Tags(nil)

func (t Tags) Tags(_ context.Context, i spec.Image) ([]string, error) {
	if l, ok := t[i.Source]; ok {
		return slices.Clone(l), nil
	}
	out := []string{}
	for n := range 3 {
		out = append(out, strconv.Itoa(n+1))
	}
	return out, nil
}
