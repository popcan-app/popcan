package carry

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"
)

const (
	ready   = 8
	parked  = 32
	refresh = 30 * time.Second
	maxJob  = 64
)

type place struct {
	job string
	at  netip.Addr
}

// ErrEnded is a job the main machine does not know, or no longer.
var ErrEnded = errors.New("carry: the job is over")

type job struct {
	idle   chan *idle
	over   chan struct{}
	parked atomic.Int32
}

// Hub is the main machine's end of wire.PortCopies: a machine of a running job lends it connections to its own socket.
type Hub struct {
	mu   sync.Mutex
	jobs map[place]*job
}

type hello struct {
	Job string `json:"job"`
}

// Open begins a job at a machine. Its Dial waits for a connection the machine lends, end lets go of them all.
func (h *Hub) Open(id string, at netip.Addr) (dial Dial, end func()) {
	j := &job{idle: make(chan *idle), over: make(chan struct{})}
	p := place{id, at}
	h.mu.Lock()
	if h.jobs == nil {
		h.jobs = map[place]*job{}
	}
	if old := h.jobs[p]; old != nil {
		close(old.over)
	}
	h.jobs[p] = j
	h.mu.Unlock()
	return j.dial, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.jobs[p] == j {
			delete(h.jobs, p)
			close(j.over)
		}
	}
}

// Expects says whether a machine has a part in a job that runs.
func (h *Hub) Expects(at netip.Addr) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for p := range h.jobs {
		if p.at == at {
			return true
		}
	}
	return false
}

func (j *job) dial(ctx context.Context) (net.Conn, error) {
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-j.over:
			return nil, ErrEnded
		case i := <-j.idle:
			if i.take(yes) {
				return i.c, nil
			}
		}
	}
}

// Serve takes the connections machines lend until ctx ends.
func (h *Hub) Serve(ctx context.Context, l net.Listener) error {
	defer context.AfterFunc(ctx, func() { _ = l.Close() })()
	var all sync.WaitGroup
	defer all.Wait()
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		all.Go(func() { h.park(ctx, c) })
	}
}

func (h *Hub) park(ctx context.Context, c net.Conn) {
	from, err := netip.ParseAddrPort(c.RemoteAddr().String())
	if err != nil || !h.Expects(from.Addr()) {
		_ = c.Close()
		return
	}
	_ = c.SetDeadline(time.Now().Add(greet))
	var m hello
	if readLine(c, &m) != nil || len(m.Job) > maxJob {
		_ = c.Close()
		return
	}
	h.mu.Lock()
	j := h.jobs[place{m.Job, from.Addr()}]
	h.mu.Unlock()
	if j == nil {
		_, _ = c.Write([]byte{no})
		_ = c.Close()
		return
	}
	defer j.parked.Add(-1)
	if j.parked.Add(1) > parked {
		_ = c.Close()
		return
	}
	_ = c.SetDeadline(time.Time{})
	i := &idle{c: c, dead: make(chan struct{})}
	go i.watch()
	select {
	case j.idle <- i:
	case <-i.dead:
	case <-ctx.Done():
		_ = c.Close()
	case <-j.over:
		if i.take(no) {
			_ = c.Close()
		}
	}
}

// idle is a connection nobody uses yet. It is watched, so that a dead one is not handed out. dead closes when the watch
// is over.
type idle struct {
	c     net.Conn
	dead  chan struct{}
	alive bool
}

func (i *idle) watch() {
	defer close(i.dead)
	n, err := i.c.Read(make([]byte, 1))
	var late net.Error
	if i.alive = n == 0 && errors.As(err, &late) && late.Timeout(); !i.alive {
		_ = i.c.Close()
	}
}

// take ends the watch and says the answer. Only whoever has got the connection calls it.
func (i *idle) take(answer byte) bool {
	_ = i.c.SetReadDeadline(time.Unix(1, 0))
	<-i.dead
	if !i.alive {
		return false
	}
	_ = i.c.SetDeadline(time.Now().Add(greet))
	if _, err := i.c.Write([]byte{answer}); err != nil {
		_ = i.c.Close()
		return false
	}
	_ = i.c.SetDeadline(time.Time{})
	return true
}

// Lend is the other machine's end: it keeps connections ready at the main machine and joins each that is used with the
// socket here. It returns ErrEnded when the job is over.
func Lend(ctx context.Context, id string, main, socket Dial) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var all sync.WaitGroup
	defer all.Wait()
	waiting := make(chan struct{}, ready)
	for {
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case waiting <- struct{}{}:
		}
		all.Go(func() {
			free := sync.OnceFunc(func() { <-waiting })
			defer free()
			switch err := lend(ctx, id, main, socket, free); {
			case errors.Is(err, ErrEnded):
				cancel(ErrEnded)
			case err != nil:
				select {
				case <-ctx.Done():
				case <-time.After(firstWait):
				}
			}
		})
	}
}

func lend(ctx context.Context, id string, main, socket Dial, taken func()) error {
	c, err := main(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { _ = c.Close() })()
	_ = c.SetDeadline(time.Now().Add(refresh))
	if err := writeLine(c, hello{id}); err != nil {
		return err
	}
	answer := make([]byte, 1)
	if _, err := io.ReadFull(c, answer); err != nil {
		var late net.Error
		if errors.As(err, &late) && late.Timeout() {
			return nil
		}
		return err
	}
	if answer[0] != yes {
		return ErrEnded
	}
	_ = c.SetDeadline(time.Time{})
	taken()
	here, err := socket(ctx)
	if err != nil {
		return err
	}
	defer here.Close()
	defer context.AfterFunc(ctx, func() { _ = here.Close() })()
	join(here, c, nil)
	return nil
}
