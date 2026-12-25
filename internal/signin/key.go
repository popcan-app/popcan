package signin

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/vault"
)

// ErrNoKey says that a slot is empty or closed to who asks.
var ErrNoKey = errors.New("signin: the slot is empty or closed")

// KeyAccess is what fills a slot for a run in an Android profile, and what stands in the way of a skill that uses it: the stricter of the entry's own choice
// and the owner's answer about signing in.
func (s *Service) KeyAccess(ctx context.Context, sl Slot, profile int) (vault.BoundLogin, agentpolicy.Level, error) {
	b, ok, err := s.d.Stash.SlotEntry(ctx, sl.Key, sl.Profile)
	switch {
	case err != nil:
		return b, agentpolicy.Refuse, ErrStorage
	case !ok || !b.In(profile):
		return b, agentpolicy.Refuse, ErrNoKey
	}
	return b, agentpolicy.Strictest(s.level(ctx, Caller{Reader: "skills"}), levelOf(b)), nil
}

func levelOf(b vault.BoundLogin) agentpolicy.Level {
	switch b.Access {
	case vault.AccessAll:
		return agentpolicy.Go
	case vault.AccessAsk:
		return agentpolicy.AskOwner
	}
	return agentpolicy.Refuse
}

// Key opens the one field of a slot for the server to put into a request of a skill. The caller never hands it on; it is
// masked from then on. KeyAccess says first whether the owner has to be asked.
func (s *Service) Key(ctx context.Context, sl Slot, profile int, field string) (string, error) {
	b, ok, err := s.d.Stash.SlotEntry(ctx, sl.Key, sl.Profile)
	if err != nil {
		return "", ErrStorage
	}
	fields := []string{field}
	if !ok || !b.In(profile) || b.Access == vault.AccessMe || !b.Covers(fields) {
		return "", ErrNoKey
	}
	src := sourcesOf(b.ID, fields)[field]
	v, err := s.d.Stash.Part(ctx, src.Entry, src.Part)
	if errors.Is(err, vault.ErrNotFound) {
		return "", ErrNoKey
	}
	if err != nil {
		return "", ErrStorage
	}
	s.d.Mask.Add(v, s.d.Now().Add(MaskTTL))
	return v, nil
}
