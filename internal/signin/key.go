package signin

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/vault"
)

// ErrNoKey says that a slot is empty or closed to who asks.
var ErrNoKey = errors.New("signin: the slot is empty or closed")

// Key opens the one field of a slot for the server to put into a request of a skill. The caller never hands it on; it is
// masked from then on.
func (s *Service) Key(ctx context.Context, sl Slot, field string) (string, error) {
	b, ok, err := s.d.Stash.SlotEntry(ctx, sl.Key, sl.Profile)
	if err != nil {
		return "", ErrStorage
	}
	fields := []string{field}
	if !ok || b.Access == vault.AccessMe || b.Kind == vault.KindLogin && b.Access != vault.AccessAll || !b.Covers(fields) {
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
