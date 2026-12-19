package assist

import (
	"context"

	"github.com/popcan-app/popcan/internal/fixes"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	MaxPhrases  = 200
	maxSaid     = 200
	phrasePrefx = "vph_"
)

// Phrase is how the owner says a command: when speech is written down as Said, the panel hears Means. A recording of
// the owner saying a command keeps what speech made of it; a synonym is typed.
type Phrase struct {
	ID        string `json:"id"`
	Said      string `json:"said"`
	Means     string `json:"means"`
	CreatedAt int64  `json:"createdAt"`
}

// Fold is the form phrases are kept and matched in: lower case letters, digits and single spaces.
func Fold(s string) string {
	out := fixes.Phrase(s)
	if len(out) > maxSaid {
		return ""
	}
	return out
}

func (s *Service) Phrases(ctx context.Context) ([]Phrase, error) {
	rows, err := s.d.Store.Q.VoicePhrases(ctx)
	if err != nil {
		return nil, ErrStorage
	}
	out := make([]Phrase, 0, len(rows))
	for _, r := range rows {
		out = append(out, Phrase{ID: r.ID, Said: r.Said, Means: r.Means, CreatedAt: r.CreatedAt})
	}
	return out, nil
}

// AddPhrase keeps one way the owner says a command; the same words for the same command are kept once.
func (s *Service) AddPhrase(ctx context.Context, said, means string) (Phrase, error) {
	p := Phrase{Said: Fold(said), Means: Fold(means)}
	if p.Said == "" || p.Means == "" || p.Said == p.Means {
		return Phrase{}, ErrInvalid
	}
	have, err := s.Phrases(ctx)
	if err != nil {
		return Phrase{}, err
	}
	for _, h := range have {
		if h.Said == p.Said && h.Means == p.Means {
			return h, nil
		}
	}
	if len(have) >= MaxPhrases {
		return Phrase{}, ErrFull
	}
	p.ID, p.CreatedAt = ids.New(phrasePrefx), s.d.Now().Unix()
	if err := s.d.Store.Q.VoicePhraseInsert(ctx, db.VoicePhraseInsertParams{ID: p.ID, Said: p.Said, Means: p.Means, CreatedAt: p.CreatedAt}); err != nil {
		return Phrase{}, ErrStorage
	}
	return p, nil
}

func (s *Service) DeletePhrase(ctx context.Context, id string) error {
	if !ids.Valid(id, phrasePrefx) {
		return ErrMissing
	}
	n, err := s.d.Store.Q.VoicePhraseDelete(ctx, id)
	switch {
	case err != nil:
		return ErrStorage
	case n == 0:
		return ErrMissing
	}
	return nil
}

// ForgetPhrases deletes every phrase and recording the owner kept.
func (s *Service) ForgetPhrases(ctx context.Context) error {
	if err := s.d.Store.Q.VoicePhrasesForget(ctx); err != nil {
		return ErrStorage
	}
	return nil
}
