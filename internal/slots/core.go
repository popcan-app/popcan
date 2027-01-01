package slots

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

var (
	ErrPreempted   = errors.New("slots: preempted")
	ErrDisplayLost = errors.New("slots: display lost")
	ErrRevoked     = errors.New("slots: revoked by the owner")
	ErrUnknown     = errors.New("slots: unknown lease")
	ErrInvalid     = errors.New("slots: invalid request")
	ErrQueueFull   = errors.New("slots: queue full")
	ErrPaused      = errors.New("slots: paused by the owner")
)

type Kind string

const (
	KindOwner    Kind = "owner"
	KindMCP      Kind = "mcp"
	KindAgent    Kind = "agent"
	KindRun      Kind = "run"
	KindTask     Kind = "task"
	KindSchedule Kind = "schedule"
)

func (k Kind) Priority() int {
	switch k {
	case KindOwner:
		return 100
	case KindMCP:
		return 50
	case KindAgent:
		return 45
	case KindRun:
		return 40
	case KindTask:
		return 20
	case KindSchedule:
		return 10
	}
	return 0
}

type Resource string

const (
	Keyboard   Resource = "keyboard"
	Camera     Resource = "camera"
	Microphone Resource = "microphone"
	Location   Resource = "location"
	Sensors    Resource = "sensors"
	Clipboard  Resource = "clipboard"
	NFC        Resource = "nfc"
	Biometric  Resource = "biometric"
	Audio      Resource = "audio"
)

func (r Resource) Exclusive() bool { return r != Audio }

func (r Resource) valid() bool {
	switch r {
	case Keyboard, Camera, Microphone, Location, Sensors, Clipboard, NFC, Biometric, Audio:
		return true
	}
	return false
}

const (
	SurfaceMain = "main"
	SurfaceAny  = "any"
	SurfaceNew  = "new"

	MainDisplay = 0

	maxQueue         = 256
	maxApps          = 16
	agingStep        = 30 * time.Second
	defaultAtomicMax = 20 * time.Second
	maxAtomic        = 60 * time.Second
	idleDisplay      = 2 * time.Minute
	ownerPresence    = 120 * time.Second

	ownerUses = "the owner is using display 0"
)

