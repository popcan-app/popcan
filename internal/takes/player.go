package takes

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

var (
	ErrDiverged = errors.New("takes: the run left the take")
	ErrEnd      = errors.New("takes: the take ends here")
)

const (
	kindCall  = "call"
	kindCheck = "check"
	kindSkip  = "skip"

	maxShown = 160
)

// Player answers one replay. Its methods may be called from several goroutines.
type Player struct {
	mu       sync.Mutex
	take     Take
	mode     Mode
	mutates  func(name string, args json.RawMessage) bool
	used     []bool
	pos      int // in Follow the next call, in Loose the first after the last one that had to come in order
	nowAt    int
	answered int
	diverged string
	ended    bool
	asked    []Call
}

func NewPlayer(t Take, mode Mode, mutates func(name string, args json.RawMessage) bool) *Player {
	calls := make([]Call, 0, len(t.Calls))
	for _, c := range t.Calls {
		if c.Kind != kindCall || !Local(c.Name) {
			calls = append(calls, c)
		}
	}
	t.Calls = calls
	return &Player{take: t, mode: mode, mutates: mutates, used: make([]bool, len(calls))}
}

func show(kind, name string, args json.RawMessage) string {
	switch kind {
	case kindCheck:
		return fmt.Sprintf("checkpoint(%q)", name)
	case kindSkip:
		return fmt.Sprintf("the skipped step %q", name)
	case "":
		return "the end of the function"
	}
	s := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(string(args)), "["), "]")
	if r := []rune(s); len(r) > maxShown {
		s = string(r[:maxShown]) + "…"
	}
	return name + "(" + s + ")"
}

func (p *Player) leave(i int, kind, name string, args json.RawMessage) error {
	want := "the end of the take"
	if i < len(p.take.Calls) {
		c := p.take.Calls[i]
		want = show(c.Kind, c.Name, c.Args)
	}
	p.diverged = fmt.Sprintf("at call %d: recorded %s, got %s", i+1, want, show(kind, name, args))
	return ErrDiverged
}

func (p *Player) ordered(c Call) bool {
	return c.Kind != kindCall || p.mutates(c.Name, c.Args)
}

// nextOrdered is the next call that has to come in its order.
func (p *Player) nextOrdered() int {
	for i := p.pos; i < len(p.take.Calls); i++ {
		if p.ordered(p.take.Calls[i]) {
			return i
		}
	}
	return len(p.take.Calls)
}

func (p *Player) Next(kind, name string, args json.RawMessage) (Call, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.diverged != "" {
		return Call{}, ErrDiverged
	}
	if p.ended {
		return Call{}, ErrEnd
	}
	if p.mode == Follow {
		return p.follow(kind, name, args)
	}
	if kind == kindCall && !p.mutates(name, args) {
		return p.read(name, args)
	}
	i := p.nextOrdered()
	if i == len(p.take.Calls) {
		return Call{}, p.over(kind, name, args)
	}
	c := p.take.Calls[i]
	if c.Kind != kind || c.Name != name || kind == kindCall && !sameValue(c.Args, args) {
		return Call{}, p.leave(i, kind, name, args)
	}
	p.take1(i)
	p.pos = i + 1
	return c, nil
}

func (p *Player) take1(i int) {
	if !p.used[i] {
		p.used[i] = true
		p.answered++
	}
}

func (p *Player) over(kind, name string, args json.RawMessage) error {
	if kind == kindCall && name == p.take.StoppedBefore {
		p.ended = true
		return ErrEnd
	}
	return p.leave(len(p.take.Calls), kind, name, args)
}

func (p *Player) follow(kind, name string, args json.RawMessage) (Call, error) {
	if p.pos == len(p.take.Calls) {
		return Call{}, p.over(kind, name, args)
	}
	c := p.take.Calls[p.pos]
	if c.Kind != kind || c.Name != name {
		return Call{}, p.leave(p.pos, kind, name, args)
	}
	p.take1(p.pos)
	p.pos++
	c.Args = args
	p.asked = append(p.asked, c)
	return c, nil
}

