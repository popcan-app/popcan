package gate

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/s3"
)

type Options struct {
	Table    objects.Table
	Storages objects.Storages
	Dialer   objects.Dialer
	Clients  objects.Clients
	Now      func() time.Time
	Log      *slog.Logger
}

const (
	maxRequests = 256
	maxOfKey    = 64
	maxWaiting  = 1024
	// turnTime is how long a request waits for its turn.
	turnTime = 20 * time.Second
	// stillTime is how long the body of a request or an answer may stand still.
	stillTime = 2 * time.Minute
)

type gate struct {
	o       Options
	nobody  string
	sealing []byte
	all     chan struct{}
	tries   tries

	waiting atomic.Int64

	mu      sync.Mutex
	rooms   map[string]*room
	keys    map[string]*turns
	callers map[string]caller
}

type caller struct {
	of objects.Storage
	*s3.Caller
}

// turns are the requests of one key.
type turns struct {
	free chan struct{}
	used int
}

func New(o Options) objects.Gate {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &gate{
		o: o, nobody: rand.Text(), sealing: []byte(rand.Text()), all: make(chan struct{}, maxRequests), tries: tries{now: o.Now, of: map[netip.Prefix]*tried{}},
		rooms: map[string]*room{}, keys: map[string]*turns{}, callers: map[string]caller{},
	}
}

// caller is the connection to a storage. It is made anew when anything of the storage changed.
func (g *gate) caller(id string) (*s3.Caller, objects.Can, error) {
	s, ok := g.o.Storages.Storage(id)
	if !ok {
		return nil, objects.Can{}, objects.ErrAway
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	c, there := g.callers[id]
	if there && c.of.Address == s.Address && c.of.Region == s.Region && c.of.AccessKey == s.AccessKey && c.of.Secret.Equal(s.Secret) {
		return c.Caller, s.Can, nil
	}
	if there {
		c.Close()
	}
	c = caller{of: s, Caller: s3.Open(s3.Options{
		Address: s.Address, Region: s.Region, Key: s.AccessKey, Secret: s.Secret, Log: g.o.Log, Now: g.o.Now,
		Dial: func(ctx context.Context) (net.Conn, error) { return g.o.Dialer.Dial(ctx, id) },
	})}
	g.callers[id] = c
	return c.Caller, s.Can, nil
}

// turn waits until fewer than the most requests run, of this key and of all.
func (g *gate) turn(ctx context.Context, key string) (func(), error) {
	g.mu.Lock()
	t := g.keys[key]
	if t == nil {
		t = &turns{free: make(chan struct{}, maxOfKey)}
		g.keys[key] = t
	}
	t.used++
	g.mu.Unlock()
	done := func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if t.used--; t.used == 0 {
			delete(g.keys, key)
		}
	}
	if g.waiting.Add(1) > maxWaiting {
		g.waiting.Add(-1)
		done()
		return nil, objects.ErrSlow
	}
	defer g.waiting.Add(-1)
	late := time.NewTimer(turnTime)
	defer late.Stop()
	select {
	case t.free <- struct{}{}:
	case <-late.C:
		done()
		return nil, objects.ErrSlow
	case <-ctx.Done():
		done()
		return nil, objects.ErrSlow
	}
	select {
	case g.all <- struct{}{}:
		return func() { <-g.all; <-t.free; done() }, nil
	case <-late.C:
	case <-ctx.Done():
	}
	<-t.free
	done()
	return nil, objects.ErrSlow
}

// change runs do while the bucket cannot move, and tells who watches how it ended.
func (g *gate) change(ctx context.Context, bucket string, keys []string, grows, asked bool, do func(b objects.Bucket) error) (err error) {
	r, w, b, err := g.enter(ctx, bucket, keys, grows)
	if err != nil {
		return err
	}
	clear := false
	defer func() { r.leave(w, clear) }()
	if asked {
		g.o.Table.Wrote(bucket, 0, true)
	}
	err = do(b)
	clear = g.clear(b, err)
	return err
}

func (g *gate) clear(b objects.Bucket, err error) bool {
	if _, cut := errors.AsType[*s3.Cut](err); cut {
		s, ok := g.o.Storages.Storage(b.At.Storage)
		return ok && s.Can.RefusesHalf == objects.Yes
	}
	return !errors.Is(err, objects.ErrUnclear) && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)
}

