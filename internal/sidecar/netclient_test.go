package sidecar_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/sidecar"
	"github.com/popcan-app/popcan/internal/traffic"
)

func TestNetEvents(t *testing.T) {
	s, c, _ := netServer(t)
	for i := range sidecar.EventQueue + 10 {
		s.Emit(traffic.Event{Miss: &traffic.Miss{Kind: "owner", UID: -1, Count: i + 1, Time: time.Unix(0, 0)}})
	}
	s.Emit(traffic.Event{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var got []traffic.Event
	done := make(chan error, 1)
	go func() {
		done <- c.NetEvents(ctx, func(e traffic.Event) {
			got = append(got, e)
			if len(got) == sidecar.EventQueue+1 {
				cancel()
			}
		})
	}()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(got) != sidecar.EventQueue+1 {
		t.Fatal(len(got))
	}
	if h := got[0].Health; h == nil || h.Part != "config" || h.Error != "dropped:11" {
		t.Fatalf("%+v", got[0])
	}
	if m := got[1].Miss; m == nil || m.Count != 1 {
		t.Fatalf("%+v", got[1])
	}

	ctx2, cancel2 := context.WithCancel(t.Context())
	defer cancel2()
	first := make(chan error, 1)
	started := make(chan struct{})
	go func() {
		var once sync.Once
		for {
			err := c.NetEvents(ctx2, func(traffic.Event) { once.Do(func() { close(started) }) })
			if !errors.Is(err, sidecar.ErrBusy) {
				first <- err
				return
			}
		}
	}()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for waiting := true; waiting; {
		s.Emit(traffic.Event{Alert: &traffic.Alert{Package: "com.example.app", UID: 10100, Host: "a.example", Code: 48}})
		select {
		case <-started:
			waiting = false
		case <-tick.C:
		}
	}
	second := make(chan traffic.Event, 1)
	ctx3, cancel3 := context.WithCancel(t.Context())
	defer cancel3()
	go func() {
		_ = c.NetEvents(ctx3, func(e traffic.Event) {
			select {
			case second <- e:
			default:
			}
		})
	}()
	select {
	case err := <-first:
		if !errors.Is(err, sidecar.ErrUnavailable) {
			t.Fatal("replaced reader ended with", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a new reader did not replace the old one")
	}
	for waiting := true; waiting; {
		s.Emit(traffic.Event{Alert: &traffic.Alert{Package: "com.example.app", UID: 10100, Host: "b.example", Code: 48}})
		select {
		case <-second:
			waiting = false
		case <-tick.C:
		}
	}
}

func TestNetEventsAuth(t *testing.T) {
	_, _, hs := netServer(t)
	bad, _ := sidecar.NewClient(hs.URL, strings.Repeat("x", 40), hs.Client())
	if err := bad.NetEvents(t.Context(), func(traffic.Event) {}); !errors.Is(err, sidecar.ErrUnauthorized) {
		t.Fatal(err)
	}
}
