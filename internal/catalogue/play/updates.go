package play

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/catalogue/storetext"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	every        = 18 * time.Hour
	spread       = 4 * time.Hour
	byHand       = 15 * time.Minute
	askAgain     = time.Hour
	limitedAgain = 6 * time.Hour
	longestAgain = 48 * time.Hour
	lookAround   = 10 * time.Minute
	batchWait    = 250 * time.Second
	batch        = 50
	maxTold      = 20
)

type UpdateOptions struct {
	Source  *Source
	Queries *db.Queries
	// Installed lists the apps of every Android profile with their installers.
	Installed func(ctx context.Context) ([]deviceapi.Package, error)
	Now       func() time.Time
	Log       *slog.Logger
	Changed   func()
	// Quiet says whether now is service time; Updates asks Google by itself only then.
	Quiet func(ctx context.Context) bool
	// Pause comes between two questions to Google.
	Pause time.Duration
}

// Updates are the newer versions Play has of apps that came from it. It asks once in each service time and when the owner wants it, in batches.
type Updates struct {
	o    UpdateOptions
	work sync.Mutex
	wake chan struct{}
	// asked is when Google was asked last, held by work.
	asked time.Time

	mu   sync.Mutex
	rows map[string]db.PlayUpdate
}

func NewUpdates(ctx context.Context, o UpdateOptions) (*Updates, error) {
	if o.Pause <= 0 {
		o.Pause = 3 * time.Second
	}
	u := &Updates{o: o, wake: make(chan struct{}, 1), rows: map[string]db.PlayUpdate{}}
	return u, u.load(ctx)
}

