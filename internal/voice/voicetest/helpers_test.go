package voicetest

import (
	"context"
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/voice"
)

type pipe struct {
	out chan []byte
	in  chan []byte
}

func (p pipe) WriteFrame(f []byte) error {
	select {
	case p.out <- f:
	default:
	}
	return nil
}

func (p pipe) ReadFrame(ctx context.Context) ([]byte, error) {
	select {
	case f := <-p.in:
		return f, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestCarries(t *testing.T) {
	ab, ba := make(chan []byte, 4), make(chan []byte, 4)
	a, b := pipe{out: ab, in: ba}, pipe{out: ba, in: ab}
	cases := []struct {
		name string
		w    writer
		r    reader
		ctx  func() context.Context
		want error
	}{
		{"a to b", a, b, func() context.Context { return timeout(t, wait) }, nil},
		{"b to a", b, a, func() context.Context { return timeout(t, wait) }, nil},
		{"cancelled", a, b, func() context.Context {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			return ctx
		}, context.Canceled},
	}
	for _, c := range cases {
		if err := carries(c.ctx(), c.w, c.r, 0x11); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestRegistrationHelpers(t *testing.T) {
	a := []voice.Registration{{Account: "a"}, {Account: "b"}}
	b := []voice.Registration{{Account: "a", State: voice.RegRegistered}, {Account: "b"}}
	if !sameAccounts(a, b) || sameAccounts(a, b[:1]) {
		t.Fatal("sameAccounts")
	}
	if f := frame(3); len(f) != voice.FrameSamples || f[voice.FrameSamples-1] != 3 {
		t.Fatal("frame")
	}
}
