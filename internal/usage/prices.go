package usage

import (
	"errors"
	"slices"
	"strings"
)

var ErrPrices = errors.New("usage: invalid price list")

const (
	TTL5m = "5m"
	TTL1h = "1h"

	MaxTokens         = 1 << 40
	MaxPriceLines     = 100
	MaxPriceText      = 4096
	MaxPricePerMTok   = 10_000 * micro
	micro             = 1_000_000
	perMTok           = 1_000_000
	maxPriceFraction  = 6
	maxPriceModelName = 80
)

type Price struct {
	Model        string `json:"model"`
	Name         string `json:"name,omitempty"`
	Input        int64  `json:"input"`
	Output       int64  `json:"output"`
	CacheRead    int64  `json:"cacheRead"`
	CacheWrite5m int64  `json:"cacheWrite5m"`
	CacheWrite1h int64  `json:"cacheWrite1h"`
	Custom       bool   `json:"custom"`
}

func usd(dollars, cents int64) int64 { return dollars*micro + cents*micro/100 }

func anthropic(model, name string, input, output, read int64) Price {
	return Price{Model: model, Name: name, Input: input, Output: output, CacheRead: read, CacheWrite5m: input * 5 / 4, CacheWrite1h: input * 2}
}

var builtinPrices = []Price{
	anthropic("claude-fable-5-2", "Claude Fable 5.2", usd(8, 0), usd(40, 0), usd(0, 20)),
	anthropic("claude-fable-5-1", "Claude Fable 5.1", usd(10, 0), usd(50, 0), usd(0, 25)),
	anthropic("claude-fable-5", "Claude Fable 5", usd(10, 0), usd(50, 0), usd(1, 0)),
	anthropic("claude-opus-5-6", "Claude Opus 5.6", usd(4, 0), usd(20, 0), usd(0, 20)),
	anthropic("claude-opus-5-5", "Claude Opus 5.5", usd(4, 0), usd(20, 0), usd(0, 20)),
	anthropic("claude-opus-5", "Claude Opus 5", usd(5, 0), usd(25, 0), usd(0, 50)),
	anthropic("claude-opus-4-8", "Claude Opus 4.8", usd(5, 0), usd(25, 0), usd(0, 50)),
	anthropic("claude-opus-4-7", "Claude Opus 4.7", usd(5, 0), usd(25, 0), usd(0, 50)),
	anthropic("claude-opus-4-6", "Claude Opus 4.6", usd(5, 0), usd(25, 0), usd(0, 50)),
	anthropic("claude-opus-4-5", "Claude Opus 4.5", usd(5, 0), usd(25, 0), usd(0, 50)),
	anthropic("claude-sonnet-5-6", "Claude Sonnet 5.6", usd(2, 0), usd(10, 0), usd(0, 10)),
	anthropic("claude-sonnet-5-5", "Claude Sonnet 5.5", usd(2, 0), usd(10, 0), usd(0, 10)),
	anthropic("claude-sonnet-5", "Claude Sonnet 5", usd(2, 0), usd(10, 0), usd(0, 20)),
	anthropic("claude-sonnet-4-6", "Claude Sonnet 4.6", usd(3, 0), usd(15, 0), usd(0, 30)),
	anthropic("claude-haiku-5-5", "Claude Haiku 5.5", usd(0, 10), usd(0, 50), usd(0, 1)),
	anthropic("claude-haiku-4-5", "Claude Haiku 4.5", usd(1, 0), usd(5, 0), usd(0, 10)),
}

func BuiltinPrices() []Price { return slices.Clone(builtinPrices) }

func ParsePrices(text string) ([]Price, error) {
	if len(text) > MaxPriceText {
		return nil, ErrPrices
	}
	out := []Price{}
	n := 0
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if n++; n > MaxPriceLines {
			return nil, ErrPrices
		}
		f := strings.Fields(line)
		if len(f) < 3 || len(f) > 6 || !validModel(f[0]) {
			return nil, ErrPrices
		}
		vals := make([]int64, len(f)-1)
		for i, s := range f[1:] {
			v, ok := parseDollars(s)
			if !ok {
				return nil, ErrPrices
			}
			vals[i] = v
		}
		p := Price{Model: f[0], Input: vals[0], Output: vals[1], CacheRead: vals[0] / 10, CacheWrite5m: vals[0] * 5 / 4, CacheWrite1h: vals[0] * 2, Custom: true}
		if len(vals) > 2 {
			p.CacheRead = vals[2]
		}
		if len(vals) > 3 {
			p.CacheWrite5m = vals[3]
		}
		if len(vals) > 4 {
			p.CacheWrite1h = vals[4]
		}
		if i := slices.IndexFunc(out, func(x Price) bool { return x.Model == p.Model }); i >= 0 {
			out[i] = p
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

func validModel(s string) bool {
	if s == "" || len(s) > maxPriceModelName {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.', r == ':', r == '/', r == '@':
		default:
			return false
		}
	}
	return true
}

func parseDollars(s string) (int64, bool) {
	s = strings.TrimPrefix(s, "$")
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" && frac == "" || len(whole) > 5 || len(frac) > maxPriceFraction {
		return 0, false
	}
	var v int64
	for _, r := range whole {
		if r < '0' || r > '9' {
			return 0, false
		}
		v = v*10 + int64(r-'0')
	}
	v *= micro
	scale := int64(micro / 10)
	for _, r := range frac {
		if r < '0' || r > '9' {
			return 0, false
		}
		v += int64(r-'0') * scale
		scale /= 10
	}
	if v > MaxPricePerMTok {
		return 0, false
	}
	return v, true
}

func MergePrices(custom []Price) []Price {
	out := BuiltinPrices()
	for _, c := range custom {
		if i := slices.IndexFunc(out, func(x Price) bool { return x.Model == c.Model }); i >= 0 {
			c.Name = out[i].Name
			out[i] = c
			continue
		}
		out = append(out, c)
	}
	slices.SortStableFunc(out, func(a, b Price) int { return strings.Compare(a.Model, b.Model) })
	return out
}

func lookup(prices []Price, model string) (Price, bool) {
	i := slices.IndexFunc(prices, func(p Price) bool { return p.Model == model })
	if i < 0 {
		return Price{}, false
	}
	return prices[i], true
}

func (p Price) Cost(input, output, read, written int64, ttl string) (cost, saved int64) {
	write := p.CacheWrite5m
	if ttl == TTL1h {
		write = p.CacheWrite1h
	}
	cost = per(input, p.Input) + per(output, p.Output) + per(read, p.CacheRead) + per(written, write)
	saved = per(read, p.Input-p.CacheRead) - per(written, write-p.Input)
	return cost, saved
}

func per(tokens, price int64) int64 {
	tokens = min(max(tokens, 0), MaxTokens)
	return tokens/perMTok*price + tokens%perMTok*price/perMTok
}
