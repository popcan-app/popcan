package usage

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/contracts/bundle"
	"github.com/popcan-app/contracts/contractstest"
)

func at(v int64) *int64 { return &v }

func TestParsePrices(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []ownPrice
		err  bool
	}{
		{name: "empty", text: "", want: []ownPrice{}},
		{name: "comments", text: "# local\n\n", want: []ownPrice{}},
		{name: "two values", text: "local-llm 0 0", want: []ownPrice{{model: "local-llm"}}},
		{name: "a missing price of the cache stays unknown", text: "m 1 2 0.1", want: []ownPrice{{"m", bundle.Rates{Input: 1_000_000, Output: 2_000_000, CacheRead: at(100_000)}}}},
		{name: "all values", text: "m $4 20 0.2 5.000001 8", want: []ownPrice{{"m", bundle.Rates{Input: 4_000_000, Output: 20_000_000, CacheRead: at(200_000), CacheWrite: at(5_000_001), CacheWrite1h: at(8_000_000)}}}},
		{name: "last wins", text: "m 1 1\nm 2 2", want: []ownPrice{{"m", bundle.Rates{Input: 2_000_000, Output: 2_000_000}}}},
		{name: "too few", text: "m 1", err: true},
		{name: "too many", text: "m 1 2 3 4 5 6", err: true},
		{name: "negative", text: "m -1 2", err: true},
		{name: "exponent", text: "m 1e3 2", err: true},
		{name: "seven decimals", text: "m 0.0000001 2", err: true},
		{name: "too expensive", text: "m 10001 2", err: true},
		{name: "bad model", text: "m<script> 1 2", err: true},
		{name: "dot only", text: "m . 2", err: true},
		{name: "too long", text: strings.Repeat("#", MaxPriceText+1), err: true},
		{name: "too many lines", text: strings.Repeat("m 1 1\n", MaxPriceLines+1), err: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := parsePrices(c.text)
			if (err != nil) != c.err {
				t.Fatalf("err = %v", err)
			}
			if !c.err && !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func prices(t *testing.T, own string, published *bundle.Models, day string) table {
	t.Helper()
	now, err := time.Parse(time.DateOnly, day)
	if err != nil {
		t.Fatal(err)
	}
	list, err := parsePrices(own)
	if err != nil {
		t.Fatal(err)
	}
	out := table{own: list, now: now}
	if published != nil {
		out.published = *published
	}
	return out
}

func TestWhosePriceHolds(t *testing.T) {
	published := contractstest.Models(1)
	published.List = append(published.List, bundle.Model{
		Maker: "google", ID: "gemini-9-pro", Name: "Gemini 9 Pro", Prices: []bundle.Price{{From: "2026-12-01", Rates: bundle.Rates{Input: 7_000_000}}},
	}, bundle.Model{
		Maker: "anthropic", ID: "claude-opus-5-6", Name: "Claude Opus 5.6", Prices: []bundle.Price{{From: "2026-12-20", Rates: bundle.Rates{Input: 9_000_000}}},
	}, bundle.Model{
		Maker: "example", ID: "example-next", Name: "Example Next", Prices: []bundle.Price{{From: "2027-06-01", Rates: bundle.Rates{Input: 1}}},
	})
	cases := []struct {
		name, own, provider, model, day string
		without                         bool
		origin                          string
		input                           int64
	}{
		{name: "own before published", own: "example-large 1 1", model: "example-large", origin: OriginOwn, input: 1_000_000},
		{name: "own by the name of the model, used by another", own: "example-large 1 1", model: "example-large-20261101", origin: OriginOwn, input: 1_000_000},
		{name: "own by another name", own: "example-large-20261101 1 1", model: "example-large", origin: OriginOwn, input: 1_000_000},
		{name: "own before built-in", own: "claude-haiku-4-5 3 3", model: "claude-haiku-4.5", without: true, origin: OriginOwn, input: 3_000_000},
		{name: "own of nobody's model", own: "local 0 0", model: "local", origin: OriginOwn},
		{name: "published", model: "example-large", origin: OriginPublished, input: 2_000_000},
		{name: "published before built-in", model: "claude-opus-5-6", origin: OriginPublished, input: 9_000_000},
		{name: "the built-in list knows a name the published one lacks", model: "claude-opus-5.6", origin: OriginPublished, input: 9_000_000},
		{name: "built-in until the published price starts", model: "claude-opus-5-6", day: "2026-12-19", origin: OriginBuiltin, input: 4_000_000},
		{name: "built-in without a link", model: "claude-opus-5-6", without: true, origin: OriginBuiltin, input: 4_000_000},
		{name: "dated", model: "claude-haiku-4-5-20251001", without: true, origin: OriginBuiltin, input: 1_000_000},
		{name: "the last day of a price", model: "example-large", day: "2026-12-31", origin: OriginPublished, input: 2_000_000},
		{name: "the first day of the next", model: "example-large", day: "2027-01-01", origin: OriginPublished, input: 3_000_000},
		{name: "withdrawn models keep their price", model: "example-old", origin: OriginPublished, input: 500_000},
		{name: "not yet", model: "example-next"},
		{name: "unknown", model: "mystery"},
		{name: "only the family", model: "opus"},
		{name: "Antigravity with a level", provider: "antigravity", model: "gemini-9-pro-high", origin: OriginPublished, input: 7_000_000},
		{name: "Antigravity without", provider: "antigravity", model: "gemini-9-pro", origin: OriginPublished, input: 7_000_000},
		{name: "Antigravity, no level", provider: "antigravity", model: "gemini-9-pro-fast"},
		{name: "a level elsewhere is a name", provider: "gemini", model: "gemini-9-pro-high"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			list, day := published, c.day
			if c.without {
				list = nil
			}
			if day == "" {
				day = "2026-12-30"
			}
			p, ok := prices(t, c.own, list, day).find(c.provider, c.model)
			if ok != (c.origin != "") || p.origin != c.origin || p.price.Input != c.input {
				t.Fatalf("%v %+v", ok, p)
			}
		})
	}
}

func TestCost(t *testing.T) {
	published := contractstest.Models(1)
	cases := []struct {
		name, model            string
		in, out, read, written int64
		ttl                    string
		cost, saved, sum       int64
	}{
		{name: "plain", model: "claude-opus-5-5", in: 1_000_000, out: 100_000, cost: 6_000_000, sum: 6_000_000},
		{name: "read", model: "claude-opus-5-5", read: 1_000_000, cost: 200_000, saved: 3_800_000, sum: 200_000},
		{name: "write 5m", model: "claude-opus-5-5", written: 1_000_000, ttl: TTL5m, cost: 5_000_000, saved: -1_000_000, sum: 5_000_000},
		{name: "write 1h", model: "claude-opus-5-5", written: 1_000_000, ttl: TTL1h, cost: 8_000_000, saved: -4_000_000, sum: 8_000_000},
		{name: "small", model: "claude-opus-5-5", in: 1000, out: 10, cost: 4200, sum: 4200},
		{name: "Fable 5.1 reads for a quarter", model: "claude-fable-5-1", read: 1_000_000, cost: 250_000, saved: 9_750_000, sum: 250_000},
		// 100,000 × 0.10 + 1000 × 0.50
		{name: "Haiku at its limit", model: "claude-haiku-5-5", in: 100_000, out: 1000, cost: 10_500, sum: 10_500},
		// 100,001 × 0.50 + 1000 × 2.50, rounded down; as a sum 100,001 × 0.10 + 1000 × 0.50
		{name: "Haiku above it", model: "claude-haiku-5-5", in: 100_001, out: 1000, cost: 52_500, sum: 10_500},
		// 10,000 × 0.50 + 90,000 × 0.05 + 20,000 × 1.00; without a cache 120,000 × 0.50
		{name: "the cache counts for the limit", model: "claude-haiku-5-5", in: 10_000, read: 90_000, written: 20_000, ttl: TTL1h, cost: 29_500, saved: 30_500, sum: 1000 + 900 + 4000},
		// 100,000 × 2 + 100,000 × 0.20
		{name: "published, up to the limit", model: "example-large", in: 100_000, read: 100_000, cost: 220_000, saved: 180_000, sum: 220_000},
		// The higher step has no price for the cache: 200,001 × 4 + 1000 × 15
		{name: "a missing price of the cache is that of input", model: "example-large", in: 100_001, read: 100_000, out: 1000, cost: 815_004, sum: 230_002},
		{name: "a missing hour is the short time", model: "example-large", written: 100_000, ttl: TTL1h, cost: 250_000, saved: -50_000, sum: 250_000},
		{name: "own without a cache", model: "mine", in: 1000, read: 1000, written: 1000, cost: 6000, sum: 6000},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, ok := prices(t, "mine 2 4", published, "2026-12-30").find("", c.model)
			if !ok {
				t.Fatal("no price")
			}
			cost, saved := request(p.price, c.in, c.out, c.read, c.written, c.ttl)
			if s := sum(p.price, c.in, c.out, c.read, c.written, c.ttl); cost != c.cost || saved != c.saved || s != c.sum {
				t.Fatalf("cost %d saved %d sum %d", cost, saved, s)
			}
		})
	}
}

