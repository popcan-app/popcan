package carry

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"sync"
	"time"
)

const maxOpen = 64

// End is one side: it gives the folder or takes it, and never both.
type End struct {
	Gives bool
	Dir   string
	// Deep are the folders whose files a deep comparison reads, all of them when there is none. Both sides have the same.
	Deep []string
	// Join is the command rsync starts for the other side, Join of this package.
	Join string
	Log  *slog.Logger

	// sync is flush but in tests.
	sync  func(dir string) error
	mu    sync.Mutex
	turn  string
	ctx   context.Context
	stop  context.CancelFunc
	works *sync.WaitGroup
	ends  map[int]*result
}

type result struct {
	end   chan told
	begun bool
}

// Serve answers on l until ctx ends.
func (e *End) Serve(ctx context.Context, l net.Listener) error {
	defer context.AfterFunc(ctx, func() { _ = l.Close() })()
	var all sync.WaitGroup
	defer all.Wait()
	places := make(chan struct{}, maxOpen)
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case places <- struct{}{}:
			all.Go(func() {
				defer func() { <-places }()
				defer c.Close()
				e.answer(ctx, c)
			})
		default:
			_ = c.Close()
		}
	}
}

func (e *End) answer(ctx context.Context, c net.Conn) {
	_ = c.SetDeadline(time.Now().Add(greet))
	var a ask
	if err := readLine(c, &a); err != nil || !a.ok() {
		_, _ = c.Write([]byte{no})
		return
	}
	if a.Do == doSize {
		if _, err := c.Write([]byte{yes}); err != nil {
			return
		}
		_ = c.SetDeadline(time.Time{})
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		stopped := alive(func() error {
			_, err := c.Write([]byte{'\n'})
			if err != nil {
				cancel()
			}
			return err
		})
		s, err := size(ctx, e.Dir)
		stopped()
		if err != nil {
			e.Log.Warn("the folder could not be measured", "err", err)
			return
		}
		_ = c.SetDeadline(time.Now().Add(greet))
		_ = writeLine(c, s)
		return
	}
	turn, end, works, ok := e.enter(ctx, a)
	if !ok {
		_, _ = c.Write([]byte{no})
		return
	}
	defer works.Done()
	if _, err := c.Write([]byte{yes}); err != nil {
		return
	}
	_ = c.SetDeadline(time.Time{})
	if a.Do == doTold {
		tell(turn, c, end)
		return
	}
	var t told
	var err error
	if e.Gives {
		t, err = e.give(turn, c, a)
	} else {
		t.Exit, err = e.take(turn, c, a)
	}
	if err != nil && turn.Err() == nil {
		e.Log.Warn("a round ended early", "kind", a.Kind, "part", a.Part, "exit", t.Exit, "err", err)
	}
	t.Ended, t.Fault = true, fault(err)
	end <- t
}

// enter joins the work of a turn. The first connection of a new turn waits until nothing of the old one is left, so
// that no two of them ever write to one file.
func (e *End) enter(ctx context.Context, a ask) (context.Context, chan told, *sync.WaitGroup, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if a.Turn != e.turn {
		if a.Do != doTold {
			return nil, nil, nil, false
		}
		if e.stop != nil {
			e.stop()
			e.works.Wait()
		}
		e.turn, e.works, e.ends = a.Turn, &sync.WaitGroup{}, map[int]*result{}
		e.ctx, e.stop = context.WithCancel(ctx)
	}
	r := e.ends[a.Part]
	switch {
	case a.Do == doTold && r == nil:
		r = &result{end: make(chan told, 1)}
		e.ends[a.Part] = r
	case a.Do == doRound && r != nil && !r.begun:
		r.begun = true
	default:
		return nil, nil, nil, false
	}
	e.works.Add(1)
	return e.ctx, r.end, e.works, true
}

// tell says how a round ended, and until then that this side lives.
func tell(ctx context.Context, c net.Conn, end chan told) {
	t := time.NewTicker(beat)
	defer t.Stop()
	for {
		var now told
		select {
		case <-ctx.Done():
			return
		case now = <-end:
		case <-t.C:
		}
		_ = c.SetWriteDeadline(time.Now().Add(maxSilent))
		if writeLine(c, now) != nil || now.Ended {
			return
		}
	}
}

func (e *End) contents(k kind) inFiles {
	if k != deep {
		return nil
	}
	return below(e.Deep)
}

func file(c net.Conn) (*os.File, error) {
	f, ok := c.(interface{ File() (*os.File, error) })
	if !ok {
		return nil, ErrFailed
	}
	return f.File()
}

func (e *End) take(ctx context.Context, c net.Conn, a ask) (int, error) {
	if a.Kind == check || a.Kind == deep {
		defer context.AfterFunc(ctx, func() { _ = c.Close() })()
		w := &lines{w: bufio.NewWriterSize(c, 32<<10)}
		defer alive(w.empty)()
		sync := flush
		if e.sync != nil {
			sync = e.sync
		}
		if err := sync(e.Dir); err != nil {
			return 0, errors.Join(ErrBroken, err)
		}
		return 0, errors.Join(list(ctx, e.Dir, e.contents(a.Kind), w), w.flush())
	}
	if a.Kind == fresh || a.Kind == over {
		if err := unlink(ctx, e.Dir); err != nil {
			return 0, err
		}
	}
	f, err := file(c)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	code, said, err := start(ctx, takes(a.Kind, e.Dir), f, f)
	if err != nil {
		return 0, err
	}
	return code, meaning(a.Kind, code, said)
}

func (e *End) give(ctx context.Context, c net.Conn, a ask) (told, error) {
	if a.Kind == check || a.Kind == deep {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		defer context.AfterFunc(ctx, func() { _ = c.Close() })()
		r, err := compare(ctx, e.Dir, e.contents(a.Kind), silence{c})
		return told{Report: &r}, err
	}
	f, err := file(c)
	if err != nil {
		return told{}, err
	}
	defer f.Close()
	var in io.Reader
	if a.Kind != whole {
		r, w := io.Pipe()
		defer r.Close()
		go func() { w.CloseWithError(names(ctx, e.Dir, a, w)) }()
		in = r
	}
	code, said, err := start(ctx, gives(a.Kind, e.Dir, e.Join), in, nil, f)
	if err != nil {
		return told{}, err
	}
	return told{Exit: code}, meaning(a.Kind, code, said)
}

// silence is a connection that has to say something once in a while.
type silence struct{ net.Conn }

func (s silence) Read(p []byte) (int, error) {
	_ = s.SetReadDeadline(time.Now().Add(maxSilent))
	n, err := s.Conn.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = errCut
	}
	return n, err
}

// lines is a list on its way. An empty line between two others says that a large file is being read: it never comes
// into the middle of one, and takes along what waits.
type lines struct {
	mu sync.Mutex
	w  *bufio.Writer
}

func (l *lines) Write(line []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(line)
}

func (l *lines) flush() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Flush()
}

func (l *lines) empty() error {
	_, err := l.Write([]byte{'\n'})
	return errors.Join(err, l.flush())
}

// alive says every beat that this side lives, until the returned function is called.
func alive(say func() error) func() {
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		t := time.NewTicker(beat)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if say() != nil {
					return
				}
			}
		}
	})
	return sync.OnceFunc(func() { close(done); wg.Wait() })
}