func (u *Updates) load(ctx context.Context) error {
	rows, err := u.o.Queries.PlayUpdateList(ctx)
	if err != nil {
		return err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	clear(u.rows)
	for _, r := range rows {
		u.rows[r.Package] = r
	}
	return nil
}

type Checked struct {
	At     int64
	Reason catalogue.Reason
	// Apps is how many apps on the phone came from Play.
	Apps int
}

func (u *Updates) Checked(ctx context.Context) (Checked, error) {
	r, err := u.o.Queries.PlayCheckGet(ctx)
	return Checked{At: r.CheckedAt, Reason: catalogue.Reason(r.Reason), Apps: int(r.Apps)}, err
}

func view(r db.PlayUpdate) appupdates.Update {
	signers := []string{}
	_ = json.Unmarshal([]byte(r.Signers), &signers)
	return appupdates.Update{Package: r.Package, InstalledCode: r.InstalledCode, Source: ID, Version: appupdates.Version{Package: r.Package, VersionCode: r.VersionCode, VersionName: r.VersionName, Size: r.Size, Signers: signers}}
}

func (u *Updates) off() bool { return u.o.Source.o.Ready(context.Background()) == catalogue.ReasonOff }

func (u *Updates) Updates() []appupdates.Update {
	if u.off() {
		return []appupdates.Update{}
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	out := make([]appupdates.Update, 0, len(u.rows))
	for _, r := range u.rows {
		out = append(out, view(r))
	}
	slices.SortFunc(out, func(a, b appupdates.Update) int { return strings.Compare(a.Package, b.Package) })
	return out
}

func (u *Updates) Find(pkg string) (appupdates.Update, bool) {
	if u.off() {
		return appupdates.Update{}, false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	r, ok := u.rows[pkg]
	return view(r), ok
}

// Open has nothing to give: the store of the phone brings the files.
func (u *Updates) Open(context.Context, string) (appupdates.Update, io.ReadCloser, error) {
	return appupdates.Update{}, nil, appupdates.ErrNotFound
}

func (u *Updates) Done(pkg string) {
	u.mu.Lock()
	delete(u.rows, pkg)
	u.mu.Unlock()
	if err := u.o.Queries.PlayUpdateDrop(context.Background(), pkg); err != nil {
		u.o.Log.Warn("dropping an update of Google Play", "err", err)
	}
}

// News is what the developer wrote about the version that was found.
func (u *Updates) News(pkg string, code int64) []catalogue.Block {
	u.mu.Lock()
	defer u.mu.Unlock()
	if r, ok := u.rows[pkg]; ok && r.VersionCode == code {
		return storetext.Blocks(r.WhatsNew, 2000)
	}
	return []catalogue.Block{}
}

// Wake has Run look soon, because the owner asked.
func (u *Updates) Wake() {
	select {
	case u.wake <- struct{}{}:
	default:
	}
}

func (u *Updates) Run(ctx context.Context) {
	t := time.NewTicker(lookAround)
	defer t.Stop()
	for {
		byOwner := false
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if u.o.Quiet != nil && !u.o.Quiet(ctx) {
				continue
			}
		case <-u.wake:
			byOwner = true
		}
		if err := u.Check(ctx, byOwner); err != nil && ctx.Err() == nil {
			u.o.Log.Warn("looking for updates in Google Play", "err", err)
		}
	}
}

// pass is one look at everything, as far as it got.
type pass struct {
	apps    map[string]bool
	asked   map[string]bool
	updates []deviceapi.StoreUpdate
	err     error
}

// Check asks when it is time, or when the owner wants it and the last look is some minutes old.
func (u *Updates) Check(ctx context.Context, byOwner bool) error {
	if !u.work.TryLock() {
		return nil
	}
	defer u.work.Unlock()
	last, err := u.o.Queries.PlayCheckGet(ctx)
	if err != nil {
		return err
	}
	now := u.o.Now()
	if byOwner && now.Unix()-last.CheckedAt < int64(byHand/time.Second) && last.Reason == "" || !byOwner && now.Unix() < last.NextAt {
		return nil
	}
	if byOwner && last.Reason == string(catalogue.ReasonLimited) && now.Sub(u.asked) < byHand {
		return nil
	}
	if _, _, why := u.o.Source.state(ctx); why != "" {
		if why == catalogue.ReasonOff || why == catalogue.ReasonPhoneOff || why == catalogue.ReasonLoading {
			return nil
		}
		last.Reason, last.NextAt = string(why), now.Add(askAgain).Unix()
		return u.save(ctx, last)
	}
	inst, err := u.o.Installed(ctx)
	if err != nil {
		return nil
	}
	u.asked = now
	p := u.ask(ctx, inst)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := u.keep(ctx, p); err != nil {
		return err
	}
	last.Apps = int64(len(p.apps))
	if p.err == nil {
		p.err = u.tell(ctx)
		next := now.Add(every + rand.N(spread)).Unix()
		if byOwner && last.Reason == "" {
			next = min(next, last.NextAt)
		}
		last.CheckedAt, last.Reason, last.Fails, last.NextAt = now.Unix(), "", 0, next
	}
	if p.err != nil {
		why := catalogue.ReasonUnreachable
		if away, ok := errors.AsType[*catalogue.UnavailableError](p.err); ok {
			why = away.Reason
		}
		wait := askAgain
		if why == catalogue.ReasonLimited {
			wait = limitedAgain
		}
		if !byOwner || last.Fails == 0 {
			last.Fails = min(last.Fails+1, 10)
		}
		last.Reason, last.NextAt = string(why), now.Add(min(wait<<(last.Fails-1), longestAgain)).Unix()
	}
	return u.save(ctx, last)
}

func (u *Updates) save(ctx context.Context, r db.PlayCheck) error {
	err := u.o.Queries.PlayCheckPut(ctx, db.PlayCheckPutParams{CheckedAt: r.CheckedAt, NextAt: r.NextAt, Fails: r.Fails, Reason: r.Reason, Apps: r.Apps})
	if u.o.Changed != nil {
		u.o.Changed()
	}
	return err
}

func (u *Updates) pause(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-time.After(u.o.Pause):
	}
}

func (u *Updates) ask(ctx context.Context, inst []deviceapi.Package) pass {
	p := pass{apps: map[string]bool{}, asked: map[string]bool{}}
	names := []string{}
	for _, x := range inst {
		if x.Installer == deviceapi.PackagePlayStandIn && !x.System && !slices.Contains(deviceapi.BundledPackages, x.Package) {
			names = append(names, x.Package)
			p.apps[x.Package] = true
		}
	}
	slices.Sort(names)
	for i, some := range slices.Collect(slices.Chunk(names, batch)) {
		if i > 0 {
			u.pause(ctx)
		}
		var got deviceapi.StoreUpdates
		if p.err = problem(u.o.Source.lookup(ctx, batchWait, func(ctx context.Context, c *deviceapi.Client) error {
			var err error
			got, err = c.StoreUpdates(ctx, some)
			return err
		})); p.err != nil {
			return p
		}
		for _, n := range some {
			p.asked[n] = true
		}
		p.updates = append(p.updates, got.Updates...)
	}
	return p
}

func (u *Updates) keep(ctx context.Context, p pass) error {
	found := map[string]bool{}
	for _, x := range p.updates {
		signers, err := json.Marshal(append([]string{}, x.Signers...))
		if err != nil {
			return err
		}
		if err := u.o.Queries.PlayUpdatePut(ctx, db.PlayUpdatePutParams{
			Package: x.Package, InstalledCode: x.InstalledCode, VersionCode: x.VersionCode, VersionName: x.VersionName, Size: x.Size, Signers: string(signers), FoundAt: u.o.Now().Unix(),
		}); err != nil {
			return err
		}
		found[x.Package] = true
	}
	u.mu.Lock()
	gone := []string{}
	for n := range u.rows {
		if !p.apps[n] || p.asked[n] && !found[n] {
			gone = append(gone, n)
		}
	}
	u.mu.Unlock()
	for _, n := range gone {
		if err := u.o.Queries.PlayUpdateDrop(ctx, n); err != nil {
			return err
		}
	}
	return u.load(ctx)
}

// tell reads what is new in the versions just found, each once.
func (u *Updates) tell(ctx context.Context) error {
	u.mu.Lock()
	left := []db.PlayUpdate{}
	for _, r := range u.rows {
		if r.Told == 0 {
			left = append(left, r)
		}
	}
	u.mu.Unlock()
	slices.SortFunc(left, func(a, b db.PlayUpdate) int { return strings.Compare(a.Package, b.Package) })
	for _, r := range left[:min(len(left), maxTold)] {
		u.pause(ctx)
		a, err := u.o.Source.details(ctx, r.Package, false)
		if errors.Is(err, catalogue.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if err := u.o.Queries.PlayUpdateTell(ctx, db.PlayUpdateTellParams{WhatsNew: a.Changes, Package: r.Package, VersionCode: r.VersionCode}); err != nil {
			return err
		}
	}
	return u.load(ctx)
}
