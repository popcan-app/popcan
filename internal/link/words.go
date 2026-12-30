package link

import (
	"context"
	"errors"
)

var ErrNotBuilt = errors.New("link: not built yet")

type wordsOut struct {
	CacheControl string `header:"Cache-Control"`
	Body         LinkCreatedID
}

// Words answers the ID and its phrase, which Stash keeps.
func (s *Service) Words(context.Context) (LinkCreatedID, error) { return LinkCreatedID{}, ErrNotBuilt }

// KeepWords notes that the owner has the phrase.
func (s *Service) KeepWords(context.Context) error { return ErrNotBuilt }
