package sipua

import (
	"context"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/voice"
)

const (
	digitQueue = 32
	byeTimeout = 3 * time.Second
)

type leg struct {
	id     string
	p      *Phone
	st     *stream
	dlg    *dialog
	digits chan rune
	done   chan struct{}

	unslotted bool

	mu        sync.Mutex
	digitsOff bool
	endOnce   sync.Once
}

func newLeg(p *Phone, st *stream, d *dialog) *leg {
	l := &leg{id: newID(), p: p, st: st, dlg: d, digits: make(chan rune, digitQueue), done: make(chan struct{})}
	d.leg = l
	return l
}

func (l *leg) ID() string         { return l.id }
func (l *leg) Codec() voice.Codec { return l.st.sess.codec }

func (l *leg) ReadFrame(ctx context.Context) ([]byte, error) {
	select {
	case <-l.done:
		return nil, voice.ErrClosed
	default:
	}
	select {
	case f := <-l.st.frames:
		return f, nil
	case <-l.done:
		return nil, voice.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (l *leg) WriteFrame(frame []byte) error {
	if len(frame) != voice.FrameSamples {
		return voice.ErrInvalid
	}
	select {
	case <-l.done:
		return voice.ErrClosed
	default:
	}
	l.st.writeFrame(frame)
	return nil
}

func (l *leg) DTMF() <-chan rune { return l.digits }

func (l *leg) SendDTMF(ctx context.Context, digit rune) error {
	if !voice.ValidDigit(digit) {
		return voice.ErrInvalid
	}
	select {
	case <-l.done:
		return voice.ErrClosed
	default:
	}
	if l.st.sess.te >= 0 {
		return l.st.sendDigit(ctx, digit)
	}
	return l.dlg.info(ctx, digit)
}

func (l *leg) Hangup(ctx context.Context) error {
	l.end(ctx, true)
	return nil
}

func (l *leg) Done() <-chan struct{} { return l.done }

func (l *leg) digit(r rune) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.digitsOff {
		return
	}
	select {
	case l.digits <- r:
	default:
	}
}

func (l *leg) end(ctx context.Context, bye bool) {
	l.endOnce.Do(func() {
		close(l.done)
		l.st.close()
		l.st.wait()
		l.mu.Lock()
		l.digitsOff = true
		close(l.digits)
		l.mu.Unlock()
		l.p.forget(l.dlg)
		if !l.unslotted {
			l.p.release()
		}
		if bye {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), byeTimeout)
			defer cancel()
			l.dlg.bye(ctx)
		}
		l.p.log.Info("sipua: call ended", "leg", l.id, "local", bye)
	})
}
