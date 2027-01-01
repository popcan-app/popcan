package skills

import (
	"context"
	"slices"

	"github.com/popcan-app/popcan/internal/examples"
	"github.com/popcan-app/popcan/internal/scripthost"
)

// SeedFiles are the examples of the catalogue a new workspace starts with.
func SeedFiles() (map[string]scripthost.Files, error) {
	out := map[string]scripthost.Files{}
	for _, slug := range seedOrder {
		e, err := examples.Get(slug)
		if err != nil {
			return nil, err
		}
		out[slug] = e.Module()
	}
	return out, nil
}

var seedOrder = []string{"com-greenleaf-example", "weather"}

// unseeded lists the examples to add: all of them to an empty repository, and to one that holds only
// examples those it never had, because the seeding before was cut short.
func (s *Service) unseeded() ([]string, error) {
	slugs, err := s.repo.Slugs()
	if err != nil || len(slugs) == 0 {
		return seedOrder, err
	}
	if slices.ContainsFunc(slugs, func(slug string) bool { return !slices.Contains(seedOrder, slug) }) {
		return nil, nil
	}
	var out []string
	for _, slug := range seedOrder {
		hist, err := s.repo.History(slug, 1)
		if err != nil {
			return nil, err
		}
		if len(hist) == 0 {
			out = append(out, slug)
		}
	}
	return out, nil
}

// Seed adds the example skills. It writes none before all are read.
func (s *Service) Seed(ctx context.Context) error {
	slugs, err := s.unseeded()
	if err != nil || len(slugs) == 0 {
		return err
	}
	seeds, err := SeedFiles()
	if err != nil {
		return ErrStorage
	}
	type ready struct {
		meta Meta
		fns  []scripthost.FnSpec
	}
	read := map[string]ready{}
	for _, slug := range slugs {
		meta, fns, err := s.Check(ctx, seeds[slug])
		if err != nil {
			return err
		}
		read[slug] = ready{meta, fns}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if left, err := s.unseeded(); err != nil || !slices.Equal(left, slugs) {
		return err
	}
	for _, slug := range slugs {
		if _, err := s.store(ctx, slug, seeds[slug], read[slug].meta, read[slug].fns, "Add the example skill "+slug, "Popcan"); err != nil {
			return err
		}
	}
	return nil
}

// Prepare adds the example skills and reads the skills that changed. It needs
// scripts only for what is not stored yet. After scripthost.ErrUnavailable it can be repeated and goes
// on where it stopped.
func (s *Service) Prepare(ctx context.Context) error {
	if err := s.Seed(ctx); err != nil {
		return err
	}
	return s.Sync(ctx)
}
