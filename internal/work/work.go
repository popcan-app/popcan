package work

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/slots"
)

var (
	ErrNoLease  = errors.New("work: device calls need a lease")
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

// DeviceNeed is a display of one device with the apps and device resources used on it.
type DeviceNeed struct {
	Device    string
	Display   int
	Apps      []string
	Resources []slots.Resource
}

// Need is everything a work holds at once: device leases and server-level keys.
type Need struct {
	Devices []DeviceNeed
	Keys    []string
}

func norm[T ~string](in []T) []T {
	out := slices.Clone(in)
	slices.Sort(out)
	return slices.Compact(out)
}

func (n Need) norm() Need {
	out := Need{Keys: norm(n.Keys)}
	for _, d := range n.Devices {
		out = out.with(DeviceNeed{Device: d.Device, Display: d.Display, Apps: norm(d.Apps), Resources: norm(d.Resources)})
	}
	return out
}

// with adds d; a different display of the same device replaces the old one.
func (n Need) with(d DeviceNeed) Need {
	out := Need{Keys: n.Keys, Devices: slices.Clone(n.Devices)}
	i := slices.IndexFunc(out.Devices, func(x DeviceNeed) bool { return x.Device == d.Device })
	switch {
	case i < 0:
		out.Devices = append(out.Devices, d)
		slices.SortFunc(out.Devices, func(a, b DeviceNeed) int { return strings.Compare(a.Device, b.Device) })
	case out.Devices[i].Display != d.Display:
		out.Devices[i] = d
	default:
		x := out.Devices[i]
		out.Devices[i] = DeviceNeed{Device: x.Device, Display: x.Display, Apps: norm(append(slices.Clone(x.Apps), d.Apps...)), Resources: norm(append(slices.Clone(x.Resources), d.Resources...))}
	}
	return out
}

func (n Need) union(m Need) Need {
	out := Need{Keys: norm(append(slices.Clone(n.Keys), m.Keys...)), Devices: slices.Clone(n.Devices)}
	for _, d := range m.Devices {
		out = out.with(d)
	}
	return out
}

func (n Need) covers(m Need) bool {
	for _, k := range m.Keys {
		if !slices.Contains(n.Keys, k) {
			return false
		}
	}
	for _, d := range m.Devices {
		i := slices.IndexFunc(n.Devices, func(x DeviceNeed) bool { return x.Device == d.Device })
		if i < 0 || n.Devices[i].Display != d.Display {
			return false
		}
		if !subset(n.Devices[i].Apps, d.Apps) || !subset(n.Devices[i].Resources, d.Resources) {
			return false
		}
	}
	return true
}

func (n Need) empty() bool { return len(n.Keys) == 0 && len(n.Devices) == 0 }

func subset[T comparable](have, want []T) bool {
	for _, x := range want {
		if !slices.Contains(have, x) {
			return false
		}
	}
	return true
}

// Queued is the answer when a lease is not granted within the caller's wait. The place in
// the queue is kept: the same request later picks up where it left off.
type Queued struct {
	Queued       bool          `json:"queued"`
	WaitingFor   []string      `json:"waitingFor"`
	Position     int           `json:"position"`
	HeldBy       *slots.Holder `json:"heldBy,omitempty"`
	HeldFor      string        `json:"heldFor,omitempty"`
	RetryAfterMs int           `json:"retryAfterMs"`
	Work         string        `json:"work"`
}

func (*Queued) Error() string { return "work: queued for a lease" }

type Recorder func(work, kind string, data any)

type Options struct {
	Slots  *slots.Manager
	Named  *slots.Named
	Now    func() time.Time
	Record Recorder
	// Ended is told when a work gives up its lease on a device.
	Ended func(device, work string)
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
	leases   map[string]*slots.Handle
	named    *slots.NamedHandle
	granted  time.Time
	lastUsed time.Time
	ended    bool
	attached any
	borrows  int
	endLater bool
}

// Attached is the value kept with the work for its caller (what the caller was shown
// last), made by mk the first time.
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

// holding is what the work holds now. Callers hold w.mu.
func (w *Work) holding() Need {
	var n Need
	if w.named != nil {
		n.Keys = w.named.Keys()
	}
	for _, dev := range sortedKeys(w.leases) {
		if l, ok := w.leases[dev].Lease(); ok {
			n.Devices = append(n.Devices, DeviceNeed{Device: dev, Display: l.Display, Apps: norm(l.Apps), Resources: norm(l.Resources)})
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

	mu      sync.Mutex
	device  string
	ticket  *slots.Ticket
	nticket *slots.NamedTicket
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

// WithTurn puts w in ctx for a chat's turn: when w ends before the turn does, Renew
// replaces it with a fresh work for the rest of the turn.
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

// Renew returns the live work in ctx and counts the call as use. A turn's work that
// ended is replaced by a fresh one with the same kind, owner, label and idle limit;
// another ended work is ErrEnded.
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
	old := st.w
	w, err := s.Begin(old.Kind, old.Owner, old.Label, old.Idle)
	if err != nil {
		return nil, err
	}
	old.mu.Lock()
	w.attached = old.attached
	old.mu.Unlock()
	st.w = w
	s.record(w.ID, "lease", map[string]string{"event": "renewed", "from": old.ID})
	return w, nil
}

// Touch counts a call made under w as use, so Sweep leaves it alone.
func (s *Service) Touch(w *Work) {
	w.mu.Lock()
	w.lastUsed = s.o.Now()
	w.mu.Unlock()
}

// Begin opens a work. owner is the caller key (kind:id) allowed to name it later; idle,
// when positive, ends the work after that long without a device call.
func (s *Service) Begin(kind Kind, owner, label string, idle time.Duration) (*Work, error) {
	if kind.slots() == "" {
		return nil, ErrInvalid
	}
	ctx, cancel := context.WithCancel(context.Background())
	now := s.o.Now()
	w := &Work{ID: ids.New("wk_"), Kind: kind, Owner: owner, Label: label, Started: now, Idle: idle, ctx: ctx, cancel: cancel, leases: map[string]*slots.Handle{}, lastUsed: now}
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

// Get returns a live work only to its owner.
func (s *Service) Get(id, owner string) (*Work, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.works[id]
	if !ok || w.Owner != owner {
		return nil, ErrNotFound
	}
	return w, nil
}

// End releases everything the work holds and drops its place in every queue.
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
	s.release(w, "")
	s.record(w.ID, "lease", map[string]string{"event": "ended"})
}

func (s *Service) record(work, kind string, data any) {
	if s.o.Record != nil {
		s.o.Record(work, kind, data)
	}
}

// drop cancels the work's wait and lets it finish, so whatever it was granted is released.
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

// release gives up the lease on device, or everything when device is "".
func (s *Service) release(w *Work, device string) {
	w.mu.Lock()
	var gone []string
	var hs []*slots.Handle
	for _, dev := range sortedKeys(w.leases) {
		if device == "" || dev == device {
			hs = append(hs, w.leases[dev])
			gone = append(gone, dev)
			delete(w.leases, dev)
		}
	}
	var named *slots.NamedHandle
	if device == "" {
		named, w.named = w.named, nil
	}
	w.mu.Unlock()
	for i, h := range hs {
		h.Release()
		if s.o.Ended != nil {
			s.o.Ended(gone[i], w.ID)
		}
	}
	if named != nil {
		named.Release()
	}
}

// Release gives up the lease on device; with device "" everything, waits included.
func (s *Service) Release(w *Work, device string) {
	if device == "" {
		s.drop(w)
	}
	s.release(w, device)
}

// Acquire makes the work hold need. What it already holds and covers need is kept;
// otherwise it gives up everything and queues for all of it at once (what it held plus
// need), so a work never holds something while it waits for more. Inside one request
// server-level keys come first and devices follow in id order, which keeps partial grants
// from ever forming a cycle. After wait the answer is *Queued and the place is kept.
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
		s.release(w, "")
		s.record(w.ID, "lease", map[string]string{"event": "requeued"})
	}
	return s.start(w, target)
}

func (s *Service) start(w *Work, need Need) (*pending, error) {
	for _, d := range need.Devices {
		if d.Device == "" {
			return nil, ErrInvalid
		}
	}
	if need.empty() {
		return nil, ErrInvalid
	}
	ctx, cancel := context.WithCancel(w.ctx)
	p := &pending{work: w, need: need, since: s.o.Now(), cancel: cancel, done: make(chan struct{})}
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
		s.release(w, "")
	}
	s.mu.Lock()
	if s.waits[w.ID] == p {
		delete(s.waits, w.ID)
	}
	s.mu.Unlock()
	p.err = err
	close(p.done)
	if err == nil {
		s.record(w.ID, "lease", map[string]any{"event": "granted", "devices": p.need.Devices, "keys": p.need.Keys})
	}
}

