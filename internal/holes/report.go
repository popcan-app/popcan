package holes

import (
	"cmp"
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/npmget"
)

const (
	SeverityCritical = "critical"
	SeverityHigh     = "high"
	SeverityMedium   = "medium"
	SeverityLow      = "low"
	SeverityUnknown  = "unknown"

	StateOpen      = "open"
	StateQuiet     = "quiet"
	StateNone      = "none"
	StateUnchecked = "unchecked"

	DoUpdate  = "update"
	DoVersion = "version"
	DoRemove  = "remove"
	DoWait    = "wait"

	ProblemAway   = "away"
	ProblemAnswer = "answer"
	ProblemThings = "things"
)

var severities = []string{SeverityCritical, SeverityHigh, SeverityMedium, SeverityLow, SeverityUnknown}

// Hole is a known hole of one package of a thing.
type Hole struct {
	ID        string   `json:"id"`
	Aliases   []string `json:"aliases" doc:"The other names of the same hole"`
	Ecosystem string   `json:"ecosystem"`
	Package   string   `json:"package"`
	Version   string   `json:"version" doc:"The one that is installed"`
	Pinned    bool     `json:"pinned" doc:"The thing names this package itself; otherwise another package brought it"`
	Severity  string   `json:"severity" enum:"critical,high,medium,low,unknown"`
	Attacked  bool     `json:"attacked" doc:"It is on CISA's public list of holes that are used in attacks"`
	Malicious bool     `json:"malicious" doc:"The package itself was made to do harm"`
	Fixed     string   `json:"fixed,omitempty" doc:"The version that closes it; missing when none is known"`
	Urgent    bool     `json:"urgent" doc:"It deserves a notice: used in attacks, malicious, or critical with a version that closes it"`
	Title     string   `json:"title,omitempty" doc:"What the database says, in its words. Text from elsewhere, to be shown as text only"`
	Link      string   `json:"link" doc:"Its page in the public database"`
}

// HoleThing is something Popcan runs, with the known holes of its packages.
type HoleThing struct {
	Kind      string   `json:"kind" doc:"popcan, skill, service, widget or page; other kinds may follow"`
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	State     string   `json:"state" enum:"open,quiet,none,unchecked" doc:"open has a hole that deserves a notice, quiet only others, none has no known one. unchecked has none that is known, but not every package was compared"`
	Packages  int      `json:"packages" doc:"How many were compared"`
	Unchecked int      `json:"unchecked" doc:"How many were not, because the database has not answered yet"`
	Private   int      `json:"private" doc:"How many are not asked about because they come from a registry of the owner"`
	NotRead   []string `json:"notRead" doc:"Parts whose packages are not known, so nothing is said about them"`
	Checked   int64    `json:"checked" doc:"When the oldest of the answers came; 0 without any"`
	Holes     []Hole   `json:"holes" doc:"The most urgent first"`
	Away      bool     `json:"away" doc:"The owner put the notice away. It comes back only for a new hole"`
	Do        string   `json:"do,omitempty" enum:"update,version,remove,wait" doc:"update: a new version of Popcan closes them. version: a newer version of a package does. remove: take the package out. wait: no version closes them yet"`
	Chat      string   `json:"chat,omitempty" doc:"The agent's chat that got the task"`
}

type HolesReport struct {
	On      bool        `json:"on" doc:"The setting holes.check"`
	Looking bool        `json:"looking"`
	Checked int64       `json:"checked" doc:"When everything was compared last; 0 before the first time"`
	Tried   int64       `json:"tried"`
	Problem string      `json:"problem,omitempty" enum:"away,answer,things" doc:"Why the last try did not finish: the database did not answer, answered something else, or a list of packages could not be read. The answers from before stay"`
	Attacks int64       `json:"attacks" doc:"From when the list of holes used in attacks is; 0 before the first time or when nothing was found to compare it with"`
	Things  []HoleThing `json:"things"`
}

type key struct{ ecosystem, name, version string }

func keyOf(p Package) key { return key{p.Ecosystem, p.Name, p.Version} }

type answer struct {
	found []found
	at    int64
}

// kept is everything the last looks left.
type kept struct {
	answers  map[key]answer
	texts    map[string]known
	modified map[string]string
	attacked map[string]bool
	state    struct {
		checked, tried, attacks int64
		problem                 string
	}
}

