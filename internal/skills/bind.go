package skills

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	MaxSlug = 64

	StateActive = "active"
	StatePaused = "paused"
	StateHeld   = "held"
)

// AppSlug is the only name a skill for pkg may have: the package in lower case with dots and
// underscores as dashes, cut to 55 characters plus 8 hex digits of its SHA-256 when longer than 64.
func AppSlug(pkg string) string {
	s := strings.ToLower(strings.NewReplacer(".", "-", "_", "-").Replace(pkg))
	if len(s) > MaxSlug {
		sum := sha256.Sum256([]byte(pkg))
		s = strings.TrimRight(s[:55], "-") + "-" + hex.EncodeToString(sum[:])[:8]
	}
	return strings.TrimRight(s, "-")
}

// BindingError refuses a skill whose name or app breaks the rule that a skill is named after its app.
type BindingError struct {
	Message string
}

func (e *BindingError) Error() string { return "skills: " + e.Message }

func (e *BindingError) Unwrap() error { return ErrInvalid }

func bindErr(format string, args ...any) error {
	return &BindingError{Message: fmt.Sprintf(format, args...)}
}

// touched is every app the skill drives: meta.app, meta.apps and the apps: and appdata: needs.
// Literal packages in withApp, switchTo and devices.launch are refused unless they are among them.
func touched(meta Meta, fns []scripthost.FnSpec) []string {
	needs := slices.Clone(meta.Needs)
	for _, f := range fns {
		needs = append(needs, f.Needs...)
	}
	return runApps(meta, needs)
}

func (s *Service) existingApp(ctx context.Context, slug string) (string, bool, error) {
	row, err := s.q.GetSkill(ctx, slug)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, ErrStorage
	}
	var m Meta
	_ = json.Unmarshal([]byte(row.Meta), &m)
	return m.App, true, nil
}

func (s *Service) skillOfApp(ctx context.Context, pkg string) (string, bool, error) {
	b, err := s.q.SkillAppByPackage(ctx, pkg)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, ErrStorage
	}
	return b.Slug, true, nil
}

// checkBinding enforces one skill per app, named after it (DECISIONS 126).
func (s *Service) checkBinding(ctx context.Context, slug string, meta Meta, fns []scripthost.FnSpec) error {
	apps := touched(meta, fns)
	if meta.App == "" && len(apps) > 0 {
		if len(apps) == 1 {
			return bindErr("set meta.app: this skill drives %s; a skill for an app is named after the app's package (%s)", apps[0], AppSlug(apps[0]))
		}
		return bindErr("set meta.app: this skill drives %s; meta.app is the app whose account the skill serves, the others go in meta.apps", strings.Join(apps, ", "))
	}
	oldApp, exists, err := s.existingApp(ctx, slug)
	if err != nil {
		return err
	}
	if exists && oldApp != "" && oldApp != meta.App {
		want := meta.App
		if want == "" {
			want = "another app or none"
		}
		return bindErr("a skill belongs to one app; %s is %s, create the skill for %s instead", oldApp, slug, want)
	}
	if meta.App == "" {
		if b, err := s.q.GetSkillApp(ctx, slug); err == nil {
			return bindErr("the name %s belongs to the skill for %s; give a skill without an app another name", slug, b.Package)
		}
		return nil
	}
	want := AppSlug(meta.App)
	if owner, ok, err := s.skillOfApp(ctx, meta.App); err != nil {
		return err
	} else if ok && owner != slug {
		return s.alreadyBound(ctx, meta.App, owner)
	}
	if slug != want {
		if _, ok, err := s.existingApp(ctx, want); err == nil && ok {
			return s.alreadyBound(ctx, meta.App, want)
		}
		return bindErr("a skill for %s is named %s", meta.App, want)
	}
	if b, err := s.q.GetSkillApp(ctx, slug); err == nil && b.Package != meta.App {
		return bindErr("%s is already the skill for %s, whose name is the same; %s cannot have a skill of its own", slug, b.Package, meta.App)
	}
	return nil
}

func (s *Service) alreadyBound(ctx context.Context, pkg, slug string) error {
	what := ""
	if b, err := s.q.GetSkillApp(ctx, slug); err == nil && b.State != StateActive {
		what = " (" + b.State + " while " + stateWhy(b.State) + ")"
	}
	fns, _ := s.q.ListSkillFunctions(ctx, slug)
	names := make([]string, 0, len(fns))
	for _, f := range fns {
		names = append(names, f.Name)
	}
	list := "none yet"
	if len(names) > 0 {
		list = strings.Join(names, ", ")
	}
	return bindErr("%s already has the skill %s%s; save your change there (skills_save with app %s). Its functions: %s", pkg, slug, what, pkg, list)
}

