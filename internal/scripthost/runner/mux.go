package runner

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"sync"
	"time"
)

const (
	typeOpen  = 0
	typeData  = 1
	typeClose = 2
	// typeBundle opens a session of the supervisor's bundler instead of a runner.
	typeBundle = 3

	headerBytes = 9
	maxData     = 1 << 20
	maxBuffered = MaxFrame + 2*maxData
	maxReason   = 64

	defaultGrace = 10 * time.Second
)

var (
	errLink     = errors.New("runner: the link to the supervisor was lost")
	errOverflow = errors.New("runner: the script sent more than it waits for")
)

type exitError struct{ reason string }

func (e *exitError) Error() string { return "runner: the script process ended: " + e.reason }

type mux struct {
	rw      io.ReadWriteCloser
	writing sync.Mutex
	gone    chan struct{}

	mu      sync.Mutex
	streams map[uint32]*stream
	closing map[uint32]*time.Timer
	next    uint32
	err     error
	idle    *time.Timer
	after   time.Duration
	grace   time.Duration
}

func newMux(rw io.ReadWriteCloser, idle time.Duration) *mux {
	m := &mux{rw: rw, gone: make(chan struct{}), streams: map[uint32]*stream{}, closing: map[uint32]*time.Timer{}, after: idle, grace: defaultGrace}
	m.mu.Lock()
	m.idle = time.AfterFunc(idle, m.rest)
	m.mu.Unlock()
	go m.read()
	return m
}

func (m *mux) rest() {
	m.end(errLink, true)
}

func (m *mux) fail(err error) { m.end(err, false) }

func (m *mux) end(err error, unlessBusy bool) {
	m.mu.Lock()
	if m.err != nil || unlessBusy && len(m.streams) > 0 {
		m.mu.Unlock()
		return
	}
	m.err = err
	open := m.streams
	m.streams = map[uint32]*stream{}
	for _, t := range m.closing {
		t.Stop()
	}
	m.closing = map[uint32]*time.Timer{}
	m.idle.Stop()
	m.mu.Unlock()
	for _, s := range open {
		s.end(err)
	}
	go func() {
		_ = m.rw.Close()
		close(m.gone)
	}()
}

func (m *mux) send(id uint32, kind byte, data []byte) error {
	b := make([]byte, headerBytes, headerBytes+len(data))
	binary.BigEndian.PutUint32(b, id)
	b[4] = kind
	binary.BigEndian.PutUint32(b[5:], uint32(len(data)))
	m.writing.Lock()
	defer m.writing.Unlock()
	stuck := time.AfterFunc(m.grace, func() { m.fail(errLink) })
	defer stuck.Stop()
	if _, err := m.rw.Write(append(b, data...)); err != nil {
		m.fail(errLink)
		return errLink
	}
	return nil
}

func (m *mux) open(zone string) (Conn, error) { return m.openAs(typeOpen, []byte(zone)) }

func (m *mux) openAs(kind byte, data []byte) (Conn, error) {
	m.mu.Lock()
	if m.err != nil {
		m.mu.Unlock()
		return nil, m.err
	}
	for used := true; used; {
		m.next++
		_, open := m.streams[m.next]
		_, closing := m.closing[m.next]
		used = open || closing
	}
	s := &stream{m: m, id: m.next}
	s.more = sync.NewCond(&s.mu)
	m.streams[s.id] = s
	m.idle.Stop()
	m.mu.Unlock()
	if err := m.send(s.id, kind, data); err != nil {
		return nil, err
	}
	return s, nil
}

func readMuxFrame(r io.Reader) (id uint32, kind byte, data []byte, err error) {
	var head [headerBytes]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, 0, nil, errLink
	}
	size := binary.BigEndian.Uint32(head[5:])
	if size > maxData || head[4] > typeClose {
		return 0, 0, nil, errFrame
	}
	data = make([]byte, size)
	if _, err := io.ReadFull(r, data); err != nil {
		return 0, 0, nil, errLink
	}
	return binary.BigEndian.Uint32(head[:]), head[4], data, nil
}

func (m *mux) read() {
	for {
		id, kind, data, err := readMuxFrame(m.rw)
		if err != nil {
			m.fail(errLink)
			return
		}
		m.mu.Lock()
		s := m.streams[id]
		if kind == typeClose {
			if t, ok := m.closing[id]; ok {
				t.Stop()
				delete(m.closing, id)
			}
			m.drop(id)
		}
		m.mu.Unlock()
		switch {
		case s == nil:
		case kind == typeClose:
			s.end(&exitError{clip(string(data), maxReason)})
		case kind == typeData && !s.push(data):
			s.end(errOverflow)
			go s.abort()
		}
	}
}

// forget drops a stream this side ends. The supervisor must confirm that within the grace time, or it is taken for stuck.
func (m *mux) forget(id uint32) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.drop(id) {
		return false
	}
	m.closing[id] = time.AfterFunc(m.grace, func() { m.fail(errLink) })
	return true
}

// drop needs m.mu.
func (m *mux) drop(id uint32) bool {
	if _, ok := m.streams[id]; !ok {
		return false
	}
	delete(m.streams, id)
	if len(m.streams) == 0 && m.err == nil {
		m.idle.Reset(m.after)
	}
	return true
}

type stream struct {
	m  *mux
	id uint32

	mu   sync.Mutex
	more *sync.Cond
	buf  bytes.Buffer
	err  error
}

func (s *stream) push(b []byte) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return true
	}
	if s.buf.Len()+len(b) > maxBuffered {
		return false
	}
	s.buf.Write(b)
	s.more.Broadcast()
	return true
}

func (s *stream) end(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err == nil {
		s.err = err
	}
	s.more.Broadcast()
}

func (s *stream) Read(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for s.buf.Len() == 0 && s.err == nil {
		s.more.Wait()
	}
	if s.buf.Len() == 0 {
		return 0, s.err
	}
	return s.buf.Read(p)
}

func (s *stream) Write(p []byte) (int, error) {
	for n := 0; n < len(p); {
		s.mu.Lock()
		err := s.err
		s.mu.Unlock()
		if err != nil {
			return n, err
		}
		end := min(n+maxData, len(p))
		if err := s.m.send(s.id, typeData, p[n:end]); err != nil {
			return n, err
		}
		n = end
	}
	return len(p), nil
}

func (s *stream) abort() {
	s.end(io.ErrClosedPipe)
	if s.m.forget(s.id) {
		_ = s.m.send(s.id, typeClose, nil)
	}
}

func (s *stream) Close() error {
	s.abort()
	s.mu.Lock()
	s.buf = bytes.Buffer{}
	s.mu.Unlock()
	return nil
}
