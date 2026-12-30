package deviceapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

type Hello struct {
	Protocol string   `json:"protocol"`
	Version  int      `json:"version"`
	Features []string `json:"features"`
	UID      *uint32  `json:"uid,omitempty"`
	Ready    *bool    `json:"ready,omitempty"`
}

const (
	EventDeviceReady       = "device.ready"
	EventNotificationReady = "notification.ready"
)

func (h Hello) IsReady() bool { return h.Ready == nil || *h.Ready }

func (h Hello) Has(feature string) bool { return slices.Contains(h.Features, feature) }

type Event struct {
	Name string
	Data json.RawMessage
}

type Options struct {
	MaxLine      int
	EventBuffer  int
	HelloTimeout time.Duration
	// SendWithin is how long the phone may take to accept one line, 30 seconds when it is 0.
	SendWithin time.Duration
}

type reply struct {
	msg Message
	err error
}

// Client is a connection to the phone, or with ForAgent the same connection for calls made for an agent or a skill.
type Client struct {
	*link
	as string
	// files is the Android profile whose storage the calls about files mean.
	files int
}

type link struct {
	rwc     io.ReadWriteCloser
	opt     Options
	hello   Hello
	events  chan Event
	dropped atomic.Uint64
	next    atomic.Uint64

	turn chan struct{}

	mu      sync.Mutex
	pending map[uint64]chan reply
	err     error
	done    chan struct{}
}

type deadliner interface {
	SetWriteDeadline(t time.Time) error
}

func New(ctx context.Context, rwc io.ReadWriteCloser, opt Options) (*Client, error) {
	if opt.MaxLine <= 0 {
		opt.MaxLine = DefaultMaxLine
	}
	if opt.EventBuffer <= 0 {
		opt.EventBuffer = 256
	}
	if opt.HelloTimeout <= 0 {
		opt.HelloTimeout = 15 * time.Second
	}
	if opt.SendWithin <= 0 {
		opt.SendWithin = 30 * time.Second
	}
	c := &Client{link: &link{rwc: rwc, turn: make(chan struct{}, 1), opt: opt, events: make(chan Event, opt.EventBuffer), pending: map[uint64]chan reply{}, done: make(chan struct{})}}
	hello := make(chan error, 1)
	go c.read(hello)
	t := time.NewTimer(opt.HelloTimeout)
	defer t.Stop()
	select {
	case err := <-hello:
		if err != nil {
			_ = c.Close()
			return nil, err
		}
	case <-t.C:
		_ = c.Close()
		return nil, ErrProtocol
	case <-ctx.Done():
		_ = c.Close()
		return nil, ctx.Err()
	}
	return c, nil
}

func (c *link) Hello() Hello { return c.hello }

func (c *link) MaxLine() int { return c.opt.MaxLine }

func (c *link) Events() <-chan Event { return c.events }

func (c *link) Dropped() uint64 { return c.dropped.Load() }

func (c *link) Done() <-chan struct{} { return c.done }

func (c *link) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

func (c *link) Close() error {
	c.fail(ErrClosed)
	return c.rwc.Close()
}

func (c *link) fail(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return
	}
	c.err = err
	for id, ch := range c.pending {
		ch <- reply{err: err}
		delete(c.pending, id)
	}
	close(c.done)
}

func (c *link) read(hello chan<- error) {
	sawHello := false
	defer func() {
		if r := recover(); r != nil {
			c.fail(ErrProtocol)
		}
		if !sawHello {
			hello <- c.Err()
		}
		close(c.events)
		_ = c.rwc.Close()
	}()
	br := bufio.NewReaderSize(c.rwc, 64<<10)
	for {
		line, err := readLine(br, c.opt.MaxLine)
		if err != nil {
			c.fail(classify(err))
			return
		}
		m, err := Decode(line)
		if err != nil {
			c.fail(err)
			return
		}
		if !sawHello {
			if m.Event != "hello" {
				c.fail(ErrProtocol)
				return
			}
			var h Hello
			if json.Unmarshal(m.Data, &h) != nil {
				c.fail(ErrProtocol)
				return
			}
			if h.Protocol != Protocol || h.Version != Version {
				c.fail(ErrVersion)
				return
			}
			if len(h.Features) > 256 {
				h.Features = h.Features[:256]
			}
			c.hello = h
			sawHello = true
			hello <- nil
			continue
		}
		if m.Event != "" {
			select {
			case c.events <- Event{Name: m.Event, Data: m.Data}:
			default:
				c.dropped.Add(1)
			}
			continue
		}
		c.mu.Lock()
		ch, ok := c.pending[m.ID]
		delete(c.pending, m.ID)
		c.mu.Unlock()
		if ok {
			ch <- reply{msg: m}
		}
	}
}

func classify(err error) error {
	switch {
	case errors.Is(err, ErrTooLarge):
		return ErrTooLarge
	case errors.Is(err, ErrProtocol):
		return ErrProtocol
	}
	return ErrClosed
}

// ForAgent marks every call: the phone refuses the apps the owner keeps from agents and withholds what apps mark as sensitive.
func (c *Client) ForAgent() *Client { return &Client{link: c.link, as: "agent"} }

// Agent says whether the calls are marked as an agent's.
func (c *Client) Agent() bool { return c.as != "" }

func (c *Client) Call(ctx context.Context, method string, params, out any) error {
	id := c.next.Add(1)
	line, err := encodeRequest(id, method, c.as, params)
	if err != nil {
		return err
	}
	ch := make(chan reply, 1)
	c.mu.Lock()
	if c.err != nil {
		err := c.err
		c.mu.Unlock()
		return err
	}
	c.pending[id] = ch
	c.mu.Unlock()
	if err := c.write(ctx, line); err != nil {
		c.forget(id)
		return err
	}
	select {
	case r := <-ch:
		if r.err != nil {
			return r.err
		}
		if r.msg.Err != nil {
			return r.msg.Err
		}
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(r.msg.Result, out); err != nil {
			return ErrProtocol
		}
		return nil
	case <-ctx.Done():
		c.forget(id)
		return ctx.Err()
	}
}

func (c *link) forget(id uint64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

// write sends the line whole or not at all, however soon the caller gives up: half a line would end the connection for
// everybody.
func (c *link) write(ctx context.Context, line []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case c.turn <- struct{}{}:
	case <-c.done:
		return c.Err()
	case <-ctx.Done():
		return ctx.Err()
	}
	sent := make(chan error, 1)
	go func() {
		defer func() { <-c.turn }()
		sent <- c.send(line)
	}()
	select {
	case err := <-sent:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *link) send(line []byte) error {
	if d, ok := c.rwc.(deadliner); ok {
		_ = d.SetWriteDeadline(time.Now().Add(c.opt.SendWithin))
		defer func() { _ = d.SetWriteDeadline(time.Time{}) }()
	}
	if _, err := c.rwc.Write(line); err != nil {
		c.fail(ErrClosed)
		return ErrClosed
	}
	return nil
}

func (c *Client) callRaw(ctx context.Context, method string, params any) ([]byte, error) {
	var out json.RawMessage
	if err := c.Call(ctx, method, params, &out); err != nil {
		return nil, err
	}
	return out, nil
}