func stateWhy(state string) string {
	if state == StateHeld {
		return "the app's signing key changed"
	}
	return "the app is not installed"
}

// bindingWarnings is advice that does not stop a save: a new skill without an app whose hosts
// another skill already reaches should most likely extend that skill.
func (s *Service) bindingWarnings(ctx context.Context, slug string, meta Meta) []scripthost.Problem {
	if meta.App != "" || len(meta.Hosts) == 0 {
		return nil
	}
	if _, exists, _ := s.existingApp(ctx, slug); exists {
		return nil
	}
	rows, err := s.q.ListSkills(ctx)
	if err != nil {
		return nil
	}
	var out []scripthost.Problem
	for _, r := range rows {
		if r.Slug == slug {
			continue
		}
		var m Meta
		if json.Unmarshal([]byte(r.Meta), &m) != nil {
			continue
		}
		for _, h := range meta.Hosts {
			if slices.Contains(m.Hosts, h) {
				out = append(out, scripthost.Problem{File: "index.ts", Line: 1, Column: 1, Severity: scripthost.SeverityWarning, Message: fmt.Sprintf("%s is already used by %s; extend that skill", h, r.Slug)})
				break
			}
		}
	}
	return out
}

// CheckFor is Check for the skill named slug: the binding rule included.
func (s *Service) CheckFor(ctx context.Context, slug string, files scripthost.Files) (Meta, []scripthost.FnSpec, error) {
	meta, fns, err := s.Check(ctx, files)
	if err != nil {
		return meta, fns, err
	}
	return meta, fns, s.checkBinding(ctx, slug, meta, fns)
}

// CheckProblemsFor is CheckProblems for the skill named slug: binding errors and warnings included.
func (s *Service) CheckProblemsFor(ctx context.Context, slug string, files scripthost.Files) (Meta, []scripthost.FnSpec, []CodeProblem, error) {
	meta, fns, problems, err := s.CheckProblems(ctx, files)
	if err != nil {
		return meta, fns, problems, err
	}
	var extra []scripthost.Problem
	if berr := s.checkBinding(ctx, slug, meta, fns); berr != nil {
		err = berr
		extra = append(extra, scripthost.Problem{File: "index.ts", Line: 1, Column: 1, Severity: scripthost.SeverityError, Message: problemText(berr)})
	} else {
		extra = s.bindingWarnings(ctx, slug, meta)
	}
	if len(extra) == 0 {
		return meta, fns, problems, err
	}
	all := make([]scripthost.Problem, 0, len(problems)+len(extra))
	for _, p := range problems {
		all = append(all, scripthost.Problem{File: p.File, Line: p.Line, Column: p.Column, Severity: p.Severity, Message: p.Message})
	}
	return meta, fns, numbered(append(all, extra...)), err
}

// bind records meta.app as the binding of slug; the code stays the source of truth.
func (s *Service) bind(ctx context.Context, slug string, meta Meta) error {
	if meta.App == "" {
		if err := s.q.DeleteSkillApp(ctx, slug); err != nil {
			return ErrStorage
		}
		return nil
	}
	if owner, ok, err := s.skillOfApp(ctx, meta.App); err != nil || ok && owner != slug {
		return err
	}
	if err := s.q.BindSkillApp(ctx, db.BindSkillAppParams{Slug: slug, Package: meta.App, ChangedAt: s.now().Unix()}); err != nil {
		return ErrStorage
	}
	return nil
}

// SlugFor is the slug a tool call names: the app's when app is given (a slug given too must be
// that one), else slug itself.
func SlugFor(slug, app string) (string, error) {
	if app == "" {
		if slug == "" {
			return "", bindErr("pass app (the package of the app the skill is for) or, for a skill that drives no app, slug")
		}
		return slug, nil
	}
	if !agenttools.ValidPackage(app) {
		return "", fmt.Errorf("%w: app is not a package name", ErrInvalid)
	}
	want := AppSlug(app)
	if slug != "" && slug != want {
		return "", bindErr("a skill for %s is named %s, not %s", app, want, slug)
	}
	return want, nil
}
