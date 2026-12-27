// Package remote is another machine as the main one sees it: its phone provider over orders and questions.
package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	dialWait = 5 * time.Second
	// connectWait is for a connection to the phone, which a lost packet or two must not end.
	connectWait = 10 * time.Second
	askWait     = 15 * time.Second
	// sizeWait is for the questions an engine answers only after it counted every file.
	sizeWait = 90 * time.Second
	orderAsk = 10 * time.Second
	stepAsk  = time.Second
	// patience is how long an order waits for a machine that says nothing.
	patience = 30 * time.Second
	againMin = 250 * time.Millisecond
	againMax = 4 * time.Second
	// quietFor is how long a machine that is away is not asked again.
	quietFor = 5 * time.Second
	// repeats is how often an order that was cut off is given in all.
	repeats = 3
	// orderMost and dataMost end the wait for a machine that says for ever that it is at work.
	orderMost = 15 * time.Minute
	dataMost  = 2 * time.Hour
	// A run on the backups outlives a longer cut, and what it moves depends on the line.
	copyPatience = engine.LineAway
	copyMost     = 24 * time.Hour
)

func copying(kind wire.Kind) bool {
	return kind == wire.PhoneSave || kind == wire.PhoneBring || kind == wire.AppSave || kind == wire.AppBring || kind == wire.MainFetch
}

// longest is 0 for a download, which its caller may end.
func longest(kind wire.Kind) time.Duration {
	switch kind {
	case wire.PhoneFetch, wire.PhonePull, wire.AppPull:
		return 0
	case wire.PhoneSave, wire.PhoneBring, wire.AppSave, wire.AppBring, wire.MainFetch:
		return copyMost
	case wire.PhoneCopy, wire.PhoneCopyRemove, wire.PhoneRestore, wire.PhoneFit, wire.PhoneDelete, wire.AppRemove, wire.AppErase, wire.AppDump, wire.AppDrop, wire.AppSettle:
		return dataMost
	}
	return orderMost
}

type Options struct {
	// Net is this machine's end of the tunnel, Address the other machine in it.
	Net     wire.Net
	Address netip.Addr
	// Term is zero while this server must not order the machine.
	Term func() wire.Term
	// Placement is that of the phone.
	Placement func() int64
	// Settings are read for every order and question. device is empty where none is meant.
	Settings func(ctx context.Context, device string) wire.PhoneSettings
	Log      *slog.Logger
}

// Provider is devices.Provider on another machine. What does not answer is wire.ErrAway.
type Provider struct {
	o        Options
	http     *http.Client
	patience time.Duration
	copies   time.Duration
	quietFor time.Duration
	longest  func(kind wire.Kind) time.Duration

	mu sync.Mutex
	// silent is since when nothing is heard, tried when that was seen last, last when something was heard.
	silent, tried, last time.Time
	endStream           context.CancelFunc
	doors               map[*doorConn]struct{}
}

var _ devices.Full = (*Provider)(nil)

func New(o Options) *Provider {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	p := &Provider{o: o, patience: patience, copies: copyPatience, quietFor: quietFor, longest: longest, doors: map[*doorConn]struct{}{}}
	p.http = &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				ctx, cancel := context.WithTimeout(ctx, dialWait)
				defer cancel()
				return o.Net.Dial(ctx, netip.AddrPortFrom(o.Address, wire.PortOrders))
			},
			DisableCompression: true, MaxIdleConns: 4, MaxResponseHeaderBytes: 16 << 10, IdleConnTimeout: time.Minute,
		},
	}
	return p
}

func (p *Provider) Close() error {
	p.HangUp()
	p.http.CloseIdleConnections()
	return nil
}

func (p *Provider) quiet() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.silent.IsZero() && time.Since(p.silent) >= p.patience && time.Since(p.tried) < p.quietFor
}

func (p *Provider) givenUp(patience time.Duration) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.silent.IsZero() && time.Since(p.silent) >= patience
}

func (p *Provider) heard() {
	p.mu.Lock()
	p.silent, p.last = time.Time{}, time.Now()
	p.mu.Unlock()
}

