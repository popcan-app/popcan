package skills

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/scripthost"
)

// AppsError lists calls that move to an app the skill does not declare.
type AppsError struct {
	Problems []scripthost.Problem
}

func (e *AppsError) Error() string {
	return "skills: " + e.Problems[0].Message
}

func (e *AppsError) Unwrap() error { return ErrInvalid }

// runApps is what a run holds besides its display: the skill's app, meta.apps and the
// packages of the function's apps: and appdata: needs.
func runApps(m Meta, needs []string) []string {
	out := slices.Clone(m.Apps)
	if agenttools.ValidPackage(m.App) {
		out = append(out, m.App)
	}
	for _, n := range needs {
		pkg, ok := strings.CutPrefix(n, "apps:")
		if !ok {
			pkg, ok = strings.CutPrefix(n, "appdata:")
		}
		if ok && agenttools.ValidPackage(pkg) {
			out = append(out, pkg)
		}
	}
	return sortedSet(out)
}

// Lease is what a run of ref takes before it starts: the apps of runApps and the device
// resources the skill's code uses.
func (s *Service) Lease(ctx context.Context, ref string) (apps, resources []string, err error) {
	slug, fn, err := ParseRef(ref)
	if err != nil {
		return nil, nil, err
	}
	sk, err := s.Get(ctx, slug)
	if err != nil {
		return nil, nil, err
	}
	i := slices.IndexFunc(sk.Functions, func(f Function) bool { return f.Name == fn })
	if i < 0 {
		return nil, nil, ErrNotFound
	}
	return runApps(sk.Meta, sk.Functions[i].Needs), slices.Clone(sk.Meta.Uses), nil
}

// awayErr keeps only the error that says nothing about the code.
func awayErr(err error) error {
	if errors.Is(err, scripthost.ErrUnavailable) {
		return err
	}
	return nil
}

func (s *Service) lintApps(ctx context.Context, files scripthost.Files, meta *Meta, fns []scripthost.FnSpec) error {
	checks, err := s.host.Checks(ctx, files)
	if err := awayErr(err); err != nil {
		return err
	}
	needs := slices.Clone(meta.Needs)
	for _, f := range fns {
		needs = append(needs, f.Needs...)
	}
	allowed := runApps(*meta, needs)
	var ps []scripthost.Problem
	for _, c := range checks {
		switch c.Kind {
		case scripthost.CheckUses:
			meta.Uses = append(meta.Uses, c.Name)
		case scripthost.CheckApp:
			if c.Name != "" && !slices.Contains(allowed, c.Name) {
				call := c.Args["call"]
				if call == "launch" {
					call = "devices.launch"
				}
				ps = append(ps, scripthost.Problem{File: c.File, Line: max(c.Line, 1), Column: 1, Severity: scripthost.SeverityError, Message: fmt.Sprintf("%s: %s is not in meta.apps", call, strconv.Quote(c.Name))})
			}
		}
	}
	meta.Uses = sortedSet(meta.Uses)
	if len(meta.Uses) == 0 {
		meta.Uses = nil
	}
	if len(ps) > 0 {
		return &AppsError{Problems: scripthost.SortProblems(ps)}
	}
	return nil
}

// appScope is what the app switching functions of one run may reach.
type appScope struct {
	apps []string
	// policy is that of the run's requests: a page of its hosts opens in the browser without the browser in apps.
	policy  func(ctx context.Context) fetch.Policy
	any     bool
	display int
	profile int
}

func (a appScope) allow(pkg string) error {
	if !agenttools.ValidPackage(pkg) {
		return errArgs
	}
	if !a.any && !slices.Contains(a.apps, pkg) {
		return fmt.Errorf("%w: %s is not in meta.apps", scripthost.ErrCapability, pkg)
	}
	return nil
}

