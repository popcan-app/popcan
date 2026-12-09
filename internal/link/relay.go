package link

import (
	"context"
	"crypto/ed25519"

	"github.com/popcan-app/contracts/relay"
)

func (s *Service) RelayOn(ctx context.Context) bool { return s.opt.Switches(ctx).relay() }

func (s *Service) Relays(ctx context.Context) []string {
	if !s.RelayOn(ctx) {
		return nil
	}
	b, _ := s.current(ctx)
	if b == nil {
		return nil
	}
	out := make([]string, 0, len(b.Relays))
	for _, r := range b.Relays {
		out = append(out, r.URL)
	}
	return out
}

func (s *Service) RelayTicket(ctx context.Context, key ed25519.PrivateKey) (relay.TicketResponse, error) {
	sw := s.opt.Switches(ctx)
	if !sw.relay() {
		return relay.TicketResponse{}, ErrOff
	}
	if s.opt.Fetch == nil {
		return relay.TicketResponse{}, ErrFetch
	}
	if err := s.gate(); err != nil {
		return relay.TicketResponse{}, err
	}
	res, err := s.opt.Fetch.RelayTicket(ctx, sw.Portal, key)
	if err != nil {
		return relay.TicketResponse{}, s.remote(err)
	}
	return res, nil
}