// read answers a call that changes nothing: the next recorded answer between the changes around it, else the last one before,
// else the first one after.
func (p *Player) read(name string, args json.RawMessage) (Call, error) {
	same := func(i int) bool {
		c := p.take.Calls[i]
		return c.Kind == kindCall && c.Name == name && sameValue(c.Args, args)
	}
	at, end := -1, p.nextOrdered()
	for i := p.pos; i < end && at < 0; i++ {
		if !p.used[i] && same(i) {
			at = i
		}
	}
	for i := end - 1; i >= 0 && at < 0; i-- {
		if same(i) {
			at = i
		}
	}
	for i := end; i < len(p.take.Calls) && at < 0; i++ {
		if same(i) {
			at = i
		}
	}
	if at < 0 {
		p.diverged = "no recorded answer to " + show(kindCall, name, args)
		return Call{}, ErrDiverged
	}
	p.take1(at)
	return p.take.Calls[at], nil
}

// Skips gives the result of a step the recorded run took over from an earlier one.
func (p *Player) Skips(name string) (json.RawMessage, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := p.pos
	if p.mode != Follow {
		i = p.nextOrdered()
	}
	if p.diverged != "" || i >= len(p.take.Calls) || p.take.Calls[i].Kind != kindSkip || p.take.Calls[i].Name != name {
		return nil, false
	}
	p.take1(i)
	p.pos = i + 1
	p.asked = append(p.asked, p.take.Calls[i])
	return p.take.Calls[i].Result, true
}

func (p *Player) Now() time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.take.Now) == 0 {
		on, err := time.Parse(time.DateOnly, p.take.On)
		if err != nil {
			on = time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
		}
		return on.Add(9 * time.Hour)
	}
	t := p.take.Now[min(p.nowAt, len(p.take.Now)-1)]
	p.nowAt++
	return time.Unix(0, t).UTC()
}

// End says how the replay went. After Follow it gives the take with what the code asked and returned.
func (p *Player) End(returns json.RawMessage, failed error) (Result, Take) {
	p.mu.Lock()
	defer p.mu.Unlock()
	next := p.nextOrdered()
	if p.mode == Follow {
		next = p.pos
	}
	res := Result{Calls: p.answered, Of: len(p.take.Calls)}
	made := map[string]bool{}
	for i, c := range p.take.Calls {
		made[c.Name] = made[c.Name] || p.used[i]
	}
	for _, name := range slices.Sorted(maps.Keys(made)) {
		if !made[name] {
			res.Unused = append(res.Unused, name)
		}
	}
	switch {
	case p.diverged != "":
	case p.ended:
	case failed != nil:
		res.Error = failed.Error()
	case next < len(p.take.Calls):
		_ = p.leave(next, "", "", nil)
	case p.answered == 0 && len(p.take.Calls) > 0:
		p.diverged = "the code asked for nothing that was recorded"
	case p.take.StoppedBefore != "":
		p.diverged = "the code never came to " + p.take.StoppedBefore
	case p.mode == Loose && !sameValue(p.take.Returns, returns):
		res.Error = "it returns something else than the take: " + Difference(p.take.Returns, returns)
	}
	res.Diverged = p.diverged
	res.OK = res.Diverged == "" && res.Error == ""
	if p.mode != Follow || !res.OK {
		return res, Take{}
	}
	out := p.take
	out.Calls = append([]Call{}, p.asked...)
	if !p.ended {
		out.Returns = returns
	}
	return res, out
}

// Difference names the first place where two values differ.
func Difference(want, got json.RawMessage) string {
	a, _ := decode(want)
	b, _ := decode(got)
	return difference("$", a, b)
}

func difference(at string, a, b any) string {
	switch x := a.(type) {
	case map[string]any:
		if y, ok := b.(map[string]any); ok {
			for _, k := range sortedKeys(x, y) {
				if d := difference(at+"."+k, x[k], y[k]); d != "" {
					return d
				}
			}
			return ""
		}
	case []any:
		if y, ok := b.([]any); ok {
			if len(x) != len(y) {
				return fmt.Sprintf("%s has %d entries instead of %d", at, len(y), len(x))
			}
			for i := range x {
				if d := difference(fmt.Sprintf("%s[%d]", at, i), x[i], y[i]); d != "" {
					return d
				}
			}
			return ""
		}
	default:
		if a == b {
			return ""
		}
	}
	return at
}
