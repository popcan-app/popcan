package link

import "context"

type wordsOut struct {
	CacheControl string `header:"Cache-Control"`
	Body         LinkCreatedID
}

// BeginID gives a server that was just set up its ID, unless it has one or popcan.app is off.
func (s *Service) BeginID(ctx context.Context) error {
	if !s.opt.Switches(ctx).Enabled {
		return nil
	}
	k, err := s.keeper()
	if err != nil {
		return err
	}
	return k.Begin(ctx)
}

// Words answers the ID and its phrase, which Stash keeps.
func (s *Service) Words(ctx context.Context) (LinkCreatedID, error) {
	k, err := s.keeper()
	if err != nil {
		return LinkCreatedID{}, err
	}
	phrase, popID, err := k.Words(ctx)
	if err != nil {
		return LinkCreatedID{}, err
	}
	return LinkCreatedID{ID: popID, ShortID: shortID(popID), Phrase: phrase}, nil
}

// KeepWords notes that the owner has the phrase.
func (s *Service) KeepWords(ctx context.Context) error {
	k, err := s.keeper()
	if err != nil {
		return err
	}
	return k.KeepWords(ctx)
}
