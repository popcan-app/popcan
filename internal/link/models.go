package link

import (
	"context"

	"github.com/popcan-app/contracts/bundle"
)

// Models are the models and prices of the held bundle and when it was fetched. The caller must not change them.
func (s *Service) Models(ctx context.Context) (bundle.Models, int64, bool) {
	b := s.published(ctx)
	if b == nil || b.Models == nil {
		return bundle.Models{}, 0, false
	}
	at := int64(0)
	if row, err := s.opt.Q.LinkDocumentGet(ctx, kindBundle); err == nil {
		at = row.FetchedAt
	}
	return *b.Models, at, true
}

// Advice is what the held bundle recommends, in its order. The caller must not change it.
func (s *Service) Advice(ctx context.Context) []bundle.Advice {
	if b := s.published(ctx); b != nil {
		return b.Advice
	}
	return nil
}

func (s *Service) published(ctx context.Context) *bundle.Bundle {
	if !s.opt.Switches(ctx).Enabled {
		return nil
	}
	b, _ := s.current(ctx)
	return b
}