func (s *Service) kept(ctx context.Context) (kept, error) {
	k := kept{answers: map[key]answer{}, texts: map[string]known{}, modified: map[string]string{}, attacked: map[string]bool{}}
	rows, err := s.o.Q.HoleAnswers(ctx)
	if err != nil {
		return k, err
	}
	for _, r := range rows {
		a := answer{at: r.AskedAt}
		if json.Unmarshal([]byte(r.Found), &a.found) == nil {
			k.answers[key{r.Ecosystem, r.Name, r.Version}] = a
		}
	}
	texts, err := s.o.Q.HolesKnown(ctx)
	if err != nil {
		return k, err
	}
	for _, r := range texts {
		var x known
		if json.Unmarshal([]byte(r.Doc), &x) == nil {
			k.texts[r.ID], k.modified[r.ID] = x, r.Modified
		}
	}
	st, err := s.o.Q.HolesState(ctx)
	if err != nil {
		return k, err
	}
	k.state.checked, k.state.tried, k.state.attacks, k.state.problem = st.CheckedAt, st.TriedAt, st.AttacksAt, st.Problem
	var list []string
	_ = json.Unmarshal([]byte(st.Attacked), &list)
	for _, id := range list {
		k.attacked[id] = true
	}
	return k, nil
}

func (s *Service) things(ctx context.Context) ([]Thing, error) {
	var out []Thing
	for _, src := range s.o.Sources {
		ts, err := src.Things(ctx)
		if err != nil {
			return nil, err
		}
		out = append(out, ts...)
	}
	return out, nil
}

// Report is what is known now of everything there is. It reaches no network.
func (s *Service) Report(ctx context.Context) (HolesReport, error) {
	k, err := s.kept(ctx)
	if err != nil {
		return HolesReport{}, err
	}
	out := HolesReport{On: s.on(ctx), Checked: k.state.checked, Tried: k.state.tried, Attacks: k.state.attacks, Problem: k.state.problem, Things: []HoleThing{}}
	s.mu.Lock()
	out.Looking = s.busy || s.wanted
	s.mu.Unlock()
	things, err := s.things(ctx)
	if err != nil {
		return HolesReport{}, err
	}
	marks, err := s.marked(ctx)
	if err != nil {
		return HolesReport{}, err
	}
	for _, t := range things {
		x := k.thing(t)
		m := marks[thingKey{t.Kind, t.ID}]
		x.Chat = m.chat
		x.Away = x.State == StateOpen && len(fresh(x, m.away)) == 0
		out.Things = append(out.Things, x)
	}
	slices.SortStableFunc(out.Things, func(a, b HoleThing) int { return cmp.Compare(rank(a.State), rank(b.State)) })
	return out, nil
}

func rank(state string) int {
	return slices.Index([]string{StateOpen, StateQuiet, StateUnchecked, StateNone}, state)
}

func (k kept) thing(t Thing) HoleThing {
	out := HoleThing{Kind: t.Kind, ID: t.ID, Name: t.Name, NotRead: append([]string{}, t.NotRead...), Holes: []Hole{}}
	for _, p := range t.Packages {
		if p.Private {
			out.Private++
			continue
		}
		a, ok := k.answers[keyOf(p)]
		if !ok {
			out.Unchecked++
			continue
		}
		out.Packages++
		if out.Checked == 0 || a.at < out.Checked {
			out.Checked = a.at
		}
		out.Holes = append(out.Holes, k.holes(p, a.found)...)
	}
	slices.SortStableFunc(out.Holes, func(a, b Hole) int {
		return cmp.Or(later(a.Urgent, b.Urgent), later(a.Attacked, b.Attacked), cmp.Compare(slices.Index(severities, a.Severity), slices.Index(severities, b.Severity)), strings.Compare(a.Package, b.Package), strings.Compare(a.ID, b.ID))
	})
	switch {
	case slices.ContainsFunc(out.Holes, func(h Hole) bool { return h.Urgent }):
		out.State = StateOpen
	case len(out.Holes) > 0:
		out.State = StateQuiet
	case out.Unchecked+out.Private+len(out.NotRead) > 0 || out.Packages == 0:
		out.State = StateUnchecked
	default:
		out.State = StateNone
	}
	out.Do = todo(out)
	return out
}

func later(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	}
	return 1
}

func todo(t HoleThing) string {
	hs := urgent(t)
	if len(hs) == 0 {
		hs = t.Holes
	}
	closes := slices.ContainsFunc(hs, func(h Hole) bool { return h.Fixed != "" })
	switch {
	case len(hs) == 0:
		return ""
	case t.Kind == KindPopcan:
		return DoUpdate
	case slices.ContainsFunc(hs, func(h Hole) bool { return h.Malicious }):
		return DoRemove
	case closes:
		return DoVersion
	}
	return DoWait
}

func urgent(t HoleThing) []Hole {
	var out []Hole
	for _, h := range t.Holes {
		if h.Urgent {
			out = append(out, h)
		}
	}
	return out
}

