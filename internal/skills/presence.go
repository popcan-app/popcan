package skills

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/store/db"
)

var ErrAppMissing = errors.New("skills: app not installed")

// AppMissingError refuses a run because an app it drives is not installed: on the run's device,
// or (Paused) on any device, or (Held) back with another signing key until the owner resumes it.
type AppMissingError struct {
	Message string
	Paused  bool
	Held    bool
}

func (e *AppMissingError) Error() string { return "skills: " + e.Message }

func (e *AppMissingError) Unwrap() error { return ErrAppMissing }

// StateChange is a skill whose app came, went or changed its signing key.
type StateChange struct {
	Slug string
	App  string
	From string
	To   string
	// Seen: the app was installed somewhere before (its signers are recorded); an app the server
	// never saw, like the seeded example's, pauses without a notice.
	Seen bool
}

func (s *Service) OnState(f func(ctx context.Context, c StateChange)) {
	s.mu.Lock()
	s.onState = append(s.onState, f)
	s.mu.Unlock()
}

func (s *Service) binding(ctx context.Context, slug string) (db.SkillApp, bool) {
	b, err := s.q.GetSkillApp(ctx, slug)
	return b, err == nil
}

// presence is where pkg is: the names of the devices listed without it, whether every device
// was listed, and the installs with their signers. A device never listed counts as having it.
func (s *Service) presence(ctx context.Context, pkg string) (missing []string, known bool, installs []db.PackageInstallsRow, err error) {
	rows, err := s.q.DevicePresence(ctx, pkg)
	if err != nil {
		return nil, false, nil, ErrStorage
	}
	known = len(rows) > 0
	for _, r := range rows {
		switch {
		case r.Listed == 0:
			known = false
		case r.Installed == 0:
			missing = append(missing, r.Name)
		}
	}
	installs, err = s.q.PackageInstalls(ctx, pkg)
	if err != nil {
		return nil, false, nil, ErrStorage
	}
	return missing, known, installs, nil
}

func intersects(a, b []string) bool {
	return slices.ContainsFunc(a, func(x string) bool { return slices.Contains(b, x) })
}

// Reconcile recomputes every skill's state from the installed apps (device_packages): active
// while its app is on a device, paused when every device was listed and it is on none (a device
// not listed yet keeps the state it had), held
// when it came back signed by certificates the skill has not seen. It runs after every listing.
func (s *Service) Reconcile(ctx context.Context) error {
	rows, err := s.q.ListSkillApps(ctx)
	if err != nil {
		return ErrStorage
	}
	var changes []StateChange
	for _, b := range rows {
		_, known, installs, err := s.presence(ctx, b.Package)
		if err != nil {
			return err
		}
		recorded := decodeList(b.Signers)
		state, signers := nextState(b.State, recorded, known, installs)
		if state == b.State && slices.Equal(signers, recorded) {
			continue
		}
		list, _ := json.Marshal(signers)
		at := b.ChangedAt
		if state != b.State {
			at = s.now().Unix()
		}
		if err := s.q.SetSkillAppState(ctx, db.SetSkillAppStateParams{Slug: b.Slug, State: state, Signers: string(list), ChangedAt: at}); err != nil {
			return ErrStorage
		}
		if state != b.State {
			changes = append(changes, StateChange{Slug: b.Slug, App: b.Package, From: b.State, To: state, Seen: len(recorded) > 0})
		}
	}
	s.mu.RLock()
	hooks := slices.Clone(s.onState)
	s.mu.RUnlock()
	for _, c := range changes {
		for _, f := range hooks {
			f(context.WithoutCancel(ctx), c)
		}
	}
	return nil
}

func nextState(cur string, recorded []string, known bool, installs []db.PackageInstallsRow) (string, []string) {
	if len(installs) == 0 {
		if known {
			return StatePaused, recorded
		}
		return cur, recorded
	}
	if cur == StateHeld {
		return cur, recorded
	}
	seen := slices.Clone(recorded)
	for _, in := range installs {
		got := decodeList(in.Signers)
		if len(got) == 0 {
			continue
		}
		if len(recorded) > 0 && !intersects(recorded, got) {
			return StateHeld, recorded
		}
		seen = append(seen, got...)
	}
	return StateActive, sortedSet(seen)
}

// Resume is the owner's answer to a held skill: the app's new signing certificates are trusted.
func (s *Service) Resume(ctx context.Context, slug string) (Skill, error) {
	s.mu.Lock()
	b, ok := s.binding(ctx, slug)
	if !ok {
		s.mu.Unlock()
		return Skill{}, ErrNotFound
	}
	if b.State != StateHeld {
		s.mu.Unlock()
		return Skill{}, ErrChanged
	}
	installs, err := s.q.PackageInstalls(ctx, b.Package)
	if err != nil {
		s.mu.Unlock()
		return Skill{}, ErrStorage
	}
	var signers []string
	for _, in := range installs {
		signers = append(signers, decodeList(in.Signers)...)
	}
	list, _ := json.Marshal(sortedSet(signers))
	err = s.q.SetSkillAppState(ctx, db.SetSkillAppStateParams{Slug: slug, State: StateActive, Signers: string(list), ChangedAt: s.now().Unix()})
	s.mu.Unlock()
	if err != nil {
		return Skill{}, ErrStorage
	}
	if err := s.Reconcile(ctx); err != nil {
		return Skill{}, err
	}
	return s.Get(ctx, slug)
}

