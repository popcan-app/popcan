package deviceapi

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"sync"
	"time"
)

const (
	maxScreenHeader   = 4 << 10
	screenChunk       = 32 << 10
	screenChunkQueue  = 4
	DefaultFlushAfter = 15 * time.Millisecond
	maxScreenSide     = 16384
)

type ScreenRequest struct {
	Display        int `json:"display"`
	MaxSize        int `json:"maxSize,omitempty"`
	BitRate        int `json:"bitRate,omitempty"`
	MaxFPS         int `json:"maxFps,omitempty"`
	IFrameInterval int `json:"iFrameInterval,omitempty"`
}

func (r ScreenRequest) Validate() error {
	ok := r.Display >= 0 && r.Display <= 1_000_000 &&
		r.MaxSize >= 0 && r.MaxSize <= 4096 &&
		(r.BitRate == 0 || r.BitRate >= 100_000 && r.BitRate <= 100_000_000) &&
		r.MaxFPS >= 0 && r.MaxFPS <= 120 &&
		r.IFrameInterval >= 0 && r.IFrameInterval <= 3600
	if !ok {
		return ErrInvalid
	}
	return nil
}

type ScreenHeader struct {
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Codec   string `json:"codec"`
	Display int    `json:"display"`
}

type screenReply struct {
	OK      bool   `json:"ok"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Codec   string `json:"codec"`
	Format  string `json:"format"`
	Display int    `json:"display"`
	Error   *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func DecodeScreenHeader(line []byte) (ScreenHeader, error) {
	var r screenReply
	if len(line) > maxScreenHeader || json.Unmarshal(line, &r) != nil {
		return ScreenHeader{}, ErrProtocol
	}
	if !r.OK {
		e := &Error{Code: "internal"}
		if r.Error != nil {
			if validCode(r.Error.Code) {
				e.Code = r.Error.Code
			}
			e.Message = truncate(r.Error.Message, maxErrorMessage)
		}
		return ScreenHeader{}, e
	}
	if r.Codec != "h264" || r.Format != "annexb" || r.Width < 1 || r.Width > maxScreenSide ||
		r.Height < 1 || r.Height > maxScreenSide || r.Display < 0 || r.Display > 1_000_000 {
		return ScreenHeader{}, ErrProtocol
	}
	return ScreenHeader{Width: r.Width, Height: r.Height, Codec: r.Codec, Display: r.Display}, nil
}

type ScreenOptions struct {
	MaxAccessUnit int
	FlushAfter    time.Duration
}

type Screen struct {
	conn   io.ReadWriteCloser
	header ScreenHeader
	split  *Splitter
	flush  time.Duration
	chunks chan []byte
	ready  []AccessUnit
	wmu    sync.Mutex
	once   sync.Once
	done   bool
}

func OpenScreen(ctx context.Context, conn io.ReadWriteCloser, req ScreenRequest, o ScreenOptions) (*Screen, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	if o.FlushAfter <= 0 {
		o.FlushAfter = DefaultFlushAfter
	}
	line, err := json.Marshal(req)
	if err != nil {
		return nil, ErrInvalid
	}
	if d, ok := conn.(deadlineConn); ok {
		stop := context.AfterFunc(ctx, func() { _ = d.SetDeadline(time.Unix(1, 0)) })
		defer func() {
			if stop() {
				_ = d.SetDeadline(time.Time{})
			}
		}()
	}
	if _, err := conn.Write(append(line, '\n')); err != nil {
		return nil, ctxOr(ctx, ErrClosed)
	}
	br := bufio.NewReaderSize(conn, screenChunk)
	head, err := readLine(br, maxScreenHeader)
	if err != nil {
		return nil, ctxOr(ctx, classify(err))
	}
	h, err := DecodeScreenHeader(head)
	if err != nil {
		return nil, err
	}
	s := &Screen{conn: conn, header: h, split: NewSplitter(o.MaxAccessUnit), flush: o.FlushAfter, chunks: make(chan []byte, screenChunkQueue)}
	go s.read(br)
	return s, nil
}

func ctxOr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (s *Screen) read(r io.Reader) {
	defer close(s.chunks)
	defer func() { _ = recover() }()
	for {
		buf := make([]byte, screenChunk)
		n, err := r.Read(buf)
		if n > 0 {
			s.chunks <- buf[:n]
		}
		if err != nil {
			return
		}
	}
}

func (s *Screen) Header() ScreenHeader { return s.header }

func (s *Screen) Next(ctx context.Context) (AccessUnit, error) {
	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	add := func(u AccessUnit) { s.ready = append(s.ready, u) }
	for len(s.ready) == 0 {
		if s.done {
			return AccessUnit{}, ErrClosed
		}
		var flush <-chan time.Time
		if s.split.Pending() {
			if timer == nil {
				timer = time.NewTimer(s.flush)
			}
			flush = timer.C
		}
		select {
		case <-ctx.Done():
			return AccessUnit{}, ctx.Err()
		case b, ok := <-s.chunks:
			if !ok {
				s.done = true
				s.split.Flush(add)
				continue
			}
			s.split.Write(b, add)
			if timer != nil {
				timer.Stop()
				timer = nil
			}
		case <-flush:
			timer = nil
			s.split.Flush(add)
		}
	}
	u := s.ready[0]
	s.ready[0] = AccessUnit{}
	s.ready = s.ready[1:]
	return u, nil
}

var keyframeRequest = []byte("{\"keyframe\":true}\n")

func (s *Screen) RequestKeyframe() error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if _, err := s.conn.Write(keyframeRequest); err != nil {
		return ErrClosed
	}
	return nil
}

func (s *Screen) Close() error {
	var err error
	s.once.Do(func() {
		err = s.conn.Close()
		go func() {
			for range s.chunks {
			}
		}()
	})
	if err != nil {
		return ErrClosed
	}
	return nil
}
