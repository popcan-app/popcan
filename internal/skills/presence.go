package skills

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store/db"
)

var ErrAppMissing = errors.New("skills: app not installed")

// AppMissingError refuses a run because an app it drives is not installed on the phone,
// or (Held) back with another signing key until the owner resumes it.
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
	// Seen: the app was installed before (its signers are recorded); an app the server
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

func (s *Service) presence(ctx context.Context, pkg string) (known, installed bool, signers []string, err error) {
	listed, err := s.q.HasDevicePackages(ctx, fleet.PhoneID)
	if err != nil {
		return false, false, nil, ErrStorage
	}
	known = listed != 0
	row, err := s.q.GetDevicePackage(ctx, db.GetDevicePackageParams{Device: fleet.PhoneID, Package: pkg})
	if errors.Is(err, sql.ErrNoRows) {
		return known, false, nil, nil
	}
	if err != nil {
		return false, false, nil, ErrStorage
	}
	return known, true, decodeList(row.Signers), nil
}

func intersects(a, b []string) bool {
	return slices.ContainsFunc(a, func(x string) bool { return slices.Contains(b, x) })
}

// Reconcile recomputes every skill's state from the installed apps (device_packages): active
// while its app is on the phone, paused once listed and missing, held when it came back signed
// by certificates the skill has not seen. It runs after every listing.
func (s *Service) Reconcile(ctx context.Context) error {
	rows, err := s.q.ListSkillApps(ctx)
	if err != nil {
		return ErrStorage
	}
	var changes []StateChange
	for _, b := range rows {
		known, installed, signers, err := s.presence(ctx, b.Package)
		if err != nil {
			return err
		}
		recorded := decodeList(b.Signers)
		state, nextSigners := nextState(b.State, recorded, known, installed, signers)
		if state == b.State && slices.Equal(nextSigners, recorded) {
			continue
		}
		list, _ := json.Marshal(nextSigners)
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

func nextState(cur string, recorded []string, known, installed bool, got []string) (string, []string) {
	if !installed {
		if known {
			return StatePaused, recorded
		}
		return cur, recorded
	}
	if cur == StateHeld {
		return cur, recorded
	}
	seen := slices.Clone(recorded)
	if len(got) > 0 {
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
	var signers []string
	if row, err := s.q.GetDevicePackage(ctx, db.GetDevicePackageParams{Device: fleet.PhoneID, Package: b.Package}); err == nil {
		signers = decodeList(row.Signers)
	} else if !errors.Is(err, sql.ErrNoRows) {
		s.mu.Unlock()
		return Skill{}, ErrStorage
	}
	list, _ := json.Marshal(sortedSet(signers))
	err := s.q.SetSkillAppState(ctx, db.SetSkillAppStateParams{Slug: slug, State: StateActive, Signers: string(list), ChangedAt: s.now().Unix()})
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
		return &AppMissingError{Paused: true, Message: fmt.Sprintf("%s is paused: %s is not installed on the phone", slug, b.Package)}
	case StateHeld:
		return &AppMissingError{Held: true, Message: fmt.Sprintf("%s is held: %s was installed again with a different signing key; the owner must resume it", slug, b.Package)}
	}
	return nil
}

// Ready refuses a run of ref when the skill is paused or held (everyone but the owner), or when
// an app it needs is not installed on the phone: the function's apps: and appdata: packages and,
// but for the owner, the skill's own app.
func (s *Service) Ready(ctx context.Context, c Caller, ref string) error {
	slug, name, err := ParseRef(ref)
	if err != nil {
		return err
	}
	if b, ok := s.binding(ctx, slug); ok && !c.owner() {
		if err := pausedErr(slug, b); err != nil {
			return err
		}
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
	return s.missingOn(ctx, pkgs)
}

func (s *Service) missingOn(ctx context.Context, pkgs []string) error {
	if len(pkgs) == 0 {
		return nil
	}
	listed, err := s.q.HasDevicePackages(ctx, fleet.PhoneID)
	if err != nil {
		return ErrStorage
	}
	if listed == 0 {
		return nil
	}
	for _, pkg := range pkgs {
		if _, err := s.q.GetDevicePackage(ctx, db.GetDevicePackageParams{Device: fleet.PhoneID, Package: pkg}); errors.Is(err, sql.ErrNoRows) {
			return &AppMissingError{Message: pkg + " is not installed on the phone"}
		} else if err != nil {
			return ErrStorage
		}
	}
	return nil
}

// SetRelist lists the packages of the phone again; a failed run calls it before it is judged.
func (s *Service) SetRelist(f func(ctx context.Context)) { s.relist = f }

// goneDuringRun turns a run's failure into AppMissingError when an app the run drives is not on
// the phone any more (uninstalled since the last listing): no failure bundle counts, and no repair
// rewrites a skill that works.
func (s *Service) goneDuringRun(ctx context.Context, pkgs []string, err error) error {
	if err == nil || len(pkgs) == 0 || s.relist == nil || errors.Is(err, ErrAppMissing) || ctx.Err() != nil {
		return err
	}
	s.relist(ctx)
	if missing := s.missingOn(ctx, pkgs); errors.Is(missing, ErrAppMissing) {
		return missing
	}
	return err
}

func (s *Service) appState(ctx context.Context, sk *Skill) {
	sk.Paused, _ = s.q.SkillPauseGet(ctx, sk.Slug)
	b, ok := s.binding(ctx, sk.Slug)
	if !ok {
		return
	}
	sk.App, sk.State = b.Package, b.State
	if _, installed, _, err := s.presence(ctx, b.Package); err == nil {
		sk.Installed = installed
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
	pauses, err := s.q.SkillPauseList(ctx)
	if err != nil {
		return out
	}
	for _, p := range pauses {
		out[p.Slug] = StatePaused
	}
	return out
}

// PausedRef says whether ref names a function of a paused or held skill.
func (s *Service) PausedRef(ctx context.Context, ref string) bool {
	slug, _, ok := strings.Cut(ref, "#")
	if !ok {
		return false
	}
	if s.packPaused(ctx, slug) != nil {
		return true
	}
	b, found := s.binding(ctx, slug)
	return found && b.State != StateActive
}

// InstalledNowhere says whether the phone was listed and does not have pkg.
func (s *Service) InstalledNowhere(ctx context.Context, pkg string) bool {
	if pkg == "" {
		return false
	}
	known, installed, _, err := s.presence(ctx, pkg)
	return err == nil && known && !installed
}
