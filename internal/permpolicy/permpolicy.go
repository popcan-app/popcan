package permpolicy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	KeyGrantAll     = "apps.grantAll"
	KeyGrantSpecial = "apps.grantSpecial"
	KeyGrantExclude = "apps.grantExclude"
	DefaultEvery    = 30 * time.Second
	callWait        = 30 * time.Second
	maxChoices      = 20000
)

type Fleet interface {
	List(ctx context.Context) ([]fleet.Device, error)
	Do(ctx context.Context, id string, f func(*deviceapi.Client) error) error
	Prefs(ctx context.Context, id string) (fleet.Prefs, error)
}

type Settings interface {
	Get(ctx context.Context, key string) string
}

type Store interface {
	AppPermissionChoiceSet(ctx context.Context, arg db.AppPermissionChoiceSetParams) error
	AppPermissionChoiceDelete(ctx context.Context, arg db.AppPermissionChoiceDeleteParams) error
	AppPermissionChoices(ctx context.Context, deviceID string) ([]db.AppPermissionChoicesRow, error)
}

type Options struct {
	Fleet    Fleet
	Settings Settings
	Store    Store
	Now      func() time.Time
	Log      *slog.Logger
}

type Applier struct {
	o Options

	mu        sync.Mutex
	pushed    map[string]string
	connected map[string]bool
	kicked    map[string]bool
	all       bool
	signal    chan struct{}
}

func New(o Options) *Applier {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Applier{o: o, pushed: map[string]string{}, connected: map[string]bool{}, kicked: map[string]bool{}, signal: make(chan struct{}, 1)}
}

type Server struct {
	GrantAll bool
	Special  []string
	Exclude  []string
}