func (a appScope) allowOpen(ctx context.Context, o agenttools.Open) error {
	err := a.allow(o.Target())
	if err == nil || a.policy == nil || (agenttools.Open{URI: o.URI, Action: o.Action}).Target() != agenttools.Browser || o.Target() != agenttools.Browser || o.Type != "" || !agenttools.ValidNavigateURL(o.URI) {
		return err
	}
	u, bad := url.Parse(o.URI)
	if bad != nil || u.Scheme != "https" {
		return fmt.Errorf("%w; without it devices.open takes only https pages of meta.hosts", err)
	}
	p := a.policy(ctx)
	if why := fetch.Blocked(p, u.Hostname()); why != "" {
		return withCause(fmt.Errorf("%w: devices.open: %s", scripthost.ErrCapability, why), fetch.ErrBlocked)
	}
	if why := fetch.Denial(p, u.Hostname()); why != "" {
		return fmt.Errorf("%w: devices.open: %s", scripthost.ErrCapability, why)
	}
	return nil
}

const withAppJS = `function (pkg, f) {
  var m = this, prev = m.__enter(pkg), done = function () { m.__leave(pkg, prev) };
  var r;
  try { r = f(); } catch (e) { done(); throw e; }
  if (r && typeof r.then === "function") return r.then(function (v) { done(); return v }, function (e) { done(); throw e });
  done();
  return r;
}`

const atomicJS = `function (f) {
  var m = this, done = function () { m.__atomic(false) };
  m.__atomic(true);
  var r;
  try { r = f(); } catch (e) { done(); throw e; }
  if (r && typeof r.then === "function") return r.then(function (v) { done(); return v }, function (e) { done(); throw e });
  done();
  return r;
}`

func switchModule(sw agenttools.Switcher, a appScope) scripthost.Module {
	act := func(f func(ctx context.Context, args []any) (any, error)) scripthost.Func {
		return scripthost.Func{Need: "devices.control", Mutates: true, Call: func(ctx context.Context, args []any) (any, error) {
			if sw == nil {
				return nil, toolErr(agenttools.ErrUnavailable)
			}
			v, err := f(ctx, args)
			return v, toolErr(err)
		}}
	}
	open := func(ctx context.Context, pkg string) error {
		return sw.Open(ctx, a.display, agenttools.Open{Package: pkg, Profile: a.profile})
	}
	return scripthost.Module{
		"withApp": {Need: "devices.control", Mutates: true, JS: withAppJS},
		"atomic":  {Need: "devices.control", JS: atomicJS},
		"__enter": act(func(ctx context.Context, args []any) (any, error) {
			pkg, err := str(args, 0)
			if err != nil {
				return nil, err
			}
			if err := a.allow(pkg); err != nil {
				return nil, err
			}
			prev, err := sw.TopApp(ctx, a.display)
			if err != nil {
				return nil, err
			}
			return prev, open(ctx, pkg)
		}),
		"__leave": act(func(ctx context.Context, args []any) (any, error) {
			pkg, _ := str(args, 0)
			prev, _ := str(args, 1)
			if back := prev != "" && prev != pkg && (a.any || slices.Contains(a.apps, prev)); !back {
				return nil, nil
			}
			return nil, open(ctx, prev)
		}),
		"switchTo": act(func(ctx context.Context, args []any) (any, error) {
			pkg, err := str(args, 0)
			if err != nil {
				return nil, err
			}
			if err := a.allow(pkg); err != nil {
				return nil, err
			}
			return nil, open(ctx, pkg)
		}),
		"open": act(func(ctx context.Context, args []any) (any, error) {
			uri, err := str(args, 0)
			if err != nil {
				return nil, err
			}
			o := agenttools.Open{Profile: a.profile}
			if len(args) > 1 && args[1] != nil {
				if err := into(args, 1, &o); err != nil {
					return nil, err
				}
			}
			o.URI = uri
			if !o.Valid() || o.Target() == "" {
				return nil, errArgs
			}
			if err := a.allowOpen(ctx, o); err != nil {
				return nil, err
			}
			return nil, sw.Open(ctx, a.display, o)
		}),
		"paste": act(func(ctx context.Context, args []any) (any, error) {
			text, err := str(args, 1)
			if err != nil || len(text) > 4096 {
				return nil, errArgs
			}
			return nil, sw.Paste(ctx, optNum(args, 0), text)
		}),
		"__atomic": {Need: "devices.control", Call: func(ctx context.Context, args []any) (any, error) {
			if sw == nil {
				return nil, toolErr(agenttools.ErrUnavailable)
			}
			on, _ := argAt(args, 0).(bool)
			if !on {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
				defer cancel()
			}
			return nil, toolErr(sw.Atomic(ctx, on))
		}},
	}
}
