// Package call speaks HTTP to places: it waits out their limits, renews access tokens and sends uploads in pieces.
package call

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

const (
	// MaxAnswer is the most an answer that is no object may be long.
	MaxAnswer = 32 << 20
	maxError  = 64 << 10
	// MaxWait is how long a call waits in all for a place that takes no more for now.
	MaxWait = 2 * time.Minute
	tries   = 3
	// quiet is how long a request may move nothing.
	quiet = 2 * time.Minute
)

var (
	// ErrBusy is a Judge's word for a limit of speed. The answer says how long to wait, or nothing.
	ErrBusy = errors.New("call: too many requests")
	// ErrAgain is a server that failed and may not the next time.
	ErrAgain = errors.New("call: the server failed")
	// ErrStale is an access token that is not taken.
	ErrStale = errors.New("call: the access token is not taken")
)

// Request is made anew for every try, so its body has to be too.
type Request func(ctx context.Context) (*http.Request, error)

type Caller struct {
	HTTP *http.Client
	// Sign puts the access token or the password into a request and answers it. It gives another one than not.
	Sign func(r *http.Request, not string) (string, error)
	// Judge says what an answer other than 2xx means. ok answers it unchanged to the caller.
	Judge func(status int, h http.Header, body []byte) (ok bool, err error)
	// Once is a request that is not sent again after a failure that may have come after the work: engine.ErrPlaceGone then.
	Once bool
	// Single is a request whose body can be read once. It is sent once, whatever the answer.
	Single bool
	// Wait is time.Sleep that ends with ctx, for tests.
	Wait func(ctx context.Context, d time.Duration) error
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

// After is how long an answer asks to wait, 0 when it does not say.
func After(h http.Header, now time.Time) time.Duration {
	s := h.Get("Retry-After")
	if n, err := strconv.ParseFloat(s, 64); err == nil && n >= 0 && n < 1e9 {
		return time.Duration(n * float64(time.Second))
	}
	if at, err := http.ParseTime(s); err == nil {
		return max(at.Sub(now), 0)
	}
	return 0
}

// Do answers 2xx, and what Judge calls ok. The caller closes the body.
func (c Caller) Do(ctx context.Context, make Request) (*http.Response, error) {
	wait := c.Wait
	if wait == nil {
		wait = sleep
	}
	var waited time.Duration
	pause, failed, renewed, not := time.Second, 0, false, ""
	for {
		res, used, err := c.once(ctx, make, not)
		switch {
		case err == nil:
			return res, nil
		case ctx.Err() != nil:
			return nil, context.Cause(ctx)
		case errors.Is(err, ErrStale):
			if renewed || c.Sign == nil || c.Single {
				return nil, engine.ErrRefused
			}
			renewed, not = true, used
			continue
		}
		limit, limited := errors.AsType[*busy](err)
		if !limited && !errors.Is(err, ErrAgain) {
			return nil, err
		}
		next := pause
		if limited && limit.after > 0 {
			next = limit.after
		}
		if !limited {
			failed++
		}
		if c.Single || c.Once && !limited || failed == tries || waited+next > MaxWait {
			if limited {
				return nil, engine.ErrLimited
			}
			return nil, engine.ErrPlaceGone
		}
		waited += next
		pause = min(2*pause, 30*time.Second)
		if err := wait(ctx, next); err != nil {
			return nil, err
		}
	}
}

type busy struct{ after time.Duration }

func (*busy) Error() string { return ErrBusy.Error() }

func (c Caller) once(ctx context.Context, make Request, not string) (_ *http.Response, used string, err error) {
	ctx, stop := context.WithCancel(ctx)
	r, err := make(ctx)
	if err != nil {
		stop()
		return nil, used, err
	}
	if c.Sign != nil {
		if used, err = c.Sign(r, not); err != nil {
			stop()
			return nil, used, err
		}
	}
	w := &watch{}
	w.t = time.AfterFunc(quiet, stop)
	if r.Body != nil && r.Body != http.NoBody {
		r.Body = &watched{ReadCloser: r.Body, w: w}
	}
	res, err := c.HTTP.Do(r)
	if err != nil {
		w.t.Stop()
		stop()
		if own, ok := errors.AsType[*Own](err); ok {
			return nil, used, own.Err
		}
		return nil, used, ErrAgain
	}
	w.alive()
	res.Body = &watched{ReadCloser: res.Body, w: w, end: stop}
	if res.StatusCode/100 == 2 {
		return res, used, nil
	}
	raw, _ := io.ReadAll(io.LimitReader(res.Body, maxError))
	ok, err := c.Judge(res.StatusCode, res.Header, raw)
	_ = res.Body.Close()
	switch {
	case ok:
		return res, used, nil
	case errors.Is(err, ErrBusy):
		return nil, used, &busy{After(res.Header, time.Now())}
	}
	return nil, used, err
}

// Own is an error of the client itself, such as an address that is not allowed. It is the answer as it is.
type Own struct{ Err error }

func (o *Own) Error() string { return o.Err.Error() }
func (o *Own) Unwrap() error { return o.Err }

type watch struct {
	t    *time.Timer
	over atomic.Bool
}

func (w *watch) alive() {
	if !w.over.Load() {
		w.t.Reset(quiet)
	}
}

// watched ends a request that moves nothing for too long.
type watched struct {
	io.ReadCloser
	w   *watch
	end func()
}

func (b *watched) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.w.alive()
	}
	return n, err
}

func (b *watched) Close() error {
	err := b.ReadCloser.Close()
	if b.end != nil {
		b.w.over.Store(true)
		b.w.t.Stop()
		b.end()
	}
	return err
}

// JSON does a request and reads its answer into v, which may be nil.
func (c Caller) JSON(ctx context.Context, make Request, v any) error {
	res, err := c.Do(ctx, make)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	return Read(res.Body, v)
}

func Read(from io.Reader, v any) error {
	raw, err := io.ReadAll(io.LimitReader(from, MaxAnswer+1))
	if err != nil || len(raw) > MaxAnswer {
		return engine.ErrPlaceGone
	}
	if v != nil && json.Unmarshal(raw, v) != nil {
		return engine.ErrPlaceGone
	}
	return nil
}