// holes joins what is one hole under several names: OSV lists the same one as GO- and as GHSA-.
func (k kept) holes(p Package, fs []found) []Hole {
	var groups [][]known
	for _, f := range fs {
		x, ok := k.texts[f.ID]
		if !ok {
			x = known{ID: f.ID}
		}
		if x.Withdrawn {
			continue
		}
		group := []known{x}
		groups = slices.DeleteFunc(groups, func(g []known) bool {
			same := slices.ContainsFunc(g, func(y known) bool { return sameHole(x, y) })
			if same {
				group = append(group, g...)
			}
			return same
		})
		groups = append(groups, group)
	}
	out := make([]Hole, 0, len(groups))
	for _, g := range groups {
		out = append(out, k.hole(p, g))
	}
	return out
}

func names(k known) []string { return append([]string{k.ID}, k.Aliases...) }

func sameHole(a, b known) bool {
	return slices.ContainsFunc(names(a), func(n string) bool { return slices.Contains(names(b), n) })
}

func (k kept) hole(p Package, g []known) Hole {
	slices.SortFunc(g, func(a, b known) int {
		return cmp.Or(cmp.Compare(family(a.ID), family(b.ID)), strings.Compare(a.ID, b.ID))
	})
	h := Hole{ID: g[0].ID, Ecosystem: p.Ecosystem, Package: p.Name, Version: p.Version, Pinned: p.Pinned, Severity: SeverityUnknown, Aliases: []string{}, Link: "https://osv.dev/vulnerability/" + g[0].ID}
	for _, x := range g {
		h.Title = cmp.Or(h.Title, x.Title)
		h.Malicious = h.Malicious || x.malicious()
		h.Fixed = newest(p.Ecosystem, h.Fixed, x.fixed(p))
		for _, s := range append([]string{x.Severity}, severitiesOf(x, p)...) {
			if s != "" && slices.Index(severities, s) < slices.Index(severities, h.Severity) {
				h.Severity = s
			}
		}
		for _, n := range names(x) {
			h.Attacked = h.Attacked || k.attacked[n]
			if n != h.ID {
				h.Aliases = append(h.Aliases, n)
			}
		}
	}
	slices.Sort(h.Aliases)
	h.Aliases = slices.Compact(h.Aliases)
	h.Urgent = h.Attacked || h.Malicious || h.Severity == SeverityCritical && h.Fixed != ""
	return h
}

func severitiesOf(k known, p Package) []string {
	var out []string
	for _, a := range k.Affected {
		if a.Ecosystem == p.Ecosystem && a.Name == p.Name {
			out = append(out, a.Severity)
		}
	}
	return out
}

func family(id string) int {
	for i, p := range []string{"MAL-", "GHSA-", "CVE-"} {
		if strings.HasPrefix(id, p) {
			return i
		}
	}
	return 3
}

// plain is what a version may be made of when its order is not known. It reaches a task of an agent.
var plain = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+~_-]{0,63}$`)

// fixed is the version that closes the hole for an installed one, empty when the database names none that is certain.
func (k known) fixed(p Package) string {
	var all, in []string
	v, comparable := version(p.Ecosystem, p.Version)
	for _, a := range k.Affected {
		if a.Ecosystem != p.Ecosystem || a.Name != p.Name {
			continue
		}
		for _, s := range a.Spans {
			all = append(all, s.Fixed)
			from, okFrom := version(p.Ecosystem, s.From)
			to, okTo := version(p.Ecosystem, s.Fixed)
			if comparable && okFrom && okTo && from.Compare(v) <= 0 && v.Compare(to) < 0 {
				in = append(in, s.Fixed)
			}
		}
	}
	switch {
	case len(in) > 0:
		out := ""
		for _, f := range in {
			out = newest(p.Ecosystem, out, f)
		}
		return out
	case !comparable && len(all) == 1 && plain.MatchString(all[0]):
		return all[0]
	}
	return ""
}

// version reads a version of the ecosystems whose order is known here. OSV writes 0 for the first one there ever was.
func version(ecosystem, s string) (npmget.Version, bool) {
	if ecosystem != NPM && ecosystem != Go {
		return npmget.Version{}, false
	}
	if s == "0" {
		s = "0.0.0-0"
	}
	v, err := npmget.ParseVersion(strings.TrimPrefix(s, "v"))
	return v, err == nil
}

func newest(ecosystem, a, b string) string {
	if a == "" || b == "" {
		return cmp.Or(a, b)
	}
	x, okX := version(ecosystem, a)
	y, okY := version(ecosystem, b)
	if okX && okY && x.Compare(y) < 0 {
		return b
	}
	return a
}
