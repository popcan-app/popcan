package rest

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/ids"
)

const (
	// stays is how long a run may ask for nothing before its id opens nothing any more.
	stays = 6 * time.Hour
	// maxAtOnce is far more than the program asks at the same time.
	maxAtOnce = 32
)

// Door answers the runs of the program. It is safe for concurrent use.
type Door struct {
	now   func() time.Time
	srv   *http.Server
	calls chan net.Conn
	over  chan struct{}
	end   func()

	mu   sync.Mutex
	runs map[string]*Run
}

// New is a door without a port: only Dial leads to it.
func New(now func() time.Time) *Door {
	d := &Door{now: now, calls: make(chan net.Conn), over: make(chan struct{}), runs: map[string]*Run{}}
	d.end = sync.OnceFunc(func() { close(d.over) })
	d.srv = &http.Server{Handler: d, ReadHeaderTimeout: 30 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 8 << 10}
	d.srv.Protocols = new(http.Protocols)
	d.srv.Protocols.SetHTTP1(true)
	go func() { _ = d.srv.Serve(listener{d}) }()
	return d
}

func (d *Door) Close() {
	d.end()
	_ = d.srv.Close()
}

// Dial is the connection of a run to Host and Port.
func (d *Door) Dial(ctx context.Context) (net.Conn, error) {
	here, there := net.Pipe()
	select {
	case d.calls <- there:
		return here, nil
	case <-d.over:
		return nil, net.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type listener struct{ d *Door }

func (l listener) Accept() (net.Conn, error) {
	select {
	case c := <-l.d.calls:
		return c, nil
	case <-l.d.over:
		return nil, net.ErrClosed
	}
}

func (l listener) Close() error   { l.d.end(); return nil }
func (l listener) Addr() net.Addr { return nowhere{} }

type nowhere struct{}

func (nowhere) Network() string { return "pipe" }
func (nowhere) String() string  { return Host }

// Run is one way to one area.
type Run struct {
	files Files
	id    string
	d     *Door

	mu    sync.Mutex
	last  time.Time
	busy  int
	first error
}

// Open makes a way to files that ends by itself.
func (d *Door) Open(files Files) *Run {
	r := &Run{files: files, id: ids.New(""), d: d, last: d.now()}
	d.mu.Lock()
	defer d.mu.Unlock()
	for id, old := range d.runs {
		if old.idle() {
			delete(d.runs, id)
		}
	}
	d.runs[r.id] = r
	return r
}

// URL is the repository in the program's words.
func (r *Run) URL() string {
	return "rest:http://" + net.JoinHostPort(Host, "8000") + "/" + r.id + "/"
}

// Why is what went wrong first, nil when nothing did.
func (r *Run) Why() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.first
}

func (r *Run) idle() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.busy == 0 && r.d.now().Sub(r.last) > stays
}

func (r *Run) enter() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.busy >= maxAtOnce {
		return false
	}
	r.busy++
	r.last = r.d.now()
	return true
}

func (r *Run) leave() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.busy--
	r.last = r.d.now()
}

// lasting are the errors no second try of the same request helps against. The others are only the cause of a failure when
// the program gave up, and what it did after them makes them void.
func lasting(err error) bool {
	return errors.Is(err, engine.ErrSignedOut) || errors.Is(err, engine.ErrRefused) || errors.Is(err, engine.ErrNoSpace)
}

// saw keeps the cause for Why. One that lasts is never replaced by one that may pass.
func (r *Run) saw(err error) {
	if !lasting(err) && !errors.Is(err, engine.ErrLimited) && !errors.Is(err, engine.ErrFailed) {
		err = engine.ErrPlaceGone
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.first == nil || lasting(err) && !lasting(r.first) {
		r.first = err
	}
}

// well forgets a cause that passed.
func (r *Run) well() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.first != nil && !lasting(r.first) {
		r.first = nil
	}
}

func (d *Door) find(id string) *Run {
	d.mu.Lock()
	r := d.runs[id]
	d.mu.Unlock()
	if r == nil || r.idle() {
		return nil
	}
	return r
}

func (d *Door) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	id, name, _ := strings.Cut(strings.TrimPrefix(q.URL.Path, "/"), "/")
	r := d.find(id)
	if r == nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if !r.enter() {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	defer r.leave()
	r.serve(w, q, name)
}
