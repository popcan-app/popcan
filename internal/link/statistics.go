package link

import (
	"context"
	"errors"
	"time"

	"github.com/popcan-app/contracts/ingest"
	"github.com/popcan-app/contracts/sign"

	"github.com/popcan-app/popcan/internal/store/db"
)

// Statistics carries the batches of internal/stats. Its waits are those popcan.app asks for there, not the ones of news.
type Statistics struct{ s *Service }

func (s *Service) Statistics() Statistics { return Statistics{s} }

// PopID is the ID that signs, false while there is none or nothing may be asked of popcan.app.
func (x Statistics) PopID(ctx context.Context) (string, bool) {
	_, signer, err := x.s.ready(ctx)
	if err != nil {
		return "", false
	}
	return signer.ID(), true
}

// ready is identityCall without the wait of news.
func (s *Service) ready(ctx context.Context) (Switches, sign.Signer, error) {
	sw := s.opt.Switches(ctx)
	switch {
	case !sw.Enabled:
		return sw, nil, ErrOff
	case !s.pinned():
		return sw, nil, ErrUnpinned
	case s.opt.Fetch == nil:
		return sw, nil, ErrFetch
	}
	signer, err := s.signer(ctx)
	return sw, signer, err
}

func (s *Service) as(ctx context.Context, popID string) (Switches, sign.Signer, error) {
	sw, signer, err := s.ready(ctx)
	if err == nil && signer.ID() != popID {
		err = ErrNoIdentity
	}
	return sw, signer, err
}

// signerOf also finds an earlier ID while its words are kept.
func (s *Service) signerOf(ctx context.Context, popID string) (Switches, sign.Signer, error) {
	sw, signer, err := s.ready(ctx)
	if errors.Is(err, ErrNoIdentity) || err == nil && signer.ID() != popID {
		k, ok := s.opt.Identity.(IdentityStore)
		if !ok {
			return sw, nil, ErrNoIdentity
		}
		signer, err = k.Former(ctx, popID)
		if row, now := s.opt.Q.LinkIdentityGet(ctx); errors.Is(err, ErrNoIdentity) && now == nil && row.PopID == popID {
			err = errDamaged
		}
	}
	return sw, signer, err
}

func (x Statistics) SendBatch(ctx context.Context, popID string, body []byte, at time.Time) (ingest.Answer, error) {
	sw, signer, err := x.s.as(ctx, popID)
	if err != nil {
		return ingest.Answer{}, err
	}
	return x.s.opt.Fetch.Batch(ctx, sw.Portal, signer, body, at)
}

// EraseStatistics signs with an earlier ID too while its words are kept.
func (x Statistics) EraseStatistics(ctx context.Context, popID string, at time.Time) (ingest.Answer, error) {
	sw, signer, err := x.s.signerOf(ctx, popID)
	if err != nil {
		return ingest.Answer{}, err
	}
	return x.s.opt.Fetch.EraseStatistics(ctx, sw.Portal, signer, at)
}

// Settle forgets the words of earlier IDs under which nothing is owed any more.
func (x Statistics) Settle(ctx context.Context) error {
	if k, ok := x.s.opt.Identity.(IdentityStore); ok {
		return k.Settle(ctx)
	}
	return nil
}

// StatisticsChoice is the owner's "off" in the database, where backups have it.
type StatisticsChoice struct {
	Q   *db.Queries
	Now func() time.Time
}

func (c StatisticsChoice) Off(ctx context.Context) (bool, error) {
	n, err := c.Q.LinkStatisticsOff(ctx)
	return n > 0, err
}

func (c StatisticsChoice) SetOff(ctx context.Context, off bool) error {
	if off {
		return c.Q.LinkStatisticsSetOff(ctx, c.Now().Unix())
	}
	return c.Q.LinkStatisticsSetOn(ctx)
}
