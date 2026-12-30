// Package engine starts the program of local speech when somebody needs it and talks to it over its two sockets.
package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/speech/local"
)

const (
	hearSocket  = "recognize.sock"
	speakSocket = "speak.sock"

	brokenFor = 5 * time.Minute
)

var (
	errOff   = errors.New("speech: no program is installed")
	errStart = errors.New("speech: the program does not start")
	errSlow  = errors.New("speech: the program did not open its sockets in time")
	errHung  = errors.New("speech: the program closed the connection without an answer")
)

// Containers is the engine of this machine; docker.Voice is one. A role is a container of its own.
type Containers interface {
	Image(ctx context.Context, image string) (local.Program, error)
	Fetch(ctx context.Context, image string, said func(done, total int64)) error
	List(ctx context.Context, image string) ([]byte, error)
	Browser(ctx context.Context, image, dir string) error
	Start(ctx context.Context, role string, r local.Run) error
	Stop(ctx context.Context, role string) error
	Said(ctx context.Context, role string) []string
	RemoveImage(ctx context.Context, image string) error
}

type Options struct {
	Containers Containers
	// Sockets and Trial are folders for the sockets of the program in use and of one that is tried.
	Sockets string
	Trial   string
	// Wait is how long the program may take to open its sockets.
	Wait time.Duration
	Log  *slog.Logger
}

// Engine is the program in use.
type Engine struct {
	o    Options
	used *program
}

var _ local.Programs = (*Engine)(nil)

func New(o Options) *Engine {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	o.Wait = cmp.Or(o.Wait, 30*time.Second)
	return &Engine{o: o, used: &program{o: o, sockets: o.Sockets}}
}

func (e *Engine) Image(ctx context.Context, image string) (local.Program, error) {
	return e.o.Containers.Image(ctx, image)
}

func (e *Engine) Fetch(ctx context.Context, image string, said func(done, total int64)) error {
	err := e.o.Containers.Fetch(ctx, image, said)
	switch {
	case errors.Is(err, devices.ErrDiskFull):
		return local.ErrFull
	case errors.Is(err, devices.ErrUnsigned):
		return local.ErrUnsigned
	case errors.Is(err, devices.ErrDownload):
		return fmt.Errorf("%w: %w", local.ErrNetwork, err)
	case errors.Is(err, devices.ErrUnavailable):
		return local.ErrUnavailable
	}
	return err
}

func (e *Engine) List(ctx context.Context, image string) ([]byte, error) {
	return e.o.Containers.List(ctx, image)
}

func (e *Engine) Browser(ctx context.Context, image, dir string) error {
	return e.o.Containers.Browser(ctx, image, dir)
}

func (e *Engine) RemoveImage(ctx context.Context, image string) error {
	return e.o.Containers.RemoveImage(ctx, image)
}

func (e *Engine) Use(ctx context.Context, image, models string) error {
	// A trial that Popcan did not live to see the end of leaves its container.
	if err := e.o.Containers.Stop(ctx, local.TrialRole); err != nil {
		return err
	}
	return e.used.use(ctx, local.Run{Image: image, Models: models, Sockets: e.o.Sockets})
}

func (e *Engine) Changed() { e.used.mended() }

// program is one container and its sockets.
type program struct {
	o       Options
	role    string
	sockets string

	// starting lets one caller at a time start the container.
	starting sync.Mutex
	mu       sync.Mutex
	run      local.Run
	// broken says when a program answered that it does not start. It is left alone then until the models change, or for a
	// while: too little memory is no fault of theirs.
	broken map[string]time.Time
}

func (p *program) use(ctx context.Context, r local.Run) error {
	p.starting.Lock()
	defer p.starting.Unlock()
	p.mu.Lock()
	same := p.run == r
	p.run, p.broken = r, nil
	p.mu.Unlock()
	if same {
		return nil
	}
	return p.o.Containers.Stop(ctx, p.role)
}

func (p *program) mended() {
	p.mu.Lock()
	p.broken = nil
	p.mu.Unlock()
}

func (p *program) wanted(socket string) (local.Run, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case p.run.Image == "":
		return p.run, errOff
	case time.Since(p.broken[socket]) < brokenFor:
		return p.run, errStart
	}
	return p.run, nil
}

func (p *program) breaks(socket string) {
	p.mu.Lock()
	if p.broken == nil {
		p.broken = map[string]time.Time{}
	}
	p.broken[socket] = time.Now()
	p.mu.Unlock()
	p.log("a program of local speech does not start")
}

func (p *program) log(what string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p.o.Log.Warn(what, "said", strings.Join(p.o.Containers.Said(ctx, p.role), " | "))
}

func asleep(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED)
}

// dial opens a socket and starts the container when nobody listens there.
func (p *program) dial(ctx context.Context, socket string) (net.Conn, error) {
	if _, err := p.wanted(socket); err != nil {
		return nil, err
	}
	var d net.Dialer
	at := filepath.Join(p.sockets, socket)
	c, err := d.DialContext(ctx, "unix", at)
	if err == nil || !asleep(err) {
		return c, err
	}
	p.starting.Lock()
	defer p.starting.Unlock()
	run, err := p.wanted(socket)
	if err != nil {
		return nil, err
	}
	end := time.Now().Add(p.o.Wait)
	var started time.Time
	for {
		if c, err := d.DialContext(ctx, "unix", at); err == nil || !asleep(err) {
			return c, err
		}
		if time.Now().After(end) {
			p.log("local speech did not start")
			return nil, errSlow
		}
		// One that was just ending is started again.
		if time.Since(started) > time.Second {
			if err := p.o.Containers.Start(ctx, p.role, run); err != nil {
				return nil, fmt.Errorf("%w: %w", local.ErrUnavailable, err)
			}
			started = time.Now()
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// talk opens a connection and does do on it, once more when it closed without an answer: the program was just ending or it crashed.
func (p *program) talk(ctx context.Context, socket string, do func(net.Conn) error) error {
	for try := 0; ; try++ {
		err := p.once(ctx, socket, do)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		switch {
		case errors.Is(err, errStart):
			if _, werr := p.wanted(socket); werr == nil {
				p.breaks(socket)
			}
			return err
		case !errors.Is(err, errHung):
			return err
		case try > 0:
			p.log("local speech ended without an answer")
			return err
		}
	}
}

func (p *program) once(ctx context.Context, socket string, do func(net.Conn) error) error {
	c, err := p.dial(ctx, socket)
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	defer func() { _ = c.Close() }()
	return do(c)
}

// hung is what a broken connection means before anything was answered.
func hung(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.EPIPE) || errors.Is(err, syscall.ECONNRESET) {
		return fmt.Errorf("%w: %w", errHung, err)
	}
	return err
}

// refused is what a code of either program means for the caller.
func refused(code string) error {
	switch code {
	case "busy":
		return ai.ErrBusy
	case "language", "voice", "input", "request", "empty":
		return ai.ErrRejected
	case "limit", "length":
		return ai.ErrTooLarge
	case "timeout":
		return ai.ErrTimeout
	case "start":
		return errStart
	}
	return ai.ErrFailed
}