func (s *Service) take(ctx context.Context, p *pending) error {
	w := p.work
	if len(p.need.Keys) > 0 {
		t, err := s.o.Named.Enqueue(w.Holder(), p.need.Keys)
		if err != nil {
			return err
		}
		p.stage("", nil, t)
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
	for _, d := range p.need.Devices {
		t, err := s.o.Slots.Enqueue(d.Device, slots.Request{Holder: w.Holder(), Surface: "display:" + strconv.Itoa(d.Display), Apps: d.Apps, Resources: d.Resources})
		if err != nil {
			return err
		}
		p.stage(d.Device, t, nil)
		if !t.Granted() {
			s.record(w.ID, "lease", map[string]any{"event": "queued", "device": d.Device, "apps": d.Apps})
		}
		h, err := t.Wait(ctx)
		if err != nil {
			return err
		}
		w.mu.Lock()
		w.leases[d.Device] = h
		w.mu.Unlock()
	}
	p.stage("", nil, nil)
	return nil
}

func (p *pending) stage(device string, t *slots.Ticket, nt *slots.NamedTicket) {
	p.mu.Lock()
	p.device, p.ticket, p.nticket = device, t, nt
	p.mu.Unlock()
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
	case <-t.C:
		return s.queued(w, p)
	case <-ctx.Done():
		return ctx.Err()
	}
}

