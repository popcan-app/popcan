package usage

import (
	"errors"
	"slices"
	"strings"

	"github.com/popcan-app/contracts/bundle"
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
	maxPriceFraction  = 6
	maxPriceModelName = 80
)

// Price is what one name costs, in micro-dollars per million tokens. A missing price of the cache is filled with that of input.
type Price struct {
	Model        string `json:"model"`
	Name         string `json:"name,omitempty"`
	Input        int64  `json:"input"`
	Output       int64  `json:"output"`
	CacheRead    int64  `json:"cacheRead"`
	CacheWrite5m int64  `json:"cacheWrite5m"`
	CacheWrite1h int64  `json:"cacheWrite1h"`
	Custom       bool   `json:"custom"`
	Origin       string `json:"origin,omitempty" enum:"own,published,builtin"`
}

type ownPrice struct {
	model string
	rates bundle.Rates
}

func parsePrices(text string) ([]ownPrice, error) {
	if len(text) > MaxPriceText {
		return nil, ErrPrices
	}
	out := []ownPrice{}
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
		p := ownPrice{model: f[0], rates: bundle.Rates{Input: vals[0], Output: vals[1]}}
		for i, to := range []**int64{&p.rates.CacheRead, &p.rates.CacheWrite, &p.rates.CacheWrite1h} {
			if len(vals) > i+2 {
				*to = &vals[i+2]
			}
		}
		if i := slices.IndexFunc(out, func(x ownPrice) bool { return x.model == p.model }); i >= 0 {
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
