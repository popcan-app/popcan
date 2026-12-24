package passkeys_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/passkeys"
)

var errOff = errors.New("no phone")

type lateFleet struct {
	fakeFleet
	on atomic.Bool
}

func (f *lateFleet) Do(ctx context.Context, fn func(*deviceapi.Client) error) error {
	if !f.on.Load() {
		return errOff
	}
	return f.fakeFleet.Do(ctx, fn)
}

func (f *lateFleet) Subscribe(ctx context.Context) (<-chan deviceapi.Event, func(), error) {
	if !f.on.Load() {
		return nil, nil, errOff
	}
	return f.fakeFleet.Subscribe(ctx)
}

func TestAPhoneThatStartsLaterIsAnswered(t *testing.T) {
	t.Parallel()
	srv := deviceapitest.New(deviceapitest.State{Features: []string{"passkeys"}})
	synced, answers := make(chan struct{}, 8), make(chan deviceapi.PasskeyResponse, 8)
	srv.Handle("passkeys.sync", func(*deviceapitest.Call) (any, error) {
		synced <- struct{}{}
		return map[string]int{"count": 0}, nil
	})
	srv.Handle("passkey.respond", func(c *deviceapitest.Call) (any, error) {
		var r deviceapi.PasskeyResponse
		_ = json.Unmarshal(c.Params, &r)
		answers <- r
		return map[string]bool{"answered": true}, nil
	})
	cl, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cl.Close() })
	fl := &lateFleet{fakeFleet: fakeFleet{c: cl}}
	e := passkeys.New(passkeys.Options{
		Stash: newStash(t), Fleet: fl, Asks: &fakeAsks{status: asks.StatusDenied},
		Window: 2 * time.Second, Every: time.Hour, Resub: 10 * time.Millisecond,
	})
	go e.Run(t.Context())
	time.Sleep(50 * time.Millisecond)
	fl.on.Store(true)
	select {
	case <-synced:
	case <-time.After(5 * time.Second):
		t.Fatal("the phone that came up never got the passkeys")
	}
	srv.Emit("passkey.get", map[string]any{"requestId": "g1", "credentialId": "x", "rpId": "example.com", "clientDataHash": hashB64()})
	select {
	case r := <-answers:
		if r.RequestID != "g1" || r.Error != "not_allowed" {
			t.Fatalf("answer %+v", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the request was not answered")
	}
}
