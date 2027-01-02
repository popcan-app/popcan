package work

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/slots"
)

var (
	ErrNoLease  = errors.New("work: phone calls need a lease")
	ErrNotFound = errors.New("work: not found")
	ErrEnded    = errors.New("work: ended")
	ErrInvalid  = errors.New("work: invalid request")
)

type Kind string

const (
	KindChat Kind = "chat"
	KindRun  Kind = "run"
	KindTask Kind = "task"
	KindMCP  Kind = "mcp"
)

func (k Kind) slots() slots.Kind {
	switch k {
	case KindChat:
		return slots.KindAgent
	case KindRun:
		return slots.KindRun
	case KindTask:
		return slots.KindTask
	case KindMCP:
		return slots.KindMCP
	}
	return ""
}

const (
	DefaultIdle  = 2 * time.Minute
	RetryAfterMs = 15000
	maxWorks     = 1024
)

type Need struct {
	Display    int
	DisplaySet bool
	Apps       []string
	Resources  []slots.Resource
	Keys       []string
	// Shape asks for a virtual display of this size; it counts only when no display is named.
	Shape slots.Shape
	// Own asks for any display but the main one; it counts only when no display is named.
	Own bool
}

func norm[T ~string](in []T) []T {
	out := slices.Clone(in)
	slices.Sort(out)
	return slices.Compact(out)
}

func (n Need) hasPhone() bool {
	return n.DisplaySet || len(n.Apps) > 0 || len(n.Resources) > 0 || n.Shape != (slots.Shape{}) || n.Own
}

func (n Need) norm() Need {
	ds := n.DisplaySet || n.Display > 0
	return Need{
		Display:    n.Display,
		DisplaySet: ds,
		Apps:       norm(n.Apps),
		Resources:  norm(n.Resources),
		Keys:       norm(n.Keys),
		Shape:      n.Shape,
		Own:        n.Own && !ds,
	}
}

func (n Need) union(m Need) Need {
	out := Need{Keys: norm(append(slices.Clone(n.Keys), m.Keys...)), Shape: cmp.Or(m.Shape, n.Shape)}
	switch {
	case !m.hasPhone():
		out.Display, out.DisplaySet, out.Own = n.Display, n.DisplaySet, n.Own
		out.Apps, out.Resources = slices.Clone(n.Apps), slices.Clone(n.Resources)
	case !n.hasPhone():
		out.Display, out.DisplaySet, out.Own = m.Display, m.DisplaySet, m.Own
		out.Apps, out.Resources = slices.Clone(m.Apps), slices.Clone(m.Resources)
	case m.DisplaySet && n.DisplaySet && n.Display != m.Display, m.Own && n.DisplaySet && n.Display == slots.MainDisplay:
		out.Display, out.DisplaySet, out.Own = m.Display, m.DisplaySet, m.Own
		out.Apps, out.Resources = slices.Clone(m.Apps), slices.Clone(m.Resources)
	default:
		out.DisplaySet = n.DisplaySet || m.DisplaySet
		out.Own = !out.DisplaySet && (n.Own || m.Own)
		if m.DisplaySet {
			out.Display = m.Display
		} else {
			out.Display = n.Display
		}
		out.Apps = norm(append(slices.Clone(n.Apps), m.Apps...))
		out.Resources = norm(append(slices.Clone(n.Resources), m.Resources...))
	}
	return out
}

func (n Need) covers(m Need) bool {
	for _, k := range m.Keys {
		if !slices.Contains(n.Keys, k) {
			return false
		}
	}
	if !m.hasPhone() {
		return true
	}
	if !n.hasPhone() {
		return false
	}
	if m.Own && !n.Own && (!n.DisplaySet || n.Display == slots.MainDisplay) {
		return false
	}
	if m.DisplaySet && (!n.DisplaySet || n.Display != m.Display) {
		return false
	}
	if !m.DisplaySet && m.Shape != (slots.Shape{}) && n.Shape != m.Shape {
		return false
	}
	return subset(n.Apps, m.Apps) && subset(n.Resources, m.Resources)
}

func (n Need) empty() bool { return len(n.Keys) == 0 && !n.hasPhone() }