// pausedErr refuses every caller but the owner while the skill's app is gone or held.
func pausedErr(slug string, b db.SkillApp) error {
	switch b.State {
	case StatePaused:
		return &AppMissingError{Paused: true, Message: fmt.Sprintf("%s is paused: %s is not installed on any device", slug, b.Package)}
	case StateHeld:
		return &AppMissingError{Held: true, Message: fmt.Sprintf("%s is held: %s was installed again with a different signing key; the owner must resume it", slug, b.Package)}
	}
	return nil
}

// Ready refuses a run of ref when the skill is paused or held (everyone but the owner), or when
// an app it needs is not installed on device: the function's apps: and appdata: packages and,
// but for the owner, the skill's own app.
func (s *Service) Ready(ctx context.Context, c Caller, ref, device string) error {
	slug, name, err := ParseRef(ref)
	if err != nil {
		return err
	}
	if b, ok := s.binding(ctx, slug); ok && !c.owner() {
		if err := pausedErr(slug, b); err != nil {
			return err
		}
	}
	if device == "" {
		return nil
	}
	row, err := s.q.GetSkill(ctx, slug)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return ErrStorage
	}
	var meta Meta
	_ = json.Unmarshal([]byte(row.Meta), &meta)
	var needs []string
	if f, err := s.q.GetSkillFunction(ctx, db.GetSkillFunctionParams{Slug: slug, Name: name}); err == nil {
		var spec struct {
			Needs []string `json:"needs"`
		}
		_ = json.Unmarshal([]byte(f.Spec), &spec)
		needs = spec.Needs
	}
	pkgs := runApps(Meta{}, needs)
	if !c.owner() && meta.App != "" {
		pkgs = sortedSet(append(pkgs, meta.App))
	}
	return s.missingOn(ctx, device, pkgs)
}

func (s *Service) missingOn(ctx context.Context, device string, pkgs []string) error {
	for _, pkg := range pkgs {
		rows, err := s.q.DevicePresence(ctx, pkg)
		if err != nil {
			return ErrStorage
		}
		for _, r := range rows {
			if r.ID == device && r.Listed != 0 && r.Installed == 0 {
				return &AppMissingError{Message: fmt.Sprintf("%s is not installed on %s", pkg, r.Name)}
			}
		}
	}
	return nil
}

// SetRelist lists the packages of a device again; a failed run calls it before it is judged.
func (s *Service) SetRelist(f func(ctx context.Context, device string)) { s.relist = f }

// goneDuringRun turns a run's failure into AppMissingError when an app the run drives is not on
// its device any more (uninstalled on the phone since the last listing): no failure bundle
// counts, and no repair rewrites a skill that works.
func (s *Service) goneDuringRun(ctx context.Context, device string, pkgs []string, err error) error {
	if err == nil || device == "" || len(pkgs) == 0 || s.relist == nil || errors.Is(err, ErrAppMissing) || ctx.Err() != nil {
		return err
	}
	s.relist(ctx, device)
	if missing := s.missingOn(ctx, device, pkgs); errors.Is(missing, ErrAppMissing) {
		return missing
	}
	return err
}

func (s *Service) appState(ctx context.Context, sk *Skill) {
	b, ok := s.binding(ctx, sk.Slug)
	if !ok {
		return
	}
	sk.App, sk.State = b.Package, b.State
	if missing, _, _, err := s.presence(ctx, b.Package); err == nil && len(missing) > 0 {
		sk.MissingOn = missing
	}
}

// Paused reports the skills whose functions refuse everyone but the owner (paused or held).
func (s *Service) Paused(ctx context.Context) map[string]string {
	rows, err := s.q.ListSkillApps(ctx)
	out := map[string]string{}
	if err != nil {
		return out
	}
	for _, b := range rows {
		if b.State != StateActive {
			out[b.Slug] = b.State
		}
	}
	return out
}

// PausedRef says whether ref names a function of a paused or held skill.
func (s *Service) PausedRef(ctx context.Context, ref string) bool {
	slug, _, ok := strings.Cut(ref, "#")
	if !ok {
		return false
	}
	b, found := s.binding(ctx, slug)
	return found && b.State != StateActive
}

// InstalledNowhere says whether every device was listed and none has pkg.
func (s *Service) InstalledNowhere(ctx context.Context, pkg string) bool {
	if pkg == "" {
		return false
	}
	_, known, installs, err := s.presence(ctx, pkg)
	return err == nil && known && len(installs) == 0
}