// unheard drops the connections: after a cut they only look open. began is when the call began that nobody answered.
func (p *Provider) unheard(began time.Time) {
	p.mu.Lock()
	p.tried = time.Now()
	if p.silent.IsZero() {
		if p.silent = began; p.last.After(began) {
			p.silent = p.last
		}
	}
	end := p.endStream
	p.endStream = nil
	p.mu.Unlock()
	if end != nil {
		end()
	}
	p.http.CloseIdleConnections()
}

func (p *Provider) request(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var in io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil || len(b) > wire.MaxOrder {
			return nil, devices.ErrInvalid
		}
		in = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+p.o.Address.String()+path, in)
	if err != nil {
		return nil, devices.ErrInvalid
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return p.http.Do(req)
}

// call reads the answer into the message for its status, or answers the refusal in it.
func (p *Provider) call(ctx context.Context, wait time.Duration, method, path string, body any, want int, into wire.Message) error {
	if p.quiet() && !wire.AsksAnew(ctx) {
		return wire.ErrAway
	}
	began := time.Now()
	asked, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	res, err := p.request(asked, method, path, body)
	if errors.Is(err, devices.ErrInvalid) {
		return err
	}
	var b []byte
	if err == nil {
		b, err = io.ReadAll(io.LimitReader(res.Body, wire.MaxAnswer+1))
		_ = res.Body.Close()
	}
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		p.unheard(began)
		return wire.ErrAway
	}
	p.heard()
	if res.StatusCode != want {
		var r wire.Refusal
		if err := wire.Decode(bytes.NewReader(b), wire.MaxMessage, &r); err != nil {
			return p.nonsense(path, err)
		}
		return refused(r.Err())
	}
	if err := wire.Decode(bytes.NewReader(b), wire.MaxAnswer, into); err != nil {
		return p.nonsense(path, err)
	}
	return nil
}

// ErrNoTerm is a wire.ErrAway: this server may ask the machine and not order it.
var ErrNoTerm = fmt.Errorf("%w: this server did not take the machine over", wire.ErrAway)

// errLeft is an ErrUnavailable: the machine left its Popcan and does nothing any more.
var errLeft = fmt.Errorf("%w: %w", devices.ErrUnavailable, wire.ErrClosed)

// errNonsense is an ErrUnavailable: the machine answers, and what it says cannot be.
var errNonsense = fmt.Errorf("%w: the machine's answer makes no sense", devices.ErrUnavailable)

func (p *Provider) nonsense(what string, err error) error {
	if errors.Is(err, wire.ErrProtocol) {
		return wire.ErrProtocol
	}
	p.o.Log.Warn("another machine gave an answer that cannot be", "machine", p.o.Address, "about", what)
	return errNonsense
}

// refused leaves the errors a caller has a rule for. A machine that is ending cancels its work, which is not our caller's doing.
func refused(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return wire.ErrUnknown
	case errors.Is(err, wire.ErrClosed):
		return errLeft
	case errors.Is(err, wire.ErrMessage), errors.Is(err, wire.ErrFull):
		return devices.ErrUnavailable
	}
	return err
}

func (p *Provider) settings(ctx context.Context, ph wire.Phone) wire.Phone {
	id := ph.ID
	if ph.Spec != nil {
		id = ph.Spec.ID
	}
	ph.Settings = p.o.Settings(ctx, id)
	return ph
}

func ask[T any](ctx context.Context, p *Provider, kind wire.Kind, ph wire.Phone, valid func(T) bool) (T, error) {
	var none T
	q := wire.Question{Protocol: wire.Protocol, Kind: kind, Phone: p.settings(ctx, ph)}
	if q.Check() != nil {
		return none, devices.ErrInvalid
	}
	wait, tries := askWait, 2
	if kind == wire.AskSize || kind == wire.AskDisk {
		wait, tries = sizeWait, 1
	}
	var a wire.Answer
	var err error
	for range tries {
		if err = p.call(ctx, wait, http.MethodPost, wire.AskPath, q, http.StatusOK, &a); !errors.Is(err, wire.ErrAway) || p.givenUp(p.patience) {
			break
		}
	}
	v := none
	if err == nil {
		v, err = hear(p, kind, a, valid)
	}
	if errors.Is(err, wire.ErrUnknown) || errors.Is(err, wire.ErrOrder) {
		err = devices.ErrUnavailable
	}
	return v, err
}

