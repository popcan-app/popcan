package netdata

import (
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/traffic"
)

const (
	missFlush = 10 * time.Second
	maxMisses = 1024
)

type missKey struct {
	kind string
	uid  int
	dst  string
}

type misses struct {
	mu sync.Mutex
	m  map[missKey]int
}

func (m *misses) init() { m.m = map[missKey]int{} }

func (p *Plane) miss(kind string, uid int, dst string) {
	p.misses.mu.Lock()
	defer p.misses.mu.Unlock()
	k := missKey{kind, uid, dst}
	if _, ok := p.misses.m[k]; !ok && len(p.misses.m) >= maxMisses {
		k.dst = ""
	}
	if p.misses.m[k] < 1<<20 {
		p.misses.m[k]++
	}
}

func (p *Plane) flushMisses() {
	p.misses.mu.Lock()
	keys := make([]missKey, 0, len(p.misses.m))
	for k := range p.misses.m {
		keys = append(keys, k)
	}
	counts := p.misses.m
	p.misses.m = map[missKey]int{}
	p.misses.mu.Unlock()
	slices.SortFunc(keys, func(a, b missKey) int {
		if c := strings.Compare(a.kind, b.kind); c != 0 {
			return c
		}
		if a.uid != b.uid {
			return a.uid - b.uid
		}
		return strings.Compare(a.dst, b.dst)
	})
	now := p.now()
	for _, k := range keys {
		p.o.Emit(traffic.Event{Miss: &traffic.Miss{Kind: k.kind, UID: k.uid, Dst: k.dst, Count: counts[k], Time: now}})
	}
}

func (p *Plane) flushLoop() {
	t := time.NewTicker(missFlush)
	defer t.Stop()
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-t.C:
			p.tick()
		}
	}
}

func (p *Plane) tick() {
	p.flushMisses()
	p.retryListeners()
	p.recheckTimed()
}

func (p *Plane) generation() uint64 {
	if st := p.cur.Load(); st != nil {
		return st.cfg.Generation
	}
	return 0
}

func (p *Plane) emitHealth(part string, up bool, errCode string, gen uint64) {
	p.o.Emit(traffic.Event{Health: &traffic.Health{Part: part, Up: up, Error: errCode, Generation: gen, Time: p.now()}})
}

func (p *Plane) setHealth(part string, up bool, errCode string) {
	p.healthMu.Lock()
	state := errCode
	if up {
		state = "up:" + errCode
	}
	prev, seen := p.health[part]
	p.health[part] = state
	p.healthMu.Unlock()
	if !seen || prev != state {
		p.emitHealth(part, up, errCode, p.generation())
	}
}

func (p *Plane) emitPart(part string) {
	p.healthMu.Lock()
	state := p.health[part]
	p.healthMu.Unlock()
	code, up := strings.CutPrefix(state, "up:")
	p.emitHealth(part, up, code, p.generation())
}

func (p *Plane) egressHealth(up bool, errCode string) {
	v := int32(1)
	if !up {
		v = 2
	}
	if p.egressUp.Swap(v) != v {
		p.emitHealth("egress", up, errCode, p.generation())
	}
}