func List(v string, allowed []string) []string {
	out := []string{}
	for x := range strings.SplitSeq(v, ",") {
		x = strings.TrimSpace(x)
		if slices.Contains(allowed, x) && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	slices.Sort(out)
	return out
}

func Desired(s Server, grants string, choices []db.AppPermissionChoicesRow) deviceapi.PermissionPolicy {
	mode := deviceapi.PolicyOff
	if grants == "all" || grants != "off" && s.GrantAll {
		mode = deviceapi.PolicyAll
	}
	p := deviceapi.PermissionPolicy{Mode: mode, Special: slices.Clone(s.Special), Exclude: slices.Clone(s.Exclude), Apps: map[string]map[string]string{}}
	if p.Special == nil {
		p.Special = []string{}
	}
	if p.Exclude == nil {
		p.Exclude = []string{}
	}
	for _, c := range choices {
		if !deviceapi.ValidPackage(c.Package) || !slices.Contains(deviceapi.PermissionGroups, c.Grp) || !slices.Contains(deviceapi.PermissionLevels, c.Level) {
			continue
		}
		if p.Apps[c.Package] == nil {
			if len(p.Apps) >= 2000 {
				continue
			}
			p.Apps[c.Package] = map[string]string{}
		}
		p.Apps[c.Package][c.Grp] = c.Level
	}
	b, _ := json.Marshal(p)
	sum := sha256.Sum256(b)
	p.Version = "p1-" + hex.EncodeToString(sum[:12])
	return p
}

func (a *Applier) server(ctx context.Context) Server {
	return Server{
		GrantAll: a.o.Settings.Get(ctx, KeyGrantAll) == "true",
		Special:  List(a.o.Settings.Get(ctx, KeyGrantSpecial), deviceapi.PermissionSpecials),
		Exclude:  List(a.o.Settings.Get(ctx, KeyGrantExclude), deviceapi.PermissionGroups),
	}
}

func (a *Applier) Policy(ctx context.Context, device string) (deviceapi.PermissionPolicy, error) {
	prefs, err := a.o.Fleet.Prefs(ctx, device)
	if err != nil {
		return deviceapi.PermissionPolicy{}, err
	}
	choices, err := a.o.Store.AppPermissionChoices(ctx, device)
	if err != nil {
		return deviceapi.PermissionPolicy{}, err
	}
	return Desired(a.server(ctx), prefs.Grants, choices), nil
}

func (a *Applier) Choose(ctx context.Context, device, pkg, group, level string) error {
	if !deviceapi.ValidPackage(pkg) || !slices.Contains(deviceapi.PermissionGroups, group) {
		return deviceapi.ErrInvalid
	}
	var err error
	switch {
	case level == deviceapi.PermissionDefault:
		err = a.o.Store.AppPermissionChoiceDelete(ctx, db.AppPermissionChoiceDeleteParams{DeviceID: device, Package: pkg, Grp: group})
	case slices.Contains(deviceapi.PermissionLevels, level):
		err = a.o.Store.AppPermissionChoiceSet(ctx, db.AppPermissionChoiceSetParams{DeviceID: device, Package: pkg, Grp: group, Level: level, At: a.o.Now().Unix()})
	default:
		return deviceapi.ErrInvalid
	}
	if err == nil {
		a.Kick(device)
	}
	return err
}

func (a *Applier) Kick(device string) {
	a.mu.Lock()
	if device == "" {
		a.all = true
	} else {
		a.kicked[device] = true
	}
	a.mu.Unlock()
	select {
	case a.signal <- struct{}{}:
	default:
	}
}

func (a *Applier) Setting(key, _ string) {
	if key == KeyGrantAll || key == KeyGrantSpecial || key == KeyGrantExclude {
		a.Kick("")
	}
}

func (a *Applier) Apply(ctx context.Context, device string) (bool, error) {
	p, err := a.Policy(ctx, device)
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	supported, changed := false, false
	err = a.o.Fleet.Do(ctx, device, func(c *deviceapi.Client) error {
		if !c.Hello().Has(deviceapi.FeaturePermissionPolicy) {
			return nil
		}
		supported = true
		v, err := c.PermissionPolicyVersion(ctx)
		if err != nil || v == p.Version {
			return err
		}
		changed = true
		_, err = c.SetPermissionPolicy(ctx, p)
		return err
	})
	if err != nil {
		return changed, err
	}
	if supported {
		a.mu.Lock()
		a.pushed[device] = p.Version
		a.mu.Unlock()
	}
	return changed, nil
}

func (a *Applier) Run(ctx context.Context, every time.Duration) {
	if every <= 0 {
		every = DefaultEvery
	}
	t := time.NewTicker(every)
	defer t.Stop()
	a.Scan(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.Scan(ctx)
		case <-a.signal:
			a.mu.Lock()
			for id := range a.kicked {
				delete(a.pushed, id)
			}
			if a.all {
				clear(a.pushed)
			}
			a.all = false
			clear(a.kicked)
			a.mu.Unlock()
			a.Scan(ctx)
		}
	}
}

func (a *Applier) Scan(ctx context.Context) {
	list, err := a.o.Fleet.List(ctx)
	if err != nil {
		return
	}
	seen := map[string]bool{}
	for _, d := range list {
		if !d.Connected || !slices.Contains(d.Features, deviceapi.FeaturePermissionPolicy) {
			continue
		}
		seen[d.ID] = true
		a.mu.Lock()
		if !a.connected[d.ID] {
			delete(a.pushed, d.ID)
		}
		a.connected[d.ID] = true
		pushed, ok := a.pushed[d.ID]
		a.mu.Unlock()
		if ok {
			p, err := a.Policy(ctx, d.ID)
			if err != nil || p.Version == pushed {
				continue
			}
		}
		if changed, err := a.Apply(ctx, d.ID); err != nil {
			a.o.Log.Warn("permission policy", "device", d.ID, "err", err)
		} else if changed {
			a.o.Log.Info("permission policy pushed", "device", d.ID)
		}
	}
	a.mu.Lock()
	for id := range a.connected {
		if !seen[id] {
			delete(a.connected, id)
			delete(a.pushed, id)
		}
	}
	a.mu.Unlock()
}