type Holder struct {
	Kind Kind   `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Request struct {
	Holder    Holder        `json:"holder"`
	Surface   string        `json:"surface"`
	Apps      []string      `json:"apps,omitempty"`
	Resources []Resource    `json:"resources,omitempty"`
	AtomicMax time.Duration `json:"atomicMax,omitempty"`
	// Shape is the virtual display the request needs. Without one any plain display will do.
	Shape Shape `json:"shape,omitzero"`
	// Asked is when the owner told this holder to go on. It outweighs the owner's touches before it, never a pin.
	Asked time.Time `json:"-"`
}

// Shape is the size of a virtual display; the zero Shape is the usual one.
type Shape struct {
	Width  int `json:"width"`
	Height int `json:"height"`
	DPI    int `json:"dpi"`
}

func (s Shape) valid() bool {
	side := func(n int) bool { return n >= 240 && n <= 4096 }
	return s == Shape{} || side(s.Width) && side(s.Height) && s.DPI >= 72 && s.DPI <= 640
}

func (r Request) Validate() error {
	if r.Holder.Kind.Priority() == 0 || r.Holder.ID == "" || len(r.Apps) > maxApps || !r.Shape.valid() {
		return ErrInvalid
	}
	switch r.Surface {
	case SurfaceMain, SurfaceAny, SurfaceNew:
	default:
		n, err := strconv.Atoi(strings.TrimPrefix(r.Surface, "display:"))
		if !strings.HasPrefix(r.Surface, "display:") || err != nil || n < 0 || n > 64 {
			return ErrInvalid
		}
	}
	for _, res := range r.Resources {
		if !res.valid() {
			return ErrInvalid
		}
	}
	for _, a := range r.Apps {
		if a == "" || len(a) > 255 {
			return ErrInvalid
		}
		if strings.Contains(a, "@") {
			if _, _, ok := deviceapi.ParseAppTarget(a); !ok {
				return ErrInvalid
			}
		}
	}
	if r.AtomicMax < 0 || r.AtomicMax > maxAtomic {
		return ErrInvalid
	}
	return nil
}

func (r Request) display() (int, bool) {
	if !strings.HasPrefix(r.Surface, "display:") {
		return 0, false
	}
	n, _ := strconv.Atoi(strings.TrimPrefix(r.Surface, "display:"))
	return n, true
}

type Lease struct {
	ID         string         `json:"id"`
	Holder     Holder         `json:"holder"`
	Display    int            `json:"display"`
	Apps       []string       `json:"apps,omitempty"`
	CloneSlots map[string]int `json:"-"`
	Users      map[string]int `json:"-"`
	Resources  []Resource     `json:"resources,omitempty"`
	Acquired   time.Time      `json:"acquired"`
	Preempt    bool           `json:"preempt"`
	PreemptAt  time.Time      `json:"preemptAt,omitzero"`
	AtomicMax  time.Duration
	Paused     bool `json:"paused"`
	Lost       bool `json:"lost"`
	Revoked    bool `json:"revoked"`
	atomicFrom time.Time
	// ready: whoever holds it has it in hand, so what its display shows is theirs.
	ready bool
}

type Waiter struct {
	ID       string    `json:"id"`
	Request  Request   `json:"request"`
	Since    time.Time `json:"since"`
	Reason   string    `json:"reason"`
	Position int       `json:"position"`
}

type Display struct {
	ID        int       `json:"id"`
	Created   bool      `json:"created"`
	IdleSince time.Time `json:"idleSince,omitzero"`
	Shape     Shape     `json:"shape,omitzero"`
}

// Core is the allocation state of one device. It does no I/O and reads no clock: every
// method takes now. It is not safe for concurrent use; Manager serializes it.
type Core struct {
	MaxDisplays   int
	MaxClones     int
	displays      map[int]*Display
	leases        map[string]*Lease
	queue         []*Waiter
	ownerSeen     time.Time
	ownerPinned   bool
	seq           int
	createDisplay int
}

func NewCore(maxDisplays int) *Core {
	return &Core{MaxDisplays: maxDisplays, displays: map[int]*Display{MainDisplay: {ID: MainDisplay}}, leases: map[string]*Lease{}}
}

type Decision struct {
	Lease         *Lease
	Waiter        *Waiter
	CreateDisplay bool
	Shape         Shape
	Preempted     []string
}

func (c *Core) nextID(prefix string) string {
	c.seq++
	return fmt.Sprintf("%s%d", prefix, c.seq)
}

func (c *Core) OwnerActivity(now time.Time) { c.ownerSeen = now }

func (c *Core) PinOwner(on bool) { c.ownerPinned = on }

func (c *Core) ownerPresent(now time.Time) bool {
	return c.ownerPinned || (!c.ownerSeen.IsZero() && now.Sub(c.ownerSeen) < ownerPresence)
}

func (c *Core) ownerKeeps(r Request, now time.Time) bool {
	return r.Holder.Kind != KindOwner && c.ownerPresent(now) && (c.ownerPinned || !r.Asked.After(c.ownerSeen))
}

func (c *Core) holderOf(display int) *Lease {
	for _, l := range c.sortedLeases() {
		if l.Display == display {
			return l
		}
	}
	return nil
}

func (c *Core) sortedLeases() []*Lease {
	out := make([]*Lease, 0, len(c.leases))
	for _, l := range c.leases {
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b *Lease) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (c *Core) conflict(r Request, ignore string) (string, *Lease) {
	for _, a := range r.Apps {
		var holders []*Lease
		for _, l := range c.sortedLeases() {
			if l.ID == ignore {
				continue
			}
			if slices.Contains(l.Apps, a) {
				holders = append(holders, l)
			}
		}
		limit := c.MaxClones
		if _, u, ok := deviceapi.ParseAppTarget(a); ok && u > 0 {
			limit = 0
		}
		if len(holders) > limit {
			first := holders[0]
			return "app " + a + " is held by " + first.Holder.Name + " on display " + strconv.Itoa(first.Display), first
		}
	}
	for _, l := range c.sortedLeases() {
		if l.ID == ignore {
			continue
		}
		for _, res := range r.Resources {
			if res.Exclusive() && slices.Contains(l.Resources, res) {
				return string(res) + " is held by " + l.Holder.Name, l
			}
		}
	}
	return "", nil
}

func (c *Core) nextCloneSlot(pkg string) int {
	used := map[int]bool{}
	for _, l := range c.sortedLeases() {
		if slices.Contains(l.Apps, pkg) {
			used[l.CloneSlots[pkg]] = true
		}
	}
	for i := 0; i <= c.MaxClones; i++ {
		if !used[i] {
			return i
		}
	}
	return 0
}

func (c *Core) SetAppUser(leaseID, pkg string, user int) {
	l, ok := c.leases[leaseID]
	if !ok {
		return
	}
	if l.Users == nil {
		l.Users = map[string]int{}
	}
	l.Users[pkg] = user
}

func (c *Core) freeDisplay(shape Shape) (int, bool) {
	ids := make([]int, 0, len(c.displays))
	for id := range c.displays {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		if id == MainDisplay {
			continue
		}
		if c.displays[id].Shape == shape && c.holderOf(id) == nil {
			return id, true
		}
	}
	return 0, false
}

func (c *Core) virtualCount() int { return len(c.displays) - 1 }

func (c *Core) effective(w *Waiter, now time.Time) int {
	return Effective(w.Request.Holder.Kind, w.Since, now)
}

// Effective is the priority of a waiter of kind k queued since since, with aging.
func Effective(k Kind, since, now time.Time) int {
	p := k.Priority()
	bonus := int(now.Sub(since) / agingStep)
	limit := nextClass(p) - p - 1
	return p + min(bonus, max(limit, 0))
}

func nextClass(p int) int {
	classes := []int{10, 20, 40, 45, 50, 100}
	for _, c := range classes {
		if c > p {
			return c
		}
	}
	return p + 1
}

// Submit tries to grant a request now; otherwise it queues it with a reason and may mark
// lower-priority holders for cooperative preemption.
func (c *Core) Submit(r Request, now time.Time) (Decision, error) {
	if err := r.Validate(); err != nil {
		return Decision{}, err
	}
	if r.AtomicMax == 0 {
		r.AtomicMax = defaultAtomicMax
	}
	if d, ok := c.tryGrant(r, now); ok {
		return d, nil
	}
	if len(c.queue) >= maxQueue {
		return Decision{}, ErrQueueFull
	}
	w := &Waiter{ID: c.nextID("w"), Request: r, Since: now}
	c.queue = append(c.queue, w)
	d := Decision{Waiter: w}
	d.Preempted = c.markPreemption(r, now)
	c.reorder(now)
	return d, nil
}

func (c *Core) target(r Request, now time.Time) (display int, create bool, reason string) {
	switch r.Surface {
	case SurfaceMain:
		if h := c.holderOf(MainDisplay); h != nil {
			return 0, false, "display 0 is held by " + h.Holder.Name
		}
		if c.ownerKeeps(r, now) {
			return 0, false, ownerUses
		}
		return MainDisplay, false, ""
	case SurfaceAny, SurfaceNew:
		if r.Surface == SurfaceAny {
			if id, ok := c.freeDisplay(r.Shape); ok {
				return id, false, ""
			}
		}
		if c.virtualCount() < c.MaxDisplays {
			return -1, true, ""
		}
		return 0, false, "no free display within the budget"
	}
	n, _ := r.display()
	if _, ok := c.displays[n]; !ok {
		return 0, false, "display " + strconv.Itoa(n) + " does not exist"
	}
	if h := c.holderOf(n); h != nil {
		return 0, false, "display " + strconv.Itoa(n) + " is held by " + h.Holder.Name
	}
	if n == MainDisplay && c.ownerKeeps(r, now) {
		return 0, false, ownerUses
	}
	return n, false, ""
}

func (c *Core) tryGrant(r Request, now time.Time) (Decision, bool) {
	if reason, _ := c.conflict(r, ""); reason != "" {
		return Decision{}, false
	}
	display, create, reason := c.target(r, now)
	if reason != "" {
		return Decision{}, false
	}
	if create {
		c.createDisplay++
		display = 1000 + c.createDisplay
		c.displays[display] = &Display{ID: display, Created: true, Shape: r.Shape}
	}
	l := &Lease{ID: c.nextID("l"), Holder: r.Holder, Display: display, Apps: slices.Clone(r.Apps), Resources: slices.Clone(r.Resources), Acquired: now, AtomicMax: r.AtomicMax}
	for _, a := range r.Apps {
		if _, u, ok := deviceapi.ParseAppTarget(a); ok && u > 0 {
			if l.Users == nil {
				l.Users = map[string]int{}
			}
			l.Users[a] = u
			continue
		}
		if c.MaxClones > 0 {
			if l.CloneSlots == nil {
				l.CloneSlots = map[string]int{}
			}
			l.CloneSlots[a] = c.nextCloneSlot(a)
		}
	}
	c.leases[l.ID] = l
	c.displays[display].IdleSince = time.Time{}
	return Decision{Lease: l, CreateDisplay: create, Shape: r.Shape}, true
}

// BindDisplay replaces a placeholder display id (assigned while the device created the
// display) with the real one the device returned.
func (c *Core) BindDisplay(placeholder, real int) error {
	d, ok := c.displays[placeholder]
	if !ok || placeholder < 1000 {
		return ErrUnknown
	}
	delete(c.displays, placeholder)
	d.ID = real
	c.displays[real] = d
	for _, l := range c.leases {
		if l.Display == placeholder {
			l.Display = real
		}
	}
	return nil
}

func (c *Core) markPreemption(r Request, now time.Time) []string {
	p := r.Holder.Kind.Priority()
	var victims []*Lease
	if _, l := c.conflict(r, ""); l != nil {
		victims = append(victims, l)
	}
	if r.Surface == SurfaceMain || r.Surface == "display:0" {
		if h := c.holderOf(MainDisplay); h != nil {
			victims = append(victims, h)
		}
	}
	if n, ok := r.display(); ok && n != MainDisplay {
		if h := c.holderOf(n); h != nil {
			victims = append(victims, h)
		}
	}
	var out []string
	for _, v := range victims {
		if v.Holder.Kind.Priority() < p && !v.Preempt {
			v.Preempt = true
			v.PreemptAt = now
			out = append(out, v.ID)
		}
	}
	return out
}

func (c *Core) why(r Request, now time.Time) string {
	reason, _ := c.conflict(r, "")
	if reason == "" {
		_, _, reason = c.target(r, now)
	}
	return reason
}

// Wait is why a request waits right now.
type Wait struct {
	Reason string
	// Owner says that only the owner's use of display 0 holds it up; Pinned, that it lasts until the owner gives it back.
	Owner  bool
	Pinned bool
	// Until is when display 0 is free if the owner does not touch it again.
	Until time.Time
	// Own says that a display of its own would be granted now.
	Own bool
}

func (c *Core) Why(waiterID string, now time.Time) (Wait, bool) {
	i := slices.IndexFunc(c.queue, func(w *Waiter) bool { return w.ID == waiterID })
	if i < 0 {
		return Wait{}, false
	}
	r := c.queue[i].Request
	w := Wait{Reason: c.why(r, now)}
	if w.Reason == ownerUses {
		w.Owner, w.Pinned = true, c.ownerPinned
		if !w.Pinned {
			w.Until = c.ownerSeen.Add(ownerPresence)
		}
	}
	if n, ok := r.display(); r.Surface == SurfaceMain || ok && n == MainDisplay {
		own := r
		own.Surface = SurfaceAny
		w.Own = c.why(own, now) == ""
	}
	return w, true
}

// Give hands display 0 from the owner to a holder that waits for it or was paused there. It ends a pin.
func (c *Core) Give(holder string, now time.Time) ([]Decision, error) {
	if l := c.holderOf(MainDisplay); l != nil && l.Holder.ID == holder && l.Paused {
		c.ownerPinned, l.Paused = false, false
		return nil, nil
	}
	i := slices.IndexFunc(c.queue, func(w *Waiter) bool { return w.Request.Holder.ID == holder })
	if i < 0 || c.why(c.queue[i].Request, now) != ownerUses {
		return nil, ErrUnknown
	}
	w := c.queue[i]
	c.ownerPinned = false
	w.Request.Asked = now
	if !now.After(c.ownerSeen) {
		w.Request.Asked = c.ownerSeen.Add(1)
	}
	var out []Decision
	if d, ok := c.tryGrant(w.Request, now); ok {
		d.Waiter = w
		out = append(out, d)
		c.queue = slices.Delete(c.queue, i, i+1)
	}
	return append(out, c.Pump(now)...), nil
}

func (c *Core) reorder(now time.Time) {
	slices.SortStableFunc(c.queue, func(a, b *Waiter) int {
		ea, eb := c.effective(a, now), c.effective(b, now)
		if ea != eb {
			return eb - ea
		}
		if !a.Since.Equal(b.Since) {
			return a.Since.Compare(b.Since)
		}
		return strings.Compare(a.ID, b.ID)
	})
	for i, w := range c.queue {
		w.Position = i + 1
		w.Reason = c.why(w.Request, now)
	}
}

// Blockers are the holders a waiter waits for: leases holding its apps, resources or
// explicitly named display. A full display budget blocks on nobody in particular.
func (c *Core) Blockers(waiterID string) []Holder {
	i := slices.IndexFunc(c.queue, func(w *Waiter) bool { return w.ID == waiterID })
	if i < 0 {
		return nil
	}
	w := c.queue[i]
	var out []Holder
	add := func(l *Lease) {
		if l != nil && !slices.Contains(out, l.Holder) {
			out = append(out, l.Holder)
		}
	}
	for _, l := range c.sortedLeases() {
		for _, a := range w.Request.Apps {
			if slices.Contains(l.Apps, a) {
				add(l)
			}
		}
		for _, r := range w.Request.Resources {
			if r.Exclusive() && slices.Contains(l.Resources, r) {
				add(l)
			}
		}
	}
	if w.Request.Surface == SurfaceMain {
		add(c.holderOf(MainDisplay))
	} else if n, ok := w.Request.display(); ok {
		add(c.holderOf(n))
	}
	return out
}

// AppHolder is the lease that holds pkg, if any.
func (c *Core) AppHolder(pkg string) (Lease, bool) {
	for _, l := range c.sortedLeases() {
		if slices.Contains(l.Apps, pkg) {
			return *l, true
		}
	}
	return Lease{}, false
}

// Lease returns a copy of a live lease.
func (c *Core) Lease(id string) (Lease, bool) {
	l, ok := c.leases[id]
	if !ok {
		return Lease{}, false
	}
	out := *l
	out.Apps, out.Resources = slices.Clone(l.Apps), slices.Clone(l.Resources)
	out.CloneSlots, out.Users = maps.Clone(l.CloneSlots), maps.Clone(l.Users)
	return out, true
}

// Release ends a lease and grants whatever the queue can now take, in queue order.
func (c *Core) Release(id string, now time.Time) ([]Decision, error) {
	l, ok := c.leases[id]
	if !ok {
		return nil, ErrUnknown
	}
	delete(c.leases, id)
	if d := c.displays[l.Display]; d != nil && d.Created {
		d.IdleSince = now
	}
	return c.Pump(now), nil
}

func (c *Core) Cancel(waiterID string) bool {
	for i, w := range c.queue {
		if w.ID == waiterID {
			c.queue = slices.Delete(c.queue, i, i+1)
			return true
		}
	}
	return false
}

func (c *Core) Pump(now time.Time) []Decision {
	c.reorder(now)
	var out []Decision
	for i := 0; i < len(c.queue); {
		w := c.queue[i]
		if d, ok := c.tryGrant(w.Request, now); ok {
			d.Waiter = w
			out = append(out, d)
			c.queue = slices.Delete(c.queue, i, i+1)
			continue
		}
		i++
	}
	c.reorder(now)
	return out
}

func (c *Core) EnterAtomic(id string, now time.Time) {
	if l, ok := c.leases[id]; ok {
		l.atomicFrom = now
	}
}

func (c *Core) LeaveAtomic(id string) {
	if l, ok := c.leases[id]; ok {
		l.atomicFrom = time.Time{}
	}
}

// Check is what a holder calls at every call boundary.
func (c *Core) Check(id string, now time.Time) error {
	l, ok := c.leases[id]
	switch {
	case !ok:
		return ErrUnknown
	case l.Revoked:
		return ErrRevoked
	case l.Lost:
		return ErrDisplayLost
	case l.Paused:
		return ErrPaused
	case l.Preempt:
		if !l.atomicFrom.IsZero() && now.Sub(l.atomicFrom) < l.AtomicMax {
			return nil
		}
		return ErrPreempted
	}
	return nil
}

func (c *Core) Pause(id string, on bool) error {
	l, ok := c.leases[id]
	if !ok {
		return ErrUnknown
	}
	l.Paused = on
	return nil
}

func (c *Core) Revoke(id string) error {
	l, ok := c.leases[id]
	if !ok {
		return ErrUnknown
	}
	l.Revoked = true
	return nil
}

// DisplaysLost marks every lease on a virtual display lost and forgets those displays,
// as after a system app restart.
func (c *Core) DisplaysLost(present []int) []string {
	var lost []string
	for id, d := range c.displays {
		if id == MainDisplay || slices.Contains(present, id) {
			continue
		}
		_ = d
		delete(c.displays, id)
	}
	for _, l := range c.sortedLeases() {
		if _, ok := c.displays[l.Display]; !ok {
			l.Lost = true
			lost = append(lost, l.ID)
		}
	}
	return lost
}

// Idle returns virtual displays without a holder for longer than the idle limit; the
// manager removes them from the device and calls Forget.
func (c *Core) Idle(now time.Time) []int {
	var out []int
	for id, d := range c.displays {
		if id == MainDisplay || !d.Created || d.IdleSince.IsZero() || c.holderOf(id) != nil {
			continue
		}
		if now.Sub(d.IdleSince) >= idleDisplay {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

func (c *Core) Forget(display int) { delete(c.displays, display) }

func (c *Core) AddDisplay(id int) {
	if _, ok := c.displays[id]; !ok {
		c.displays[id] = &Display{ID: id}
	}
}

type Snapshot struct {
	Displays     []Display `json:"displays"`
	Leases       []Lease   `json:"leases"`
	Queue        []Waiter  `json:"queue"`
	OwnerPresent bool      `json:"ownerPresent"`
	OwnerPinned  bool      `json:"ownerPinned" doc:"The owner took over display 0 and keeps it until released"`
	MaxDisplays  int       `json:"maxDisplays"`
}

func (c *Core) Snapshot(now time.Time) Snapshot {
	s := Snapshot{OwnerPresent: c.ownerPresent(now), OwnerPinned: c.ownerPinned, MaxDisplays: c.MaxDisplays, Displays: []Display{}, Leases: []Lease{}, Queue: []Waiter{}}
	for _, d := range c.displays {
		s.Displays = append(s.Displays, *d)
	}
	slices.SortFunc(s.Displays, func(a, b Display) int { return a.ID - b.ID })
	for _, l := range c.sortedLeases() {
		ll := *l
		ll.Apps, ll.Resources = slices.Clone(l.Apps), slices.Clone(l.Resources)
		ll.CloneSlots, ll.Users = maps.Clone(l.CloneSlots), maps.Clone(l.Users)
		s.Leases = append(s.Leases, ll)
	}
	for _, w := range c.queue {
		s.Queue = append(s.Queue, *w)
	}
	return s
}

// Driver is who uses a display other than the owner, the way the panel shows it: nobody while the owner keeps display 0.
func (s Snapshot) Driver(display int) (Holder, bool) {
	if display == MainDisplay && s.OwnerPinned {
		return Holder{}, false
	}
	for _, l := range s.Leases {
		if l.Display == display && !l.Revoked && !l.Lost && !l.Paused && l.Holder.Kind != KindOwner {
			return l.Holder, true
		}
	}
	return Holder{}, false
}