func subset[T comparable](have, want []T) bool {
	for _, x := range want {
		if !slices.Contains(have, x) {
			return false
		}
	}
	return true
}

type Queued struct {
	Queued       bool          `json:"queued"`
	WaitingFor   []string      `json:"waitingFor"`
	Position     int           `json:"position"`
	HeldBy       *slots.Holder `json:"heldBy,omitempty"`
	HeldFor      string        `json:"heldFor,omitempty"`
	RetryAfterMs int           `json:"retryAfterMs"`
	Work         string        `json:"work,omitempty"`
	Reason       string        `json:"reason,omitempty"`
	// FreeInMs is how long the owner keeps the main screen at most without another touch.
	FreeInMs int64  `json:"freeInMs,omitempty"`
	Next     string `json:"next,omitempty"`
	own      bool
}

func (*Queued) Error() string { return "work: queued for a lease" }

type Recorder func(work, kind string, data any)

type Options struct {
	Slots  *slots.Manager
	Named  *slots.Named
	Now    func() time.Time
	Record Recorder
	Ended  func(work string)
	// Over hears of every work that ended, held or not. A lease that is let go in between is only Ended.
	Over func(work string)
	// Waits hears that a chat's work began or stopped waiting for the phone.
	Waits func(chat string)
	// Granted hears that a work of a chain got the phone, before whoever asked for it does.
	Granted func(w *Work)
	// Ending hears that a work of a chain is over, while it still holds what it held. A lease that is let go in between is
	// not told.
	Ending func(w *Work)
}

type Service struct {
	o Options

	mu    sync.Mutex
	works map[string]*Work
	waits map[string]*pending
}

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Named == nil {
		o.Named = slots.NewNamed(o.Now)
	}
	return &Service{o: o, works: map[string]*Work{}, waits: map[string]*pending{}}
}

type Work struct {
	ID      string
	Kind    Kind
	Owner   string
	Label   string
	Started time.Time
	Idle    time.Duration

	ctx    context.Context
	cancel context.CancelFunc

	acq      sync.Mutex
	mu       sync.Mutex
	lease    *slots.Handle
	named    *slots.NamedHandle
	granted  time.Time
	lastUsed time.Time
	ended    bool
	attached any
	borrows  int
	endLater bool
	chat     string
	chain    string
	// chainChat is the chat of the chain.
	chainChat string
	asked     time.Time
}

func (w *Work) Attached(mk func() any) any {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.attached == nil {
		w.attached = mk()
	}
	return w.attached
}

func (w *Work) Holder() slots.Holder {
	return slots.Holder{Kind: w.Kind.slots(), ID: w.ID, Name: w.Label}
}

func (w *Work) holding() Need {
	var n Need
	if w.named != nil {
		n.Keys = w.named.Keys()
	}
	if w.lease != nil {
		if l, ok := w.lease.Lease(); ok {
			n.Display = l.Display
			n.DisplaySet = true
			n.Apps = norm(l.Apps)
			n.Resources = norm(l.Resources)
		}
	}
	return n
}

type pending struct {
	work   *Work
	need   Need
	since  time.Time
	cancel context.CancelFunc
	done   chan struct{}
	err    error
	waited bool

	mu      sync.Mutex
	ticket  *slots.Ticket
	nticket *slots.NamedTicket
	moved   chan struct{}
}

type ctxKey struct{}

type seat struct {
	mu   sync.Mutex
	w    *Work
	turn bool
}

func (st *seat) get() *Work {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.w
}

func With(ctx context.Context, w *Work) context.Context {
	return context.WithValue(ctx, ctxKey{}, &seat{w: w})
}

func WithTurn(ctx context.Context, w *Work) context.Context {
	return context.WithValue(ctx, ctxKey{}, &seat{w: w, turn: true})
}

func From(ctx context.Context) (*Work, bool) {
	st, ok := ctx.Value(ctxKey{}).(*seat)
	if !ok || st == nil {
		return nil, false
	}
	w := st.get()
	return w, w != nil
}

func (w *Work) Ended() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.ended
}