func TestTheBuiltInTable(t *testing.T) {
	m := builtinModels
	m.Version, m.ChangedAt = 1, contractstest.Epoch()
	m.Sources = contractstest.Models(1).Sources
	m.List = append([]bundle.Model{}, m.List...)
	for i := range m.List {
		p := m.List[i].Prices[0]
		if p.From != "" || *p.CacheWrite*4 != p.Input*5 || *p.CacheWrite1h != p.Input*2 {
			t.Errorf("%s %+v", m.List[i].ID, p)
		}
		p.From = "2026-12-30"
		m.List[i].Prices = []bundle.Price{p}
	}
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestEveryModelIsListedOnce(t *testing.T) {
	published := contractstest.Models(1)
	published.List = append([]bundle.Model{{Maker: "anthropic", ID: "claude-opus-5-6", Name: "Claude Opus 5.6", Prices: []bundle.Price{{From: "2026-12-01"}}}}, published.List...)
	all := prices(t, "example-large-20261101 1 1\nlocal 0 0\nclaude-sonnet-5 1 1", published, "2026-12-30").all()
	origin := map[string]string{}
	for _, p := range all {
		if origin[p.model.ID] != "" {
			t.Errorf("%s twice", p.model.ID)
		}
		origin[p.model.ID] = p.origin
	}
	want := map[string]string{"example-large": OriginOwn, "example-old": OriginPublished, "local": OriginOwn, "claude-sonnet-5": OriginOwn, "claude-opus-5-6": OriginPublished, "claude-opus-5": OriginBuiltin}
	for m, o := range want {
		if origin[m] != o {
			t.Errorf("%s: %q", m, origin[m])
		}
	}
	if len(all) != len(builtinModels.List)+3 || all[len(all)-1].model.ID != "local" {
		t.Fatalf("%d, last %s", len(all), all[len(all)-1].model.ID)
	}
}

func FuzzParsePrices(f *testing.F) {
	for _, s := range []string{"", "m 1 2", "m $4 20 0.2 5 8\n# x\nn 0 0", "m 99999.999999 1", "m .5 5."} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got, err := parsePrices(s)
		if err != nil {
			return
		}
		if len(got) > MaxPriceLines {
			t.Fatal("too many")
		}
		for _, p := range got {
			r := p.rates
			for _, v := range []int64{r.Input, r.Output, orInput(r.CacheRead, 0), orInput(r.CacheWrite, 0), orInput(r.CacheWrite1h, 0)} {
				if v < 0 || v > MaxPricePerMTok {
					t.Fatalf("bad %+v", p)
				}
			}
			cost, _ := request(bundle.Price{Rates: r}, MaxTokens, MaxTokens, MaxTokens, MaxTokens, TTL1h)
			if !validModel(p.model) || cost < 0 || cost == 0 && r.Input > 0 {
				t.Fatalf("bad %+v: %d", p, cost)
			}
		}
	})
}