type visit struct {
	g         *gate
	w         http.ResponseWriter
	r         *http.Request
	q         url.Values
	key       objects.Key
	claim     claim
	signer    s3.Signer
	id        string
	bucket    string
	name      string
	began     bool
	connected *http.ResponseController
}

func (g *gate) Serve(from objects.From, w http.ResponseWriter, r *http.Request) {
	v := &visit{g: g, w: w, r: r, id: rand.Text()[:16], connected: http.NewResponseController(w)}
	w.Header().Set("X-Amz-Request-Id", v.id)
	defer func() {
		if broken := recover(); broken != nil {
			g.o.Log.Error("the gate broke at a request", "id", v.id)
			v.no(errInternal)
		}
		_ = v.connected.SetWriteDeadline(time.Time{})
	}()
	if err := v.serve(from); err != nil {
		v.no(err)
	}
}

func (v *visit) serve(from objects.From) error {
	var addr netip.Addr
	if at, err := netip.ParseAddrPort(v.r.RemoteAddr); err == nil {
		addr = at.Addr().Unmap()
	}
	if from.Outside && v.g.tries.many(addr) {
		return errBusy
	}
	q, err := url.ParseQuery(v.r.URL.RawQuery)
	path, ok := strings.CutPrefix(v.r.URL.Path, "/")
	if err != nil || !ok {
		return errAddress
	}
	v.q = q
	if v.key, v.claim, v.signer, err = v.g.who(from, v.r, q); err != nil {
		if from.Outside && (errors.Is(err, errKey) || errors.Is(err, errSignature)) {
			v.g.tries.wrong(addr)
		}
		return err
	}
	v.g.o.Table.Used(v.key.ID, addr)
	v.bucket, v.name, _ = strings.Cut(path, "/")
	if v.bucket == "" && path != "" {
		return errName
	}
	if v.name != "" {
		if len(v.name) > s3.MaxKey {
			return errNameLong
		}
		if !s3.Name(v.name) {
			return errName
		}
	}
	if v.claim.inQuery {
		v.unfold()
	}
	do, err := v.route()
	if err != nil {
		return err
	}
	return do(v)
}

// unfold puts headers a client signed into the address back where they belong. A checksum there is that of no body.
func (v *visit) unfold() {
	for name, values := range v.q {
		low := strings.ToLower(name)
		if !strings.HasPrefix(low, "x-amz-") {
			continue
		}
		if !signature[name] && !strings.HasPrefix(low, checksum) && len(v.r.Header.Values(low)) == 0 {
			for _, x := range values {
				v.r.Header.Add(low, x)
			}
		}
		delete(v.q, name)
	}
}

var signature = map[string]bool{
	"X-Amz-Algorithm": true, "X-Amz-Credential": true, "X-Amz-Date": true, "X-Amz-Expires": true, "X-Amz-SignedHeaders": true,
	"X-Amz-Signature": true, "X-Amz-Content-Sha256": true,
}

// tries counts wrong signatures by the address they came from.
type tries struct {
	now func() time.Time
	mu  sync.Mutex
	of  map[netip.Prefix]*tried
}

type tried struct {
	since time.Time
	n     int
}

const (
	maxTries     = 20
	maxAddresses = 4096
)

func whose(addr netip.Addr) netip.Prefix {
	bits := 32
	if addr.Is6() {
		bits = 64
	}
	p, err := addr.Prefix(bits)
	if err != nil {
		return netip.Prefix{}
	}
	return p
}

func (t *tries) many(addr netip.Addr) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	x := t.of[whose(addr)]
	return x != nil && x.n >= maxTries && t.now().Sub(x.since) < time.Minute
}

func (t *tries) wrong(addr netip.Addr) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now, who := t.now(), whose(addr)
	x := t.of[who]
	if x == nil || now.Sub(x.since) >= time.Minute {
		if x == nil && len(t.of) >= maxAddresses {
			for a, y := range t.of {
				if now.Sub(y.since) >= time.Minute {
					delete(t.of, a)
				}
			}
			if len(t.of) >= maxAddresses {
				clear(t.of)
			}
		}
		x = &tried{since: now}
		t.of[who] = x
	}
	x.n++
}
