package devicesapi

import (
	"slices"
	"sync"
	"time"
)

const (
	paceFloor     = 300_000
	paceLate      = 120 * time.Millisecond
	paceRising    = 40 * time.Millisecond
	paceOverdue   = 250 * time.Millisecond
	paceFull      = 600 * time.Millisecond
	paceEarly     = 60 * time.Millisecond
	paceFirstOwed = time.Second
	paceHold      = time.Second
	paceMarkEvery = 100 * time.Millisecond
	paceMarks     = 64
	paceWindow    = time.Second
	paceBaseFor   = 15 * time.Second
	paceQuiet     = 5
	paceStep      = 2
	paceTryFirst  = 5
	paceTryMost   = 120
	paceTrusted   = 3
)

type paceMark struct {
	id   int64
	at   time.Duration
	owed time.Duration
	sent int64
}

type paceArrival struct {
	at   time.Duration
	sent int64
}

// pace chooses the bit rate a line carries, from marks that the viewer sends back after the frames before them.
type pace struct {
	mu        sync.Mutex
	top, rate int

	id       int64
	marked   time.Duration
	pending  []paceMark
	arrivals []paceArrival
	sent     int64
	owed     time.Duration
	owedAt   time.Duration

	known     bool
	heard     bool
	early     bool
	base, old time.Duration
	baseAt    time.Duration
	lag       time.Duration
	lateRun   int
	lost      bool
	paused    bool

	behind bool
	cutAt  time.Duration
	limit  int
	try    int
	tried  int

	calm      int
	calmAt    time.Duration
	calmBytes int64
}

func newPace(top int) *pace {
	return &pace{top: top, rate: top, limit: top, try: paceTryFirst, cutAt: -paceHold}
}

func (p *pace) first(now time.Duration) int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.mark(now)
}

func (p *pace) mark(now time.Duration) int64 {
	if len(p.pending) >= paceMarks {
		return 0
	}
	p.id++
	p.marked = now
	p.pending = append(p.pending, paceMark{id: p.id, at: now, owed: p.owed, sent: p.sent})
	return p.id
}

// frame counts a frame on its way and answers with the mark to send after it, or 0. What a line of exactly the
// chosen rate would still owe is no lateness: a keyframe is many times larger than the frames around it.
func (p *pace) frame(now time.Duration, size int) int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sent += int64(size)
	p.calmBytes += int64(size)
	p.owed = max(p.owed-(now-p.owedAt), 0) + time.Duration(size)*8*time.Second/time.Duration(p.rate)
	first, most := p.sent == int64(size), paceOverdue
	if !p.heard {
		most = paceFirstOwed
	}
	p.owed, p.owedAt = min(p.owed, most), now
	if !first && now-p.marked < paceMarkEvery {
		return 0
	}
	return p.mark(now)
}

// full says that frames must wait until everything on its way has arrived, for more would only come later still.
func (p *pace) full(now time.Duration) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.paused && p.known && len(p.pending) > 0 {
		p.early = !p.heard && p.overdue(now) > paceEarly
		p.paused = p.early || now-p.pending[0].at-p.least() > paceFull
	}
	return p.paused
}

func (p *pace) overdue(now time.Duration) time.Duration {
	return now - p.pending[0].at - p.least() - p.pending[0].owed
}

func (p *pace) dropped() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lost = true
}

// answered takes a mark that came back, and says whether frames may go on after full.
func (p *pace) answered(now time.Duration, id int64) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := slices.IndexFunc(p.pending, func(m paceMark) bool { return m.id == id })
	if i < 0 {
		return false
	}
	m := p.pending[i]
	p.pending = slices.Delete(p.pending, 0, i+1)
	p.heard = p.heard || m.sent > 0
	p.arrivals = append(p.arrivals, paceArrival{at: now, sent: m.sent})
	for len(p.arrivals) > 2 && now-p.arrivals[1].at >= paceWindow {
		p.arrivals = slices.Delete(p.arrivals, 0, 1)
	}
	d := now - m.at
	switch {
	case !p.known:
		p.known, p.base, p.old, p.baseAt = true, d, d, now
	case now-p.baseAt > paceBaseFor:
		p.old, p.base, p.baseAt = p.base, d, now
	default:
		p.base = min(p.base, d)
	}
	p.lag = max(d-p.least()-m.owed, 0)
	if p.lag > paceLate {
		p.lateRun++
	} else {
		p.lateRun = 0
	}
	if !p.paused || len(p.pending) > 0 {
		return false
	}
	// A first frame that is a little late may only have met a hiccup.
	hiccup := p.early && p.lag <= paceOverdue
	p.paused, p.early, p.lag, p.lateRun, p.owed = false, false, 0, 0, 0
	if !hiccup && p.rate > p.carried()*17/20 {
		p.lost, p.cutAt = true, now-paceHold
	}
	return true
}

func (p *pace) least() time.Duration { return min(p.base, p.old) }

func (p *pace) carried() int {
	if len(p.arrivals) < 2 {
		return p.rate
	}
	a, b := p.arrivals[0], p.arrivals[len(p.arrivals)-1]
	if b.at-a.at < paceWindow/4 {
		return p.rate
	}
	return int(float64(b.sent-a.sent) * 8 / (b.at - a.at).Seconds())
}

// decide answers with the bit rate to use from now on.
func (p *pace) decide(now time.Duration) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	late := p.lost || p.lateRun >= 2
	if p.known && len(p.pending) > 0 {
		late = late || p.overdue(now) > paceOverdue
	}
	p.lost = false
	if late || p.lag > paceLate {
		p.calm, p.calmAt, p.calmBytes = 0, now, 0
		if late && now-p.cutAt >= paceHold {
			p.lateRun = 0
			p.cut(now)
		}
		return p.rate
	}
	p.behind = false
	if took := now - p.calmAt; took >= time.Second {
		switch {
		case p.lag >= paceRising:
		case float64(p.calmBytes)*8 >= float64(p.rate)/2*took.Seconds():
			p.calm += paceQuiet
		default:
			p.calm++
		}
		p.calmAt, p.calmBytes = now, 0
	}
	p.rise()
	return p.rate
}

func (p *pace) cut(now time.Duration) {
	carried := p.carried()
	if p.behind && p.rate < carried*3/4 {
		return
	}
	floor := min(paceFloor, p.top)
	fits := max(min(carried, p.rate), p.rate*2/5)
	if !p.behind {
		p.limit, p.tried, p.try = p.top, 0, min(p.try*2, paceTryMost)
	}
	p.behind, p.cutAt = true, now
	p.limit = max(min(p.limit, fits*17/20), floor)
	p.rate = max(fits*3/5, floor)
}

func (p *pace) rise() {
	if p.rate >= p.top {
		if p.calm >= p.try*paceQuiet {
			p.try, p.limit = paceTryFirst, p.top
		}
		return
	}
	need := paceStep
	switch {
	case p.rate < p.limit:
	case p.tried == 0:
		need = p.try
	default:
		need = 2 * paceStep
	}
	if p.calm < need*paceQuiet {
		return
	}
	p.calm = 0
	next := min(p.rate*5/4, p.top)
	switch {
	case p.rate < p.limit:
		p.rate = min(next, p.limit)
	default:
		p.rate, p.limit = next, next
		if p.tried++; p.tried >= paceTrusted {
			p.try = paceTryFirst
		}
	}
}
