package permpolicy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strconv"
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
	maxApps         = 2000
)

type Fleet interface {
	Get(ctx context.Context) (fleet.Device, error)
	Do(ctx context.Context, f func(*deviceapi.Client) error) error
	Prefs(ctx context.Context) (fleet.Prefs, error)
}

type Settings interface {
	Get(ctx context.Context, key string) string
}

type Store interface {
	AppPermissionChoiceSet(ctx context.Context, arg db.AppPermissionChoiceSetParams) error
	AppPermissionChoiceDelete(ctx context.Context, arg db.AppPermissionChoiceDeleteParams) error
	AppPermissionChoice(ctx context.Context, arg db.AppPermissionChoiceParams) ([]string, error)
	AppPermissionChoices(ctx context.Context, deviceID string) ([]db.AppPermissionChoicesRow, error)
	AppPermissionChoicesForget(ctx context.Context, arg db.AppPermissionChoicesForgetParams) error
	AppAccessChoicesForget(ctx context.Context, arg db.AppAccessChoicesForgetParams) error
	AppAccessChoiceSet(ctx context.Context, arg db.AppAccessChoiceSetParams) error
	AppAccessChoiceDelete(ctx context.Context, arg db.AppAccessChoiceDeleteParams) error
	AppAccessChoicesOf(ctx context.Context, arg db.AppAccessChoicesOfParams) ([]db.AppAccessChoicesOfRow, error)
	AppAccessChoices(ctx context.Context, deviceID string) ([]db.AppAccessChoicesRow, error)
}

type Options struct {
	Fleet    Fleet
	Settings Settings
	Store    Store
	Now      func() time.Time
	Log      *slog.Logger
	// Denied are the groups the approved declarations switch off, by app. The owner's own choice for a group comes first.
	Denied func() map[string][]string
	// Copies are the copies on the phone, as deviceapi.FormatAppTarget writes them. What a declaration switches off, it
	// switches off in them too.
	Copies func(ctx context.Context) []string
}

type Applier struct {
	o Options

	mu     sync.Mutex
	signal chan struct{}
}

