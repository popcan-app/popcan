package skills

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/schedule"
	"github.com/popcan-app/popcan/internal/scripthost"
)

const (
	// CallerSource runs a source of a widget module on its schedule.
	CallerSource = "source"
	// CallerCheck makes the daily call that shows a service still works.
	CallerCheck = "check"

	MaxSources = 16
	// MaxSourceData is what a source may answer; the views read it on every drawing.
	MaxSourceData = 256 << 10
	maxWorkHosts  = 20
)

var aroundTime = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// SourceResult is what a run of a source left: its data, or why it failed and the class of that failure.
type SourceResult struct {
	Slug, Name, Tree string
	// Run is the run that answered, so that its end is not kept twice.
	Run   string
	Spec  scripthost.SourceSpec
	Data  json.RawMessage
	Err   error
	Class string
}

// Sources keeps what sources answer and gives it to the views of their module (internal/sources).
type Sources interface {
	Keep(ctx context.Context, r SourceResult)
	Frame(ctx context.Context, slug, tree string, specs map[string]scripthost.SourceSpec) map[string]any
}

// SetSources is called once, before anything runs.
func (s *Service) SetSources(k Sources) { s.sources.Store(&k) }

func (s *Service) keeper() Sources {
	if k := s.sources.Load(); k != nil {
		return *k
	}
	return nil
}

// EverySpec is the schedule.ParseEvery text of a source.
func EverySpec(src scripthost.SourceSpec) string {
	switch {
	case src.Around != "":
		return src.Every + " around " + src.Around
	case src.Window != "":
		return src.Every + " window " + src.Window
	}
	return src.Every
}

// checkWork checks the sources and actions of widget modules: their schedule, and hosts within meta.hosts.
func checkWork(meta Meta, fns []scripthost.FnSpec) error {
	n := 0
	for _, f := range fns {
		if f.Source == nil && f.Action == nil {
			continue
		}
		bad := func(why string) error {
			return fmt.Errorf("%w: %s: %s", ErrInvalid, truncate(f.Name, 64), why)
		}
		var hosts []string
		switch {
		case f.View != nil || f.Source != nil && f.Action != nil:
			return bad("a function is one of a view, a source and an action")
		case f.Source != nil:
			if n++; n > MaxSources {
				return fmt.Errorf("%w: more than %d sources", ErrInvalid, MaxSources)
			}
			if why := checkSource(*f.Source); why != "" {
				return bad(why)
			}
			if len(f.Params) > 0 && string(f.Params) != "null" {
				return bad("a source takes no parameters")
			}
			hosts = f.Source.Hosts
		default:
			if f.Action.Pays != slices.Contains(f.Risk, "pays") {
				return bad("pays and the risk pays go together")
			}
			hosts = f.Action.Hosts
		}
		if len(hosts) > maxWorkHosts {
			return bad(fmt.Sprintf("at most %d hosts", maxWorkHosts))
		}
		for _, h := range hosts {
			if !coveredHost(meta.Hosts, h) {
				return bad(truncate(h, 64) + " is not in meta.hosts")
			}
		}
		if len(hosts) > 0 && !slices.Contains(f.Needs, "net") {
			return bad(`a function that reaches hosts needs "net"`)
		}
	}
	return nil
}

func checkSource(src scripthost.SourceSpec) string {
	e, err := schedule.ParseEvery(EverySpec(src))
	switch {
	case err != nil || src.Every == "" || src.Around != "" && !aroundTime.MatchString(src.Around) || src.Window != "" && src.Window != "service":
		return "every is one of 10m, 15m, 30m, hourly, 2h, 6h, daily and weekly, with around HH:MM or window service for daily and weekly"
	case e.Period() < schedule.MinSourceGap:
		return "a source runs at most every 10 minutes"
	case int(e.Period().Minutes()) != src.Minutes:
		return "its minutes are not those of its period"
	case src.Retry != "transient" && src.Retry != "none":
		return `retry is "transient" or "none"`
	}
	return ""
}

