package traffic

import (
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	RingSize = 2000
	BodyCap  = 256 * 1024
)

type Flow struct {
	ID        uint64            `json:"id"`
	Package   string            `json:"package"`
	Work      string            `json:"work,omitempty" doc:"The work that held the app when the flow ended"`
	UID       int               `json:"uid"`
	Host      string            `json:"host"`
	Dst       string            `json:"dst"`
	Decrypted bool              `json:"decrypted"`
	Exit      string            `json:"exit,omitempty"`
	Rule      string            `json:"rule,omitempty"`
	Reason    string            `json:"reason"`
	Method    string            `json:"method,omitempty"`
	URL       string            `json:"url,omitempty"`
	Status    int               `json:"status,omitempty"`
	ReqHead   map[string]string `json:"reqHeaders,omitempty"`
	RespHead  map[string]string `json:"respHeaders,omitempty"`
	ReqBody   []byte            `json:"-"`
	RespBody  []byte            `json:"-"`
	ReqSize   int64             `json:"reqSize"`
	RespSize  int64             `json:"respSize"`
	Truncated bool              `json:"truncated"`
	Replay    bool              `json:"replay,omitempty" doc:"Popcan sent this request again for an agent or a skill, with the app's own headers"`
	Error     string            `json:"error,omitempty"`
	Start     time.Time         `json:"start"`
	Duration  time.Duration     `json:"duration"`
}

type FlowFilter struct {
	Package string
	Work    string
	Host    string
	Exit    string
	Rule    string
	After   uint64
	Limit   int
}

type Ring struct {
	mu   sync.Mutex
	buf  []Flow
	next int
	full bool
	seq  uint64
	subs map[int]chan Flow
	sid  int
	hide func(Flow) Flow
}

// Hide is applied to every flow an agent or a skill reads: OfWork and View.
func (r *Ring) Hide(f func(Flow) Flow) {
	r.mu.Lock()
	r.hide = f
	r.mu.Unlock()
}

// View is Get for agents and skills.
func (r *Ring) View(id uint64) (Flow, bool) {
	f, ok := r.Get(id)
	r.mu.Lock()
	hide := r.hide
	r.mu.Unlock()
	if ok && hide != nil {
		f = hide(f)
	}
	return f, ok
}

func NewRing(size int) *Ring {
	if size <= 0 {
		size = RingSize
	}
	return &Ring{buf: make([]Flow, size), subs: map[int]chan Flow{}}
}

var redact = map[string]bool{"authorization": true, "cookie": true, "set-cookie": true, "proxy-authorization": true, "x-api-key": true}

func clean(h map[string]string) map[string]string {
	if h == nil {
		return nil
	}
	out := make(map[string]string, len(h))
	for k, v := range h {
		if redact[strings.ToLower(k)] {
			v = "[redacted]"
		}
		out[k] = v
	}
	return out
}

func capBody(b []byte) ([]byte, bool) {
	if len(b) <= BodyCap {
		return b, false
	}
	return b[:BodyCap], true
}

func (r *Ring) Add(f Flow) uint64 {
	f.ReqHead, f.RespHead = clean(f.ReqHead), clean(f.RespHead)
	var t1, t2 bool
	f.ReqBody, t1 = capBody(f.ReqBody)
	f.RespBody, t2 = capBody(f.RespBody)
	f.Truncated = f.Truncated || t1 || t2
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	f.ID = r.seq
	r.buf[r.next] = f
	r.next = (r.next + 1) % len(r.buf)
	if r.next == 0 {
		r.full = true
	}
	for _, ch := range r.subs {
		select {
		case ch <- f:
		default:
		}
	}
	return f.ID
}

func (r *Ring) all() []Flow {
	if !r.full {
		return r.buf[:r.next]
	}
	out := make([]Flow, 0, len(r.buf))
	out = append(out, r.buf[r.next:]...)
	return append(out, r.buf[:r.next]...)
}

func (r *Ring) List(f FlowFilter) []Flow {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 200
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	src := r.all()
	out := []Flow{}
	for i := len(src) - 1; i >= 0 && len(out) < f.Limit; i-- {
		x := src[i]
		if x.ID <= f.After || (f.Package != "" && x.Package != f.Package) || (f.Work != "" && x.Work != f.Work) || (f.Host != "" && !strings.Contains(x.Host, f.Host)) || !f.exitMatches(x) || (f.Rule != "" && x.Rule != f.Rule) {
			continue
		}
		x.ReqBody, x.RespBody = nil, nil
		out = append(out, x)
	}
	return out
}

// Seq is the id of the newest flow, a mark later flows come after.
func (r *Ring) Seq() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.seq
}

// OfWork returns a work's flows after a mark, oldest first, with their bodies.
func (r *Ring) OfWork(work string, after uint64, limit int) []Flow {
	if work == "" || limit <= 0 {
		return nil
	}
	out, hide := r.ofWork(work, after, limit)
	if hide != nil {
		for i := range out {
			out[i] = hide(out[i])
		}
	}
	return out
}

func (r *Ring) ofWork(work string, after uint64, limit int) ([]Flow, func(Flow) Flow) {
	r.mu.Lock()
	defer r.mu.Unlock()
	src := r.all()
	var out []Flow
	for i := len(src) - 1; i >= 0 && src[i].ID > after; i-- {
		if src[i].Work == work {
			out = append(out, src[i])
		}
	}
	slices.Reverse(out)
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, r.hide
}

func (f FlowFilter) exitMatches(x Flow) bool {
	switch f.Exit {
	case "":
		return true
	case "direct":
		return x.Exit == "" || x.Exit == "direct"
	}
	return x.Exit == f.Exit
}

func (r *Ring) Get(id uint64) (Flow, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.all() {
		if x.ID == id {
			return x, true
		}
	}
	return Flow{}, false
}

func (r *Ring) Clear() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.buf {
		r.buf[i].ReqBody, r.buf[i].RespBody = nil, nil
		r.buf[i].ReqHead, r.buf[i].RespHead = nil, nil
		r.buf[i].URL = ""
		r.buf[i].ID = 0
	}
	r.buf = make([]Flow, len(r.buf))
	r.next = 0
	r.full = false
}

func (r *Ring) Subscribe() (<-chan Flow, func()) {
	ch := make(chan Flow, 64)
	r.mu.Lock()
	r.sid++
	id := r.sid
	r.subs[id] = ch
	r.mu.Unlock()
	return ch, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if _, ok := r.subs[id]; ok {
			delete(r.subs, id)
			close(ch)
		}
	}
}
