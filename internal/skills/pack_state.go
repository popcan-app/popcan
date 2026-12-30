package skills

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/store/db"
)

const maxPauseWhy = 300

// PausePack stops every caller of the skills but the owner; without a reason they go on.
func (s *Service) PausePack(ctx context.Context, slugs []string, why string) error {
	if slices.ContainsFunc(slugs, func(slug string) bool { return !ValidSlug(slug) }) {
		return ErrInvalid
	}
	why = truncate(strings.TrimSpace(why), maxPauseWhy)
	for _, slug := range slugs {
		err := s.goOn(ctx, slug)
		if err == nil && why != "" {
			err = s.q.SkillPausePut(ctx, db.SkillPausePutParams{Slug: slug, Why: why, At: s.now().Unix()})
		}
		if err != nil {
			return ErrStorage
		}
		s.codeMoved(slug)
	}
	return nil
}

func (s *Service) goOn(ctx context.Context, slug string) error {
	_, err := s.q.SkillPauseDelete(ctx, slug)
	return err
}

func (s *Service) packPaused(ctx context.Context, slug string) error {
	why, err := s.q.SkillPauseGet(ctx, slug)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return ErrStorage
	}
	return &AppMissingError{Paused: true, Message: fmt.Sprintf("%s is paused: %s", slug, why)}
}

// SetPackOrigin tells the review which pack a skill came with.
func (s *Service) SetPackOrigin(of func(ctx context.Context, slug string) (PackOrigin, bool)) {
	s.origin.Store(&of)
}

func (s *Service) originOf(ctx context.Context, slug string) (PackOrigin, bool) {
	if of := s.origin.Load(); of != nil && *of != nil {
		return (*of)(ctx, slug)
	}
	return PackOrigin{}, false
}
