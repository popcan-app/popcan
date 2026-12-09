package link

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/contracts/bundle"
)

func TestRelaySwitch(t *testing.T) {
	key := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{9}, ed25519.SeedSize))
	cases := []struct {
		name string
		sw   Switches
		on   bool
	}{
		{"everything off", Switches{}, false},
		{"master off", Switches{Relay: true, News: true}, false},
		{"relay off", Switches{Enabled: true, News: true, Achievements: true, Hosting: true}, false},
		{"relay alone", Switches{Enabled: true, Relay: true}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := setup(t, true)
			b := sampleBundle(3)
			b.Relays = []bundle.Relay{{URL: "https://r1.example.test", Region: "eu", QADPort: 7842}, {URL: "https://r2.example.test", Region: "us", QADPort: 7842}}
			r.fetch.bundle = seal(t, b)
			if err := r.svc.Refresh(t.Context()); err != nil {
				t.Fatal(err)
			}
			*r.sw = tc.sw
			relays := r.svc.Relays(t.Context())
			res, err := r.svc.RelayTicket(t.Context(), key)
			if r.svc.RelayOn(t.Context()) != tc.on {
				t.Fatal("wrong switch")
			}
			if !tc.on {
				if relays != nil || !errors.Is(err, ErrOff) || r.fetch.ticketCalls != 0 {
					t.Fatalf("%v %v, %d calls", relays, err, r.fetch.ticketCalls)
				}
				return
			}
			if !slices.Equal(relays, []string{"https://r1.example.test", "https://r2.example.test"}) || err != nil || res.Ticket == "" {
				t.Fatalf("%v %v", relays, err)
			}
			if err := r.svc.Refresh(t.Context()); err != nil {
				t.Fatalf("the relay map is not refreshed: %v", err)
			}
		})
	}
}

func TestRelayTicketHonoursRetryAfter(t *testing.T) {
	r := setup(t, true)
	r.sw.Relay = true
	r.fetch.err = &Busy{After: time.Hour}
	key := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{9}, ed25519.SeedSize))
	for range 2 {
		if _, err := r.svc.RelayTicket(t.Context(), key); !errors.As(err, new(*Busy)) {
			t.Fatal(err)
		}
	}
	if r.fetch.ticketCalls != 1 {
		t.Fatalf("%d calls inside the retry window", r.fetch.ticketCalls)
	}
}

func TestKickRefreshesAtOnce(t *testing.T) {
	r := setup(t, true)
	*r.sw = Switches{}
	ctx, cancel := context.WithCancel(t.Context())
	seen := make(chan struct{})
	asked := make(chan struct{}, 8)
	inner := r.svc.opt.Switches
	r.svc.opt.Switches = func(ctx context.Context) Switches {
		asked <- struct{}{}
		return inner(ctx)
	}
	go func() {
		r.svc.Run(ctx, time.Hour)
		close(seen)
	}()
	<-asked
	r.svc.Kick()
	<-asked
	cancel()
	<-seen
}