type place struct {
	device     string
	position   int
	reason     string
	waitingFor []string
	blockers   []slots.Holder
}

func (s *Service) place(p *pending) place {
	p.mu.Lock()
	device, t, nt := p.device, p.ticket, p.nticket
	p.mu.Unlock()
	pl := place{device: device, waitingFor: []string{}, blockers: []slots.Holder{}}
	switch {
	case t != nil && !t.Granted():
		wt, _ := s.o.Slots.Waiting(device, t.Waiter())
		pl.position, pl.reason = wt.Position, wt.Reason
		pl.waitingFor = append(pl.waitingFor, wt.Request.Apps...)
		for _, r := range wt.Request.Resources {
			pl.waitingFor = append(pl.waitingFor, string(r))
		}
		if len(pl.waitingFor) == 0 {
			pl.waitingFor = append(pl.waitingFor, wt.Request.Surface)
		}
		pl.blockers = append(pl.blockers, s.o.Slots.Blockers(device, t.Waiter())...)
	case nt != nil && !nt.Granted():
		nw, _ := s.o.Named.Waiting(nt.Waiter())
		pl.position, pl.reason = nw.Position, nw.Reason
		pl.waitingFor = append(pl.waitingFor, nw.Keys...)
		pl.blockers = append(pl.blockers, s.o.Named.Blockers(nt.Waiter())...)
	}
	return pl
}

