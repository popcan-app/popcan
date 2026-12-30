package link

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/popcan-app/contracts/bundle"
	"github.com/popcan-app/contracts/ingest"
	"github.com/popcan-app/contracts/tickets"
)

// Tickets carries the letters and boxes of internal/tickets and keeps the key they open with. Its waits are not those of news.
type Tickets struct{ s *Service }

func (s *Service) Tickets() Tickets { return Tickets{s} }

// On is false when the server was started without popcan.app or can check nothing that comes from there.
func (x Tickets) On(ctx context.Context) bool {
	return x.s.opt.Switches(ctx).Enabled && x.s.pinned() && x.s.opt.Fetch != nil
}

// Help is nil while popcan.app shows none. The caller must not change it.
func (x Tickets) Help(ctx context.Context) *bundle.Help {
	if !x.On(ctx) {
		return nil
	}
	b, _ := x.s.current(ctx)
	if b == nil {
		return nil
	}
	return b.Help
}

// Waiting says that a message of support is not confirmed, and in which revision of the state that stands.
func (x Tickets) Waiting(ctx context.Context) (revision int64, waiting bool) {
	_, st := x.s.current(ctx)
	if st == nil {
		return 0, false
	}
	return st.Revision, st.Waiting
}

// Public is what a hello hands over.
func (x Tickets) Public(ctx context.Context, popID string) ([]byte, error) {
	key, err := x.key(ctx, popID)
	if err != nil {
		return nil, err
	}
	return key.Public, nil
}

func (x Tickets) key(ctx context.Context, popID string) (bundle.TicketKey, error) {
	k, ok := x.s.opt.Identity.(IdentityStore)
	if !ok {
		return bundle.TicketKey{}, ErrNoIdentity
	}
	mine, priv, err := k.TicketKey(ctx)
	if err != nil {
		return bundle.TicketKey{}, err
	}
	if mine != popID {
		return bundle.TicketKey{}, ErrNoIdentity
	}
	return tickets.PublicKey(priv), nil
}

// Fits says whether a letter may leave like this, also while popcan.app has no key to seal it to.
func (x Tickets) Fits(ctx context.Context, popID string, l tickets.Letter) error {
	key, err := x.key(ctx, popID)
	if err != nil {
		return err
	}
	_, err = tickets.Seal(key, popID, l)
	return err
}

// Send seals the letter to the key popcan.app has now. An error means that nobody gave an answer that can be read.
func (x Tickets) Send(ctx context.Context, popID string, l tickets.Letter) (ingest.Answer, error) {
	sw, signer, err := x.s.as(ctx, popID)
	if err != nil {
		return ingest.Answer{}, err
	}
	help := x.Help(ctx)
	if help == nil || help.Key == nil {
		return ingest.Answer{}, tickets.ErrKey
	}
	body, err := tickets.Seal(*help.Key, popID, l)
	if err != nil {
		return ingest.Answer{}, err
	}
	return x.s.opt.Fetch.Letter(ctx, sw.Portal, signer, body)
}

// Box is tickets.ErrBox for whatever does not open now with the key of this ID, and has the status 404 when there is none.
func (x Tickets) Box(ctx context.Context, popID string) (tickets.Box, tickets.Contents, ingest.Answer, error) {
	sw, signer, err := x.s.as(ctx, popID)
	if err != nil {
		return tickets.Box{}, tickets.Contents{}, ingest.Answer{}, err
	}
	k, ok := x.s.opt.Identity.(IdentityStore)
	if !ok {
		return tickets.Box{}, tickets.Contents{}, ingest.Answer{}, ErrNoIdentity
	}
	mine, priv, err := k.TicketKey(ctx)
	if err != nil || mine != popID {
		return tickets.Box{}, tickets.Contents{}, ingest.Answer{}, ErrNoIdentity
	}
	raw, ans, err := x.s.opt.Fetch.Box(ctx, sw.Portal, signer)
	if err != nil || raw == nil {
		return tickets.Box{}, tickets.Contents{}, ans, err
	}
	box, contents, err := tickets.OpenBox(x.s.opt.Root, raw, x.s.opt.Now(), popID, priv)
	if err != nil {
		return tickets.Box{}, tickets.Contents{}, ans, fmt.Errorf("%w: %w", tickets.ErrBox, err)
	}
	return box, contents, ans, nil
}

// DeleteID asks once more for the deletion of an ID, also of one this server no longer has.
func (x Tickets) DeleteID(ctx context.Context, popID string) (ingest.Answer, error) {
	sw, signer, err := x.s.signerOf(ctx, popID)
	if errors.Is(err, ErrNoIdentity) {
		x.s.opt.Log.Warn("the deletion of an earlier popcan.app ID is given up: its words are gone")
		return ingest.Answer{Error: ingest.KindDeleted}, nil
	}
	if err != nil {
		return ingest.Answer{}, err
	}
	err = x.s.opt.Fetch.Delete(ctx, sw.Portal, signer)
	var busy *Busy
	switch {
	case err == nil:
		return ingest.Answer{Accepted: true}, nil
	case errors.Is(err, ErrDeleted):
		return ingest.Answer{Error: ingest.KindDeleted}, nil
	case errors.Is(err, ErrMerged):
		return ingest.Answer{Error: ingest.KindMerged}, nil
	case errors.As(err, &busy):
		return ingest.Answer{Error: ingest.KindRateLimited, RetryAfter: max(busy.After, time.Minute)}, nil
	}
	return ingest.Answer{}, err
}

// Deleted forgets that a deletion is owed and with it the words of an ID the server no longer has.
func (x Tickets) Deleted(ctx context.Context, popID string) error {
	if err := x.s.opt.Q.LinkDeletionDone(ctx, popID); err != nil {
		return err
	}
	return x.s.Statistics().Settle(ctx)
}