func hear[T any](p *Provider, kind wire.Kind, a wire.Answer, valid func(T) bool) (T, error) {
	var none T
	if a.Refusal != nil {
		return none, refused(a.Refusal.Err())
	}
	v, err := wire.Hear[T](a)
	if err != nil || valid != nil && !valid(v) {
		return none, p.nonsense(string(kind), err)
	}
	return v, nil
}

// order gives an order and waits for its end. The line may break meanwhile: the same id is never done twice, so it is sent
// until it was answered. An order whose end is not known, also because the caller left, is ErrUnknown. So is one that is
// refused after it may have arrived.
func order[T any](ctx context.Context, p *Provider, kind wire.Kind, ph wire.Phone, said func(devices.Fetched), valid func(T) bool) (T, error) {
	return give(ctx, p, kind, p.o.Placement(), p.settings(ctx, ph), said, valid)
}

func give[T any](ctx context.Context, p *Provider, kind wire.Kind, placement int64, body any, said func(devices.Fetched), valid func(T) bool) (T, error) {
	var none T
	term := p.o.Term()
	if term == (wire.Term{}) {
		return none, ErrNoTerm
	}
	args, err := json.Marshal(body)
	if err != nil {
		return none, devices.ErrInvalid
	}
	o := wire.Order{Protocol: wire.Protocol, ID: ids.New(wire.OrderID), Term: term, Kind: kind, Placement: placement, Args: args}
	if o.Check() != nil {
		return none, devices.ErrInvalid
	}
	step := orderAsk
	if said != nil {
		step = stepAsk
	}
	patience := p.patience
	if copying(kind) {
		patience = p.copies
	}
	taken, lost, pause, began, most := false, false, againMin, time.Now(), p.longest(kind)
	for {
		asked, r := time.Now(), wire.Report{}
		if taken {
			err = p.call(ctx, step+dialWait, http.MethodGet, wire.OrdersPath+"/"+o.ID+"?wait="+step.String(), nil, http.StatusOK, &r)
		} else {
			send, sent := sending(ctx, kind)
			err = p.call(send, askWait, http.MethodPost, wire.OrdersPath, o, http.StatusAccepted, &r)
			sent()
		}
		switch {
		case err == nil && r.ID != o.ID, errors.Is(err, errNonsense):
			return none, wire.ErrUnknown
		case err != nil && ctx.Err() != nil:
			return none, fmt.Errorf("%w: %w", ctx.Err(), wire.ErrUnknown)
		case errors.Is(err, wire.ErrAway) && !p.givenUp(patience):
			select {
			case <-ctx.Done():
				return none, fmt.Errorf("%w: %w", ctx.Err(), wire.ErrUnknown)
			case <-time.After(pause):
			}
			lost, pause = true, min(2*pause, againMax)
			continue
		case errors.Is(err, wire.ErrAway):
			return none, err
		case err != nil && (taken || lost):
			return none, wire.ErrUnknown
		case errors.Is(err, wire.ErrOrder):
			return none, devices.ErrUnavailable
		case err != nil:
			return none, err
		}
		if r.State == wire.Running {
			if said != nil && r.Progress != nil {
				said(*r.Progress)
			}
			if most > 0 && time.Since(began) >= most {
				return none, wire.ErrAway
			}
			if taken && time.Since(asked) < againMin {
				select {
				case <-ctx.Done():
				case <-time.After(againMin):
				}
			}
			taken, pause = true, againMin
			continue
		}
		v, err := hear(p, kind, r.Answer, valid)
		if errors.Is(err, errNonsense) {
			err = wire.ErrUnknown
		}
		return v, err
	}
}

// again is for orders that end in the same state however often they are given. A refusal after one that was cut off is
// both errors: the work may have begun.
func again[T any](ctx context.Context, p *Provider, kind wire.Kind, ph wire.Phone, said func(devices.Fetched), valid func(T) bool) (T, error) {
	for n := 1; ; n++ {
		v, err := order(ctx, p, kind, ph, said, valid)
		if n > 1 && (errors.Is(err, wire.ErrTerm) || errors.Is(err, wire.ErrPlacement) || errors.Is(err, wire.ErrProtocol)) {
			return v, fmt.Errorf("%w: %w", wire.ErrUnknown, err)
		}
		if !errors.Is(err, wire.ErrUnknown) || ctx.Err() != nil || n == repeats {
			return v, err
		}
	}
}