func (s *Service) queued(w *Work, p *pending) error {
	pl := s.place(p)
	q := &Queued{Queued: true, RetryAfterMs: RetryAfterMs, Work: w.ID, WaitingFor: pl.waitingFor, Position: pl.position}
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

// Use is the gate every device call passes: the work in ctx must hold display on device
// with apps and resources; a paused lease waits for the owner, a revoked or preempted
// one is released and refused.
func (s *Service) Use(ctx context.Context, device string, display int, apps []string, res []slots.Resource, wait time.Duration) error {
	w, ok := From(ctx)
	if !ok {
		return ErrNoLease
	}
	if err := s.Acquire(ctx, w, Need{Devices: []DeviceNeed{{Device: device, Display: display, Apps: apps, Resources: res}}}, wait); err != nil {
		return err
	}
	w.mu.Lock()
	h := w.leases[device]
	w.mu.Unlock()
	if h == nil {
		return slots.ErrUnknown
	}
	if err := h.Active(ctx); err != nil {
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			s.release(w, device)
			s.record(w.ID, "lease", map[string]string{"event": "lost", "device": device, "reason": err.Error()})
		}
		return err
	}
	return nil
}

// Atomic starts (on) or ends a section of the work's lease on device that a preemption
// waits for; the owner's Stop still ends it at once.
func (s *Service) Atomic(ctx context.Context, device string, on bool) error {
	w, ok := From(ctx)
	if !ok {
		return ErrNoLease
	}
	w.mu.Lock()
	h := w.leases[device]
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
	s.record(w.ID, "lease", map[string]string{"event": "atomic", "device": device})
	return nil
}

// Holds reports whether the work holds pkg on device.
func (s *Service) Holds(w *Work, device, pkg string) bool {
	w.mu.Lock()
	h := w.leases[device]
	w.mu.Unlock()
	if h == nil {
		return false
	}
	l, ok := h.Lease()
	return ok && slices.Contains(l.Apps, pkg)
}

// HolderOf is the work holding pkg on device, for tagging what that app does.
func (s *Service) HolderOf(device, pkg string) string {
	h, ok := s.o.Slots.AppHolder(device, pkg)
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

// DisplayOf is the display the work holds on device.
func (s *Service) DisplayOf(w *Work, device string) (int, bool) {
	w.mu.Lock()
	h := w.leases[device]
	w.mu.Unlock()
	if h == nil {
		return 0, false
	}
	l, ok := h.Lease()
	return l.Display, ok
}

// UserOf is the Android user id allocated for pkg on device in w's active lease.
func (s *Service) UserOf(w *Work, device, pkg string) int {
	w.mu.Lock()
	h := w.leases[device]
	w.mu.Unlock()
	if h == nil {
		return 0
	}
	l, ok := h.Lease()
	if !ok {
		return 0
	}
	return l.Users[pkg]
}

// Holding is the owner's live work that holds a display on device (display, when set),
// and the display it holds.
func (s *Service) Holding(owner, device string, display *int) (*Work, int, bool) {
	s.mu.Lock()
	ws := make([]*Work, 0, len(s.works))
	for _, id := range sortedKeys(s.works) {
		if w := s.works[id]; w.Owner == owner {
			ws = append(ws, w)
		}
	}
	s.mu.Unlock()
	for _, w := range ws {
		if n, ok := s.DisplayOf(w, device); ok && (display == nil || n == *display) {
			return w, n, true
		}
	}
	return nil, 0, false
}

// Borrow keeps w alive for a run that goes inside it: Finish on w then waits for the
// returned release. ok is false when w already ended.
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

// Finish ends w, or, while runs borrow it, once the last of them returns it.
func (s *Service) Finish(w *Work) {
	w.mu.Lock()
	if w.borrows > 0 {
		w.endLater = true
		w.mu.Unlock()
		return
	}
	w.mu.Unlock()
	s.End(w)
}

// Extend is Acquire for a borrowed work: when need is not granted within wait or ctx
// ends, the wait is dropped and the work queues again for what it held or waited for
// before, so a failed extension never takes away its owner's lease.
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

// Sweep ends works idle for longer than their idle limit, waiting ones too: a client
// that still wants its place asks again within the limit.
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
