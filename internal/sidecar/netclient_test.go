package sidecar_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/sidecar"
	"github.com/popcan-app/popcan/internal/traffic"
)

func TestNetEvents(t *testing.T) {
	s, c, hs := netServer(t)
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
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, hs.URL+"/v1/net/events", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := hs.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Fatal("second reader admitted", res.StatusCode)
	}
	cancel2()
	<-first
}

func TestNetEventsAuth(t *testing.T) {
	_, _, hs := netServer(t)
	bad, _ := sidecar.NewClient(hs.URL, strings.Repeat("x", 40), hs.Client())
	if err := bad.NetEvents(t.Context(), func(traffic.Event) {}); !errors.Is(err, sidecar.ErrUnauthorized) {
		t.Fatal(err)
	}
}