// workHosts are the hosts a run of f may reach: those of the grant, narrowed by a source's or an action's own.
func workHosts(f scripthost.FnSpec, granted []string) []string {
	var own []string
	switch {
	case f.Source != nil:
		own = f.Source.Hosts
	case f.Action != nil:
		own = f.Action.Hosts
	default:
		return granted
	}
	return slices.DeleteFunc(slices.Clone(own), func(h string) bool { return !coveredHost(granted, h) })
}

// coveredHost says whether the host patterns pats reach every host h names, h being a host or a *. pattern itself.
func coveredHost(pats []string, h string) bool {
	return slices.ContainsFunc(pats, func(p string) bool {
		switch {
		case p == h || p == "*":
			return true
		case strings.HasPrefix(h, "*."):
			return strings.HasPrefix(p, "*.") && strings.HasSuffix(h[1:], "."+p[2:])
		}
		return fetch.MatchHost(p, h)
	})
}

// workParams are what the runner gives a source ({config}) or an action ({config, input}).
func (s *Service) workParams(ctx context.Context, slug string, sk Skill, f scripthost.FnSpec, params json.RawMessage) (json.RawMessage, error) {
	if f.Source == nil && f.Action == nil {
		return params, nil
	}
	in := map[string]any{"config": s.workConfig(ctx, slug, sk)}
	if f.Action != nil {
		in["input"] = params
	}
	out, err := json.Marshal(in)
	if err != nil {
		return nil, fmt.Errorf("%w: params", ErrInvalid)
	}
	return out, nil
}

// workConfig is the settings the module's views name, with what the owner set over their defaults.
func (s *Service) workConfig(ctx context.Context, slug string, sk Skill) map[string]any {
	out := map[string]any{}
	for _, f := range sk.Functions {
		for name := range viewConfig(f.FnSpec) {
			out[name] = nil
		}
	}
	all, err := s.settingsOf(ctx, slug, sk.Meta, sk.Functions)
	if err != nil {
		all = settingsIn(sk.Meta, specsOf(sk.Functions))
	}
	for _, x := range all {
		if _, ok := out[x.Name]; ok {
			out[x.Name] = x.Value
		}
	}
	return out
}

// configSet is what the owner set for the settings a view names; the view has the defaults itself.
func (s *Service) configSet(ctx context.Context, slug string, f scripthost.FnSpec) (json.RawMessage, error) {
	config := viewConfig(f)
	if len(config) == 0 {
		return nil, nil
	}
	set, err := s.settingValues(ctx, slug)
	if err != nil {
		return nil, err
	}
	maps.DeleteFunc(set, func(name string, v any) bool {
		def, ok := config[name]
		return !ok || settingFits(settingKind(def), v) != ""
	})
	if len(set) == 0 {
		return nil, nil
	}
	return json.Marshal(set)
}

// SourceConfig names the settings the sources of a module read, so that they run again when the owner changes them.
func (s *Service) SourceConfig(ctx context.Context, sk Skill) string {
	set, _ := s.settingValues(ctx, sk.Slug)
	b, _ := json.Marshal([]any{s.workConfig(ctx, sk.Slug, sk), set})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:12])
}

// keepSource hands what a run of a source answered to the keeper; a draft or a dry run keeps nothing.
func (s *Service) keepSource(ctx context.Context, slug string, g Grant, h Hooks, out json.RawMessage, err error, class string) {
	k := s.keeper()
	if k == nil || g.Function.Source == nil || h.Draft || h.DryRun || errors.Is(err, ErrWaiting) {
		return
	}
	if errors.Is(err, scripthost.ErrUnavailable) {
		class = ClassTransient
	}
	k.Keep(context.WithoutCancel(ctx), SourceResult{Slug: slug, Name: g.Function.Name, Tree: g.Skill.TreeHash, Run: h.RunID, Spec: *g.Function.Source, Data: out, Err: err, Class: class})
}

// sourceFrame is what useSource reads in a render: the data of every source of the module.
func (s *Service) sourceFrame(ctx context.Context, slug string, sk Skill) map[string]any {
	specs := map[string]scripthost.SourceSpec{}
	for _, f := range sk.Functions {
		if f.Source != nil {
			specs[f.Name] = *f.Source
		}
	}
	k := s.keeper()
	if k == nil || len(specs) == 0 {
		return nil
	}
	return k.Frame(ctx, slug, sk.TreeHash, specs)
}
