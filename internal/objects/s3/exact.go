package s3

import (
	"errors"
	"io"
	"sync"

	"github.com/popcan-app/popcan/internal/objects"
)

const hold = 64 << 10

// exact gives exactly size bytes of src and holds the last ones back until src has ended without an error. So whatever
// src finds wrong at its end, the storage never got the whole body.
type exact struct {
	mu       sync.Mutex
	src      io.Reader
	left     int64
	buf      []byte
	from, to int
	ended    bool
	err      error
}

func newExact(src io.Reader, size int64) (*exact, error) {
	if size < 0 {
		return nil, objects.ErrInvalid
	}
	e := &exact{src: src, left: size, buf: make([]byte, min(size+1, hold))}
	if e.fill(); e.err != nil {
		return nil, e.err
	}
	return e, nil
}

func (e *exact) fill() {
	if e.from > 0 {
		e.to = copy(e.buf, e.buf[e.from:e.to])
		e.from = 0
	}
	for e.to < len(e.buf) && !e.ended && e.err == nil {
		n, err := e.src.Read(e.buf[e.to:])
		e.to += n
		e.left -= int64(n)
		switch {
		case e.left < 0:
			e.err = objects.ErrInvalid
		case errors.Is(err, io.EOF):
			if e.ended = true; e.left > 0 {
				e.err = objects.ErrInvalid
			}
		case err != nil:
			e.err = err
		}
	}
}

func (e *exact) Read(p []byte) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for e.err == nil {
		free := e.to - e.from
		if !e.ended {
			free -= len(e.buf) / 2
		}
		if free > 0 {
			n := copy(p, e.buf[e.from:e.from+free])
			e.from += n
			return n, nil
		}
		if e.ended {
			return 0, io.EOF
		}
		e.fill()
	}
	return 0, e.err
}

func (*exact) Close() error { return nil }

func (e *exact) failed() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.err
}
