package usage

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/contracts/bundle"

	"github.com/popcan-app/popcan/internal/store/db"
)

// table holds the prices of one moment: the owner's, those of popcan.app and the built-in ones, in this order.
type table struct {
	own       []ownPrice
	published bundle.Models
	fetchedAt int64
	now       time.Time
	invalid   bool
}

type priced struct {
	model  bundle.Model
	price  bundle.Price
	origin string
}

func (s *Service) table(ctx context.Context) table {
	t := table{now: s.now()}
	if s.cfg.Prices != nil {
		own, err := parsePrices(s.cfg.Prices(ctx))
		t.own, t.invalid = own, err != nil
	}
	if s.cfg.Models != nil {
		if m, at, ok := s.cfg.Models(ctx); ok {
			t.published, t.fetchedAt = m, at
		}
	}
	return t
}

// known finds a model by any of its names. The built-in list may know a name that popcan.app leaves out.
func (t table) known(name string) (listed, builtin bundle.Model) {
	listed, found := t.published.Find(name)
	builtin, held := builtinModels.Find(name)
	switch {
	case held && !found:
		listed, _ = t.published.Find(builtin.ID)
	case found && !held:
		builtin, _ = builtinModels.Find(listed.ID)
	}
	return listed, builtin
}

func (t table) ownOf(names ...string) (bundle.Price, bool) {
	for _, n := range names {
		if i := slices.IndexFunc(t.own, func(p ownPrice) bool { return p.model == n }); i >= 0 {
			return bundle.Price{Rates: t.own[i].rates}, true
		}
	}
	return bundle.Price{}, false
}

func (t table) named(name string) (priced, bool) {
	listed, builtin := t.known(name)
	m := listed
	if m.ID == "" {
		m = builtin
	}
	if m.ID == "" {
		m = bundle.Model{ID: name}
	}
	names := slices.Concat([]string{name}, namesOf(m), builtin.Aliases)
	if p, ok := t.ownOf(names...); ok {
		return priced{m, p, OriginOwn}, true
	}
	if p, ok := listed.PriceAt(t.now); ok {
		return priced{m, p, OriginPublished}, true
	}
	if p, ok := builtin.PriceAt(t.now); ok {
		return priced{m, p, OriginBuiltin}, true
	}
	return priced{model: m}, false
}

// find knows that Antigravity puts the level of thinking behind the name of a model.
func (t table) find(provider, name string) (priced, bool) {
	p, ok := t.named(name)
	if ok || provider != bundle.ConnectionAntigravity {
		return p, ok
	}
	if i := strings.LastIndexByte(name, '-'); i > 0 && slices.Contains(bundle.Levels(), name[i+1:]) {
		return t.named(name[:i])
	}
	return p, false
}

// all lists every model with a price, by maker and name. What only the owner knows comes last.
func (t table) all() []priced {
	out := []priced{}
	seen := map[string]bool{}
	add := func(name string) {
		if seen[name] {
			return
		}
		p, ok := t.named(name)
		if !ok || seen[p.model.ID] {
			return
		}
		for _, n := range namesOf(p.model) {
			seen[n] = true
		}
		out = append(out, p)
	}
	for _, list := range [][]bundle.Model{t.published.List, builtinModels.List} {
		for _, m := range list {
			add(m.ID)
		}
	}
	for _, o := range t.own {
		add(o.model)
	}
	slices.SortStableFunc(out, func(a, b priced) int {
		if (a.model.Maker == "") != (b.model.Maker == "") {
			return strings.Compare(b.model.Maker, a.model.Maker)
		}
		if c := strings.Compare(a.model.Maker, b.model.Maker); c != 0 {
			return c
		}
		return strings.Compare(a.model.ID, b.model.ID)
	})
	return out
}

func (p priced) shown(name string) Price {
	r := p.price.Rates
	read, write := orInput(r.CacheRead, r.Input), orInput(r.CacheWrite, r.Input)
	return Price{
		Model: name, Name: p.model.Name, Input: r.Input, Output: r.Output, CacheRead: read, CacheWrite5m: write,
		CacheWrite1h: orInput(r.CacheWrite1h, write), Custom: p.origin == OriginOwn, Origin: p.origin,
	}
}

func orInput(rate *int64, input int64) int64 {
	if rate == nil {
		return input
	}
	return *rate
}

// request is the cost of one request with the prices its size asks for, and what the cache saved of it.
func request(p bundle.Price, input, output, read, written int64, ttl string) (cost, saved int64) {
	t := bundle.Tokens{Input: input + read + written, CacheRead: read, Output: output}
	if ttl == TTL1h {
		t.CacheWrite1h = written
	} else {
		t.CacheWrite = written
	}
	cost, ok := p.Cost(t)
	if !ok {
		return 0, 0
	}
	plain, ok := p.Cost(bundle.Tokens{Input: t.Input, Output: output})
	if !ok {
		return cost, 0
	}
	return cost, plain - cost
}

// sum is the cost of tokens of several requests. Nobody knows how large each was, so the prices for large ones stay out.
func sum(p bundle.Price, input, output, read, written int64, ttl string) int64 {
	cost, _ := request(bundle.Price{Rates: p.Rates}, input, output, read, written, ttl)
	return cost
}

func (t table) report(rows []db.SumUsageRow) []Price {
	out := []Price{}
	seen := map[string]bool{}
	for _, p := range t.all() {
		seen[p.model.ID] = true
		out = append(out, p.shown(p.model.ID))
	}
	for _, r := range rows {
		if r.Kind != KindModel || seen[r.Model] {
			continue
		}
		if p, ok := t.find(r.Subject, r.Model); ok {
			seen[r.Model] = true
			out = append(out, p.shown(r.Model))
		}
	}
	slices.SortStableFunc(out, func(a, b Price) int { return strings.Compare(a.Model, b.Model) })
	return out
}
