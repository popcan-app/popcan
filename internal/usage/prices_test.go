package usage

import (
	"strings"
	"testing"
)

func TestParsePrices(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []Price
		err  bool
	}{
		{name: "empty", text: "", want: []Price{}},
		{name: "comments", text: "# local\n\n", want: []Price{}},
		{name: "two values", text: "local-llm 0 0", want: []Price{{Model: "local-llm", Custom: true}}},
		{name: "defaults from input", text: "m 1 2", want: []Price{{Model: "m", Input: 1_000_000, Output: 2_000_000, CacheRead: 100_000, CacheWrite5m: 1_250_000, CacheWrite1h: 2_000_000, Custom: true}}},
		{name: "all values", text: "m $4 20 0.2 5.000001 8", want: []Price{{Model: "m", Input: 4_000_000, Output: 20_000_000, CacheRead: 200_000, CacheWrite5m: 5_000_001, CacheWrite1h: 8_000_000, Custom: true}}},
		{name: "last wins", text: "m 1 1\nm 2 2", want: []Price{{Model: "m", Input: 2_000_000, Output: 2_000_000, CacheRead: 200_000, CacheWrite5m: 2_500_000, CacheWrite1h: 4_000_000, Custom: true}}},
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
			got, err := ParsePrices(c.text)
			if (err != nil) != c.err {
				t.Fatalf("err = %v", err)
			}
			if c.err {
				return
			}
			if len(got) != len(c.want) {
				t.Fatalf("got %+v", got)
			}
			for i := range got {
				if got[i] != c.want[i] {
					t.Fatalf("got %+v, want %+v", got[i], c.want[i])
				}
			}
		})
	}
}

func TestMergePrices(t *testing.T) {
	custom, err := ParsePrices("claude-opus-5-5 3 15\nlocal 0 0")
	if err != nil {
		t.Fatal(err)
	}
	all := MergePrices(custom)
	opus, ok := lookup(all, "claude-opus-5-5")
	if !ok || !opus.Custom || opus.Input != 3_000_000 || opus.Name != "Claude Opus 5.5" {
		t.Fatalf("opus = %+v", opus)
	}
	if l, ok := lookup(all, "local"); !ok || l.Input != 0 {
		t.Fatalf("local = %+v", l)
	}
	for i := 1; i < len(all); i++ {
		if all[i-1].Model > all[i].Model {
			t.Fatal("not sorted")
		}
	}
	if b, _ := lookup(BuiltinPrices(), "claude-opus-5-5"); b.Input != 4_000_000 {
		t.Fatal("builtin table changed by merge")
	}
}

func TestCost(t *testing.T) {
	p, _ := lookup(builtinPrices, "claude-opus-5-5")
	cases := []struct {
		name                   string
		in, out, read, written int64
		ttl                    string
		cost, saved            int64
	}{
		{name: "plain", in: 1_000_000, out: 100_000, cost: 4_000_000 + 2_000_000},
		{name: "read", read: 1_000_000, cost: 200_000, saved: 3_800_000},
		{name: "write 5m", written: 1_000_000, ttl: TTL5m, cost: 5_000_000, saved: -1_000_000},
		{name: "write 1h", written: 1_000_000, ttl: TTL1h, cost: 8_000_000, saved: -4_000_000},
		{name: "small", in: 1000, out: 10, cost: 4000 + 200},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cost, saved := p.Cost(c.in, c.out, c.read, c.written, c.ttl)
			if cost != c.cost || saved != c.saved {
				t.Fatalf("cost %d saved %d", cost, saved)
			}
		})
	}
	if cost, _ := p.Cost(1<<62, 1<<62, 1<<62, 1<<62, TTL1h); cost <= 0 {
		t.Fatalf("huge input overflowed: %d", cost)
	}
}

func FuzzParsePrices(f *testing.F) {
	for _, s := range []string{"", "m 1 2", "m $4 20 0.2 5 8\n# x\nn 0 0", "m 99999.999999 1", "m .5 5."} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got, err := ParsePrices(s)
		if err != nil {
			return
		}
		if len(got) > MaxPriceLines {
			t.Fatal("too many")
		}
		for _, p := range got {
			if !validModel(p.Model) || p.Input < 0 || p.Input > MaxPricePerMTok || p.Output > MaxPricePerMTok || p.CacheWrite1h > 2*MaxPricePerMTok {
				t.Fatalf("bad %+v", p)
			}
			if cost, _ := p.Cost(MaxTokens, MaxTokens, MaxTokens, MaxTokens, TTL1h); cost < 0 {
				t.Fatal("overflow")
			}
		}
	})
}