func (s *Service) Renew(ctx context.Context) (*Work, error) {
	st, ok := ctx.Value(ctxKey{}).(*seat)
	if !ok || st == nil {
		return nil, ErrNoLease
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.w == nil {
		return nil, ErrNoLease
	}
	if !st.w.Ended() {
		s.Touch(st.w)
		return st.w, nil
	}
	if !st.turn {
		return nil, ErrEnded
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	old := st.w
	w, err := s.Begin(old.Kind, old.Owner, old.Label, old.Idle)
	if err != nil {
		return nil, err
	}
	old.mu.Lock()
	w.attached, w.chat, w.asked, w.chain, w.chainChat = old.attached, old.chat, old.asked, old.chain, old.chainChat
	old.mu.Unlock()
	st.w = w
	s.record(w.ID, "lease", map[string]string{"event": "renewed", "from": old.ID})
	return w, nil
}

func (s *Service) Touch(w *Work) {
	w.mu.Lock()
	w.lastUsed = s.o.Now()
	w.mu.Unlock()
}

func (s *Service) Begin(kind Kind, owner, label string, idle time.Duration) (*Work, error) {
	if kind.slots() == "" {
		return nil, ErrInvalid
	}
	ctx, cancel := context.WithCancel(context.Background())
	now := s.o.Now()
	w := &Work{ID: ids.New("wk_"), Kind: kind, Owner: owner, Label: label, Started: now, Idle: idle, ctx: ctx, cancel: cancel, lastUsed: now}
	if w.Label == "" {
		w.Label = string(kind)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.works) >= maxWorks {
		cancel()
		return nil, slots.ErrQueueFull
	}
	s.works[w.ID] = w
	return w, nil
}

func (s *Service) Get(id, owner string) (*Work, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.works[id]
	if !ok || w.Owner != owner {
		return nil, ErrNotFound
	}
	return w, nil
}

func (s *Service) End(w *Work) {
	s.mu.Lock()
	delete(s.works, w.ID)
	s.mu.Unlock()
	w.mu.Lock()
	if w.ended {
		w.mu.Unlock()
		return
	}
	w.ended = true
	w.mu.Unlock()
	w.cancel()
	s.drop(w)
	if s.o.Ending != nil && w.Chain() != "" {
		s.o.Ending(w)
	}
	s.release(w, true)
	if s.o.Over != nil {
		s.o.Over(w.ID)
	}
	s.record(w.ID, "lease", map[string]string{"event": "ended"})
}

func (s *Service) record(work, kind string, data any) {
	if s.o.Record != nil {
		s.o.Record(work, kind, data)
	}
}

func (s *Service) drop(w *Work) {
	s.mu.Lock()
	p := s.waits[w.ID]
	delete(s.waits, w.ID)
	s.mu.Unlock()
	if p != nil {
		p.cancel()
		<-p.done
	}
}

func (s *Service) release(w *Work, includeNamed bool) {
	w.mu.Lock()
	h := w.lease
	w.lease = nil
	var named *slots.NamedHandle
	if includeNamed {
		named, w.named = w.named, nil
	}
	w.mu.Unlock()
	if h != nil {
		h.Release()
		if s.o.Ended != nil {
			s.o.Ended(w.ID)
		}
	}
	if named != nil {
		named.Release()
	}
}

func (s *Service) Release(w *Work) {
	s.drop(w)
	s.release(w, true)
}

// Pause lets go of the phone while a work waits for something else, and answers how to take it back. A work others run
// in keeps it.
func (s *Service) Pause(w *Work) (resume func(ctx context.Context, wait time.Duration) error, ok bool) {
	w.acq.Lock()
	defer w.acq.Unlock()
	s.mu.Lock()
	_, queued := s.waits[w.ID]
	s.mu.Unlock()
	w.mu.Lock()
	need := w.holding()
	free := !w.ended && w.borrows == 0 && w.lease != nil && !queued
	w.mu.Unlock()
	if !free {
		return nil, false
	}
	s.release(w, true)
	s.record(w.ID, "lease", map[string]string{"event": "paused"})
	return func(ctx context.Context, wait time.Duration) error { return s.Acquire(ctx, w, need, wait) }, true
}

func (s *Service) Acquire(ctx context.Context, w *Work, need Need, wait time.Duration) error {
	need = need.norm()
	p, err := s.join(w, need)
	if err != nil || p == nil {
		return err
	}
	return s.await(ctx, w, p, wait)
}

func (s *Service) join(w *Work, need Need) (*pending, error) {
	w.acq.Lock()
	defer w.acq.Unlock()
	s.mu.Lock()
	p := s.waits[w.ID]
	s.mu.Unlock()
	w.mu.Lock()
	if w.ended {
		w.mu.Unlock()
		return nil, ErrEnded
	}
	w.lastUsed = s.o.Now()
	held := w.holding()
	w.mu.Unlock()
	if p == nil && held.covers(need) {
		return nil, nil
	}
	if p != nil && p.need.covers(need) {
		return p, nil
	}
	target := held.union(need)
	if p != nil {
		target = p.need.union(need)
		s.drop(w)
	}
	if !held.empty() {
		s.release(w, true)
		s.record(w.ID, "lease", map[string]string{"event": "requeued"})
	}
	return s.start(w, target)
}

func (s *Service) start(w *Work, need Need) (*pending, error) {
	if need.empty() || (need.DisplaySet && need.Display < 0) {
		return nil, ErrInvalid
	}
	ctx, cancel := context.WithCancel(w.ctx)
	p := &pending{work: w, need: need, since: s.o.Now(), cancel: cancel, done: make(chan struct{}), moved: make(chan struct{})}
	s.mu.Lock()
	s.waits[w.ID] = p
	s.mu.Unlock()
	go s.run(ctx, p)
	return p, nil
}

func (s *Service) run(ctx context.Context, p *pending) {
	w := p.work
	err := s.take(ctx, p)
	if err == nil {
		w.mu.Lock()
		if w.ended {
			err = ErrEnded
		} else {
			w.granted = s.o.Now()
		}
		w.mu.Unlock()
	}
	if err != nil {
		s.release(w, true)
	} else if s.o.Granted != nil && p.need.hasPhone() && w.Chain() != "" {
		s.o.Granted(w)
	}
	s.mu.Lock()
	if s.waits[w.ID] == p {
		delete(s.waits, w.ID)
	}
	s.mu.Unlock()
	if p.waited {
		s.waitsChanged(w)
	}
	p.err = err
	close(p.done)
	if err == nil {
		s.record(w.ID, "lease", map[string]any{"event": "granted", "display": p.need.Display, "apps": p.need.Apps, "keys": p.need.Keys})
	}
}

func (s *Service) take(ctx context.Context, p *pending) error {
	w := p.work
	if len(p.need.Keys) > 0 {
		t, err := s.o.Named.Enqueue(w.Holder(), p.need.Keys)
		if err != nil {
			return err
		}
		p.stage(nil, t)
		if !t.Granted() {
			s.record(w.ID, "lease", map[string]any{"event": "queued", "keys": p.need.Keys})
		}
		h, err := t.Wait(ctx)
		if err != nil {
			return err
		}
		w.mu.Lock()
		w.named = h
		w.mu.Unlock()
	}
	if p.need.hasPhone() {
		surface, shape := slots.SurfaceAny, p.need.Shape
		if p.need.DisplaySet {
			surface, shape = "display:"+strconv.Itoa(p.need.Display), slots.Shape{}
		}
		w.mu.Lock()
		asked := w.asked
		w.mu.Unlock()
		t, err := s.o.Slots.Enqueue(slots.Request{Holder: w.Holder(), Surface: surface, Apps: p.need.Apps, Resources: p.need.Resources, Shape: shape, Asked: asked})
		if err != nil {
			return err
		}
		p.stage(t, nil)
		if !t.Granted() {
			s.record(w.ID, "lease", map[string]any{"event": "queued", "apps": p.need.Apps})
			p.waited = true
			s.waitsChanged(w)
		}
		h, err := t.Wait(ctx)
		if err != nil {
			return err
		}
		w.mu.Lock()
		w.lease = h
		w.mu.Unlock()
	}
	p.stage(nil, nil)
	return nil
}

func (p *pending) stage(t *slots.Ticket, nt *slots.NamedTicket) {
	p.mu.Lock()
	p.ticket, p.nticket = t, nt
	close(p.moved)
	p.moved = make(chan struct{})
	p.mu.Unlock()
}

func (p *pending) next() <-chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.moved
}

func (s *Service) await(ctx context.Context, w *Work, p *pending, wait time.Duration) error {
	if wait <= 0 {
		wait = time.Millisecond
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-p.done:
		return p.err
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
	}
	made := time.NewTimer(makeWait)
	defer made.Stop()
	for {
		moved := p.next()
		pl := s.place(p)
		select {
		case <-p.done:
			return p.err
		default:
		}
		if len(pl.waitingFor) > 0 {
			return s.queued(ctx, p, pl)
		}
		select {
		case <-p.done:
		case <-moved:
		case <-made.C:
			pl.waitingFor = append(pl.waitingFor, "the phone, which makes it ready for you")
			return s.queued(ctx, p, pl)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// makeWait is how long a free lease may take to be made, a new display for example, before the answer is that it waits.
const makeWait = 10 * time.Second

// place is where a request stands in the queue. It waits for nothing once it was granted.
type place struct {
	position   int
	reason     string
	waitingFor []string
	blockers   []slots.Holder
	why        slots.Wait
}

func (s *Service) place(p *pending) place {
	p.mu.Lock()
	t, nt := p.ticket, p.nticket
	p.mu.Unlock()
	pl := place{waitingFor: []string{}, blockers: []slots.Holder{}}
	switch {
	case t != nil && !t.Granted():
		wt, ok := s.o.Slots.Waiting(t.Waiter())
		if !ok {
			return pl
		}
		pl.position, pl.reason = wt.Position, wt.Reason
		if why, ok := s.o.Slots.Why(t.Waiter()); ok {
			pl.why, pl.reason = why, why.Reason
		}
		pl.waitingFor = append(pl.waitingFor, wt.Request.Apps...)
		for _, r := range wt.Request.Resources {
			pl.waitingFor = append(pl.waitingFor, string(r))
		}
		if len(pl.waitingFor) == 0 {
			pl.waitingFor = append(pl.waitingFor, wt.Request.Surface)
		}
		pl.blockers = append(pl.blockers, s.o.Slots.Blockers(t.Waiter())...)
	case nt != nil && !nt.Granted():
		nw, ok := s.o.Named.Waiting(nt.Waiter())
		if !ok {
			return pl
		}
		pl.position, pl.reason = nw.Position, nw.Reason
		pl.waitingFor = append(pl.waitingFor, nw.Keys...)
		pl.blockers = append(pl.blockers, s.o.Named.Blockers(nt.Waiter())...)
	}
	return pl
}

func (s *Service) queued(ctx context.Context, p *pending, pl place) error {
	q := &Queued{Queued: true, RetryAfterMs: RetryAfterMs, Work: p.work.ID, WaitingFor: pl.waitingFor, Position: pl.position}
	s.explain(ctx, q, p.need, pl)
	if len(pl.blockers) > 0 {
		b := pl.blockers[0]
		q.HeldBy = &b
		s.mu.Lock()
		hw := s.works[b.ID]
		s.mu.Unlock()
		if hw != nil {
			hw.mu.Lock()
			since := hw.granted
			hw.mu.Unlock()
			if !since.IsZero() {
				q.HeldFor = s.o.Now().Sub(since).Round(time.Second).String()
			}
		}
	}
	return q
}

func (s *Service) Use(ctx context.Context, display int, apps []string, res []slots.Resource, wait time.Duration) error {
	w, ok := From(ctx)
	if !ok {
		return ErrNoLease
	}
	if err := s.Acquire(ctx, w, Need{Display: display, DisplaySet: true, Apps: apps, Resources: res}, wait); err != nil {
		return err
	}
	w.mu.Lock()
	h := w.lease
	w.mu.Unlock()
	if h == nil {
		return slots.ErrUnknown
	}
	if err := h.Active(ctx); err != nil {
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			s.release(w, false)
			s.record(w.ID, "lease", map[string]string{"event": "lost", "reason": err.Error()})
		}
		return err
	}
	return nil
}

func (s *Service) Atomic(ctx context.Context, on bool) error {
	w, ok := From(ctx)
	if !ok {
		return ErrNoLease
	}
	w.mu.Lock()
	h := w.lease
	w.mu.Unlock()
	if h == nil {
		return ErrNoLease
	}
	if !on {
		h.LeaveAtomic()
		return nil
	}
	if err := h.Check(); err != nil {
		return err
	}
	h.EnterAtomic()
	s.record(w.ID, "lease", map[string]string{"event": "atomic"})
	return nil
}

func (s *Service) Holds(w *Work, pkg string) bool {
	w.mu.Lock()
	h := w.lease
	w.mu.Unlock()
	if h == nil {
		return false
	}
	l, ok := h.Lease()
	return ok && slices.Contains(l.Apps, pkg)
}

func (s *Service) HolderOf(pkg string) string {
	h, ok := s.o.Slots.AppHolder(pkg)
	if !ok {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.works[h.ID]; !ok {
		return ""
	}
	return h.ID
}

func (s *Service) DisplayOf(w *Work) (int, bool) {
	w.mu.Lock()
	h := w.lease
	w.mu.Unlock()
	if h == nil {
		return 0, false
	}
	l, ok := h.Lease()
	return l.Display, ok
}

func (s *Service) UserOf(w *Work, pkg string) int {
	w.mu.Lock()
	h := w.lease
	w.mu.Unlock()
	if h == nil {
		if _, u, ok := deviceapi.ParseAppTarget(pkg); ok {
			return u
		}
		return 0
	}
	l, ok := h.Lease()
	if !ok {
		return 0
	}
	if u := l.Users[pkg]; u > 0 {
		return u
	}
	if _, u, ok := deviceapi.ParseAppTarget(pkg); ok {
		return u
	}
	return 0
}

func (s *Service) Holding(owner string, display *int) (*Work, int, bool) {
	s.mu.Lock()
	ws := make([]*Work, 0, len(s.works))
	for _, id := range sortedKeys(s.works) {
		if w := s.works[id]; w.Owner == owner {
			ws = append(ws, w)
		}
	}
	s.mu.Unlock()
	for _, w := range ws {
		if n, ok := s.DisplayOf(w); ok && (display == nil || n == *display) {
			return w, n, true
		}
	}
	return nil, 0, false
}

func (s *Service) Borrow(w *Work) (release func(), ok bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ended || w.endLater {
		return nil, false
	}
	w.borrows++
	var once sync.Once
	return func() {
		once.Do(func() {
			w.mu.Lock()
			w.borrows--
			end := w.borrows == 0 && w.endLater
			w.mu.Unlock()
			if end {
				s.End(w)
			}
		})
	}, true
}

func (s *Service) Finish(w *Work) {
	w.mu.Lock()
	w.endLater = true
	borrowed := w.borrows > 0
	w.mu.Unlock()
	if !borrowed {
		s.End(w)
	}
}

func (s *Service) Extend(ctx context.Context, w *Work, need Need, wait time.Duration) error {
	s.mu.Lock()
	p := s.waits[w.ID]
	s.mu.Unlock()
	w.mu.Lock()
	before := w.holding()
	w.mu.Unlock()
	if p != nil {
		before = p.need
	}
	err := s.Acquire(ctx, w, need, wait)
	if err == nil || errors.Is(err, ErrEnded) {
		return err
	}
	s.drop(w)
	if before.empty() || w.Ended() {
		return err
	}
	if p, jerr := s.join(w, before); jerr == nil && p != nil {
		_ = s.await(context.WithoutCancel(ctx), w, p, 0)
	}
	return err
}

func (s *Service) Sweep() {
	now := s.o.Now()
	s.mu.Lock()
	var idle []*Work
	for _, id := range sortedKeys(s.works) {
		w := s.works[id]
		w.mu.Lock()
		if w.Idle > 0 && now.Sub(w.lastUsed) >= w.Idle {
			idle = append(idle, w)
		}
		w.mu.Unlock()
	}
	s.mu.Unlock()
	for _, w := range idle {
		s.End(w)
	}
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
