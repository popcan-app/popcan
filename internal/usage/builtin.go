package usage

import (
	"slices"
	"strings"

	"github.com/popcan-app/contracts/bundle"
)

func usd(dollars, cents int64) int64 { return dollars*micro + cents*micro/100 }

func anthropicRates(input, output, read int64) bundle.Rates {
	write, hour := input*5/4, input*2
	return bundle.Rates{Input: input, Output: output, CacheRead: &read, CacheWrite: &write, CacheWrite1h: &hour}
}

func anthropic(id, name string, input, output, read int64) bundle.Model {
	m := bundle.Model{
		Maker: "anthropic", ID: id, Name: name, Context: 1_000_000,
		Can:    []string{bundle.CanImages, bundle.CanPDF, bundle.CanThinking, bundle.CanTools},
		Levels: []string{bundle.LevelLow, bundle.LevelMedium, bundle.LevelHigh, bundle.LevelXHigh, bundle.LevelMax},
		Prices: []bundle.Price{{Rates: anthropicRates(input, output, read)}},
	}
	// Copilot writes the version with a dot.
	if i := strings.LastIndex(id, "-"); i > 0 && strings.Count(id, "-") == 3 {
		m.Aliases = []string{id[:i] + "." + id[i+1:]}
	}
	return m
}

func (b builtinModel) model() bundle.Model {
	m := anthropic(b.id, b.name, b.input, b.output, b.read)
	if b.levels != nil {
		m.Levels = b.levels
	}
	if b.context > 0 {
		m.Context = b.context
	}
	if b.dated != "" {
		m.Aliases = append([]string{b.dated}, m.Aliases...)
	}
	if b.above > 0 {
		m.Prices[0].Tiers = []bundle.Tier{{Above: b.above, Rates: b.long}}
	}
	return m
}

type builtinModel struct {
	id, name            string
	input, output, read int64
	levels              []string
	context             int64
	dated               string
	above               int64
	long                bundle.Rates
}

var (
	upToHigh = []string{bundle.LevelLow, bundle.LevelMedium, bundle.LevelHigh}
	noXHigh  = []string{bundle.LevelLow, bundle.LevelMedium, bundle.LevelHigh, bundle.LevelMax}
)

// builtinModels are Anthropic's prices as published on 2026-12-30, for a server that has none from popcan.app.
var builtinModels = func() bundle.Models {
	var out bundle.Models
	for _, b := range []builtinModel{
		{id: "claude-fable-5", name: "Claude Fable 5", input: usd(10, 0), output: usd(50, 0), read: usd(1, 0)},
		{id: "claude-fable-5-1", name: "Claude Fable 5.1", input: usd(10, 0), output: usd(50, 0), read: usd(0, 25)},
		{id: "claude-fable-5-2", name: "Claude Fable 5.2", input: usd(8, 0), output: usd(40, 0), read: usd(0, 20)},
		{id: "claude-haiku-4-5", name: "Claude Haiku 4.5", input: usd(1, 0), output: usd(5, 0), read: usd(0, 10), levels: []string{}, context: 200_000, dated: "claude-haiku-4-5-20251001"},
		{id: "claude-haiku-5-5", name: "Claude Haiku 5.5", input: usd(0, 10), output: usd(0, 50), read: usd(0, 1), above: 100_000, long: anthropicRates(usd(0, 50), usd(2, 50), usd(0, 5))},
		{id: "claude-opus-4-5", name: "Claude Opus 4.5", input: usd(5, 0), output: usd(25, 0), read: usd(0, 50), levels: upToHigh, context: 200_000, dated: "claude-opus-4-5-20251101"},
		{id: "claude-opus-4-6", name: "Claude Opus 4.6", input: usd(5, 0), output: usd(25, 0), read: usd(0, 50), levels: noXHigh},
		{id: "claude-opus-4-7", name: "Claude Opus 4.7", input: usd(5, 0), output: usd(25, 0), read: usd(0, 50)},
		{id: "claude-opus-4-8", name: "Claude Opus 4.8", input: usd(5, 0), output: usd(25, 0), read: usd(0, 50)},
		{id: "claude-opus-5", name: "Claude Opus 5", input: usd(5, 0), output: usd(25, 0), read: usd(0, 50)},
		{id: "claude-opus-5-5", name: "Claude Opus 5.5", input: usd(4, 0), output: usd(20, 0), read: usd(0, 20)},
		{id: "claude-opus-5-6", name: "Claude Opus 5.6", input: usd(4, 0), output: usd(20, 0), read: usd(0, 20)},
		{id: "claude-sonnet-4-6", name: "Claude Sonnet 4.6", input: usd(3, 0), output: usd(15, 0), read: usd(0, 30), levels: noXHigh},
		{id: "claude-sonnet-5", name: "Claude Sonnet 5", input: usd(2, 0), output: usd(10, 0), read: usd(0, 20)},
		{id: "claude-sonnet-5-5", name: "Claude Sonnet 5.5", input: usd(2, 0), output: usd(10, 0), read: usd(0, 10)},
		{id: "claude-sonnet-5-6", name: "Claude Sonnet 5.6", input: usd(2, 0), output: usd(10, 0), read: usd(0, 10)},
	} {
		out.List = append(out.List, b.model())
	}
	return out
}()

func namesOf(m bundle.Model) []string { return slices.Concat([]string{m.ID}, m.Aliases) }