func New(o Options) *Applier {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Applier{o: o, signal: make(chan struct{}, 1)}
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

const (
	accessExactAlarm  = "exactAlarm"
	accessHibernation = "hibernation"
	accessFullScreen  = "fullScreen"
	accessAllFiles    = "allFiles"
	accessBattery     = "battery"
)

var serverChoices = []string{"installUnknown", "openLinks", "links"}

func accessFields(c *deviceapi.AccessChoice) map[string]**bool {
	return map[string]**bool{accessExactAlarm: &c.ExactAlarm, accessHibernation: &c.Hibernation, accessFullScreen: &c.FullScreen, accessAllFiles: &c.AllFiles}
}

// Desired is the policy for the phone. Choices are kept by app target, so those for a copy go under its user; users is
// false for a phone that takes none.
func Desired(s Server, grants string, choices []db.AppPermissionChoicesRow, access []db.AppAccessChoicesRow, users bool) deviceapi.PermissionPolicy {
	mode := deviceapi.PolicyOff
	if grants == "all" || grants != "off" && s.GrantAll {
		mode = deviceapi.PolicyAll
	}
	p := deviceapi.PermissionPolicy{
		Mode: mode, Special: slices.Clone(s.Special), Exclude: slices.Clone(s.Exclude),
		Apps: map[string]map[string]string{}, Access: map[string]deviceapi.AccessChoice{},
	}
	if p.Special == nil {
		p.Special = []string{}
	}
	if p.Exclude == nil {
		p.Exclude = []string{}
	}
	if users {
		p.Users = map[string]deviceapi.PolicyChoices{}
	}
	of := func(target string) (deviceapi.PolicyChoices, string, bool) {
		pkg, user, ok := deviceapi.ParseAppTarget(target)
		if !ok || user > 0 && !users {
			return deviceapi.PolicyChoices{}, "", false
		}
		if user == 0 {
			return deviceapi.PolicyChoices{Apps: p.Apps, Access: p.Access}, pkg, true
		}
		key := strconv.Itoa(user)
		if _, ok := p.Users[key]; !ok {
			p.Users[key] = deviceapi.PolicyChoices{Apps: map[string]map[string]string{}, Access: map[string]deviceapi.AccessChoice{}}
		}
		return p.Users[key], pkg, true
	}
	for _, c := range choices {
		if !slices.Contains(deviceapi.PermissionGroups, c.Grp) || !slices.Contains(deviceapi.PermissionLevels, c.Level) {
			continue
		}
		to, pkg, ok := of(c.Package)
		if !ok {
			continue
		}
		if to.Apps[pkg] == nil {
			if len(to.Apps) >= maxApps {
				continue
			}
			to.Apps[pkg] = map[string]string{}
		}
		to.Apps[pkg][c.Grp] = c.Level
	}
	for _, c := range access {
		var one deviceapi.AccessChoice
		if _, known := accessFields(&one)[c.Name]; !known && c.Name != accessBattery {
			continue
		}
		to, pkg, ok := of(c.Package)
		if !ok {
			continue
		}
		cur, ok := to.Access[pkg]
		if !ok && len(to.Access) >= maxApps {
			continue
		}
		if f, ok := accessFields(&cur)[c.Name]; ok && (c.Value == "true" || c.Value == "false") {
			v := c.Value == "true"
			*f = &v
		} else if c.Name == accessBattery && slices.Contains(deviceapi.BatteryModes, c.Value) {
			cur.Battery = c.Value
		} else {
			continue
		}
		to.Access[pkg] = cur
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

func (a *Applier) Policy(ctx context.Context) (deviceapi.PermissionPolicy, error) {
	prefs, err := a.o.Fleet.Prefs(ctx)
	if err != nil {
		return deviceapi.PermissionPolicy{}, err
	}
	choices, err := a.o.Store.AppPermissionChoices(ctx, fleet.PhoneID)
	if err != nil {
		return deviceapi.PermissionPolicy{}, err
	}
	access, err := a.o.Store.AppAccessChoices(ctx, fleet.PhoneID)
	if err != nil {
		return deviceapi.PermissionPolicy{}, err
	}
	d, err := a.o.Fleet.Get(ctx)
	if err != nil {
		return deviceapi.PermissionPolicy{}, err
	}
	return Desired(a.server(ctx), prefs.Grants, a.declared(ctx, choices), access, slices.Contains(d.Features, deviceapi.FeatureAppUsers)), nil
}

func (a *Applier) declared(ctx context.Context, choices []db.AppPermissionChoicesRow) []db.AppPermissionChoicesRow {
	if a.o.Denied == nil {
		return choices
	}
	denied := maps.Clone(a.o.Denied())
	if a.o.Copies != nil && len(denied) > 0 {
		for _, target := range a.o.Copies(ctx) {
			if pkg, user, ok := deviceapi.ParseAppTarget(target); ok && user > 0 && len(denied[pkg]) > 0 {
				denied[target] = denied[pkg]
			}
		}
	}
	for _, pkg := range slices.Sorted(maps.Keys(denied)) {
		for _, grp := range denied[pkg] {
			if !slices.ContainsFunc(choices, func(c db.AppPermissionChoicesRow) bool { return c.Package == pkg && c.Grp == grp }) {
				choices = append(choices, db.AppPermissionChoicesRow{Package: pkg, Grp: grp, Level: "deny"})
			}
		}
	}
	return choices
}

// Forget drops the choices for the copies in a removed profile: the phone may give its number to the next one.
func (a *Applier) Forget(ctx context.Context, user int) error {
	if user <= 0 {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	defer a.Kick()
	copies := "%@" + strconv.Itoa(user)
	return errors.Join(
		a.o.Store.AppPermissionChoicesForget(ctx, db.AppPermissionChoicesForgetParams{DeviceID: fleet.PhoneID, Copies: copies}),
		a.o.Store.AppAccessChoicesForget(ctx, db.AppAccessChoicesForgetParams{DeviceID: fleet.PhoneID, Copies: copies}),
	)
}

func (a *Applier) Choose(ctx context.Context, pkg, group, level string, call func() error) error {
	if !validTarget(pkg) || !slices.Contains(deviceapi.PermissionGroups, group) || level != deviceapi.PermissionDefault && !slices.Contains(deviceapi.PermissionLevels, level) {
		return deviceapi.ErrInvalid
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	prev, err := a.o.Store.AppPermissionChoice(ctx, db.AppPermissionChoiceParams{DeviceID: fleet.PhoneID, Package: pkg, Grp: group})
	if err != nil {
		return err
	}
	if err := a.choose(ctx, pkg, group, level); err != nil {
		return err
	}
	defer a.Kick()
	if call == nil {
		return nil
	}
	if err := call(); err != nil {
		back := deviceapi.PermissionDefault
		if len(prev) > 0 {
			back = prev[0]
		}
		if rerr := a.choose(context.WithoutCancel(ctx), pkg, group, back); rerr != nil {
			a.o.Log.Warn("permission choice not restored", "err", rerr)
		}
		return err
	}
	return nil
}

func validTarget(app string) bool {
	_, _, ok := deviceapi.ParseAppTarget(app)
	return ok
}

func (a *Applier) choose(ctx context.Context, pkg, group, level string) error {
	if level == deviceapi.PermissionDefault {
		return a.o.Store.AppPermissionChoiceDelete(ctx, db.AppPermissionChoiceDeleteParams{DeviceID: fleet.PhoneID, Package: pkg, Grp: group})
	}
	return a.o.Store.AppPermissionChoiceSet(ctx, db.AppPermissionChoiceSetParams{DeviceID: fleet.PhoneID, Package: pkg, Grp: group, Level: level, At: a.o.Now().Unix()})
}

func (a *Applier) ChooseAccess(ctx context.Context, pkg string, set deviceapi.AppAccessSet, call func() error) error {
	chosen := map[string]string{}
	c := deviceapi.AccessChoice{ExactAlarm: set.ExactAlarm, Hibernation: set.Hibernation, FullScreen: set.FullScreen, AllFiles: set.AllFiles}
	for name, v := range accessFields(&c) {
		if *v != nil {
			chosen[name] = strconv.FormatBool(**v)
		}
	}
	for i, v := range []*bool{set.InstallUnknown, set.OpenLinks, set.Links} {
		if v != nil {
			chosen[serverChoices[i]] = strconv.FormatBool(*v)
		}
	}
	if set.Battery != "" {
		if !slices.Contains(deviceapi.BatteryModes, set.Battery) {
			return deviceapi.ErrInvalid
		}
		chosen[accessBattery] = set.Battery
	}
	if len(chosen) == 0 {
		if call == nil {
			return nil
		}
		return call()
	}
	if !validTarget(pkg) {
		return deviceapi.ErrInvalid
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	rows, err := a.o.Store.AppAccessChoicesOf(ctx, db.AppAccessChoicesOfParams{DeviceID: fleet.PhoneID, Package: pkg})
	if err != nil {
		return err
	}
	prev := map[string]string{}
	for _, r := range rows {
		prev[r.Name] = r.Value
	}
	if err := a.access(ctx, pkg, chosen, nil); err != nil {
		return err
	}
	defer a.Kick()
	if call == nil {
		return nil
	}
	if err := call(); err != nil {
		if rerr := a.access(context.WithoutCancel(ctx), pkg, chosen, prev); rerr != nil {
			a.o.Log.Warn("access choice not restored", "err", rerr)
		}
		return err
	}
	return nil
}

func (a *Applier) access(ctx context.Context, pkg string, chosen, prev map[string]string) error {
	for name, v := range chosen {
		if prev != nil {
			old, ok := prev[name]
			if !ok {
				if err := a.o.Store.AppAccessChoiceDelete(ctx, db.AppAccessChoiceDeleteParams{DeviceID: fleet.PhoneID, Package: pkg, Name: name}); err != nil {
					return err
				}
				continue
			}
			v = old
		}
		if err := a.o.Store.AppAccessChoiceSet(ctx, db.AppAccessChoiceSetParams{DeviceID: fleet.PhoneID, Package: pkg, Name: name, Value: v, At: a.o.Now().Unix()}); err != nil {
			return err
		}
	}
	return nil
}

func (a *Applier) Kick() {
	select {
	case a.signal <- struct{}{}:
	default:
	}
}

func (a *Applier) Setting(key, _ string) {
	if key == KeyGrantAll || key == KeyGrantSpecial || key == KeyGrantExclude {
		a.Kick()
	}
}

func (a *Applier) Apply(ctx context.Context) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	p, err := a.Policy(ctx)
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	changed := false
	err = a.o.Fleet.Do(ctx, func(c *deviceapi.Client) error {
		if !c.Hello().Has(deviceapi.FeaturePermissionPolicy) {
			return nil
		}
		v, err := c.PermissionPolicyVersion(ctx)
		if err != nil || v == p.Version {
			return err
		}
		changed = true
		_, err = c.SetPermissionPolicy(ctx, p)
		return err
	})
	return changed, err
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
		case <-a.signal:
		}
		a.Scan(ctx)
	}
}

func (a *Applier) Scan(ctx context.Context) {
	d, err := a.o.Fleet.Get(ctx)
	if err != nil || !d.Connected || !slices.Contains(d.Features, deviceapi.FeaturePermissionPolicy) {
		return
	}
	if changed, err := a.Apply(ctx); err != nil {
		if ctx.Err() == nil {
			a.o.Log.Warn("the permissions of the phone's apps are set later", "error", err)
		}
	} else if changed {
		a.o.Log.Info("permission policy pushed")
	}
}
