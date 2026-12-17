package skills

import (
	"context"
	"errors"
	"slices"
)

type FootprintFile struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

// Footprint is everything Delete removes for a skill, shown before the owner confirms.
type Footprint struct {
	Slug         string          `json:"slug"`
	App          string          `json:"app,omitempty"`
	Code         bool            `json:"code" doc:"Whether the skill's code is on main; false for what a skill deleted earlier left behind"`
	Functions    []string        `json:"functions"`
	Drafts       int             `json:"drafts"`
	Tasks        []string        `json:"tasks"`
	WalletItems  int             `json:"walletItems"`
	SealedCodes  int             `json:"sealedCodes" doc:"Wallet items whose code or secret is sealed in the Stash; deleted with them"`
	Widgets      []string        `json:"widgets"`
	Assets       int             `json:"assets"`
	Data         []FootprintFile `json:"data"`
	Storage      int             `json:"storage" doc:"Files in the skill's storage"`
	StorageBytes int64           `json:"storageBytes"`
}

func (f Footprint) empty() bool {
	return !f.Code && f.Drafts == 0 && len(f.Tasks) == 0 && f.WalletItems == 0 && len(f.Widgets) == 0 && f.Assets == 0 && len(f.Data) == 0 && f.Storage == 0
}

// DeleteHook lets another package count and delete what it keeps for a skill (tasks, Wallet
// items, widgets, assets, data); the composition root registers them.
type DeleteHook struct {
	Count  func(ctx context.Context, slug string, f *Footprint) error
	Delete func(ctx context.Context, slug string) error
}

func (s *Service) OnDelete(h DeleteHook) {
	s.mu.Lock()
	s.hooks = append(s.hooks, h)
	s.mu.Unlock()
}

func (s *Service) deleteHooks() []DeleteHook {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.hooks)
}

func (s *Service) Footprint(ctx context.Context, slug string) (Footprint, error) {
	if !ValidSlug(slug) {
		return Footprint{}, ErrInvalid
	}
	f := Footprint{Slug: slug, Functions: []string{}, Tasks: []string{}, Widgets: []string{}, Data: []FootprintFile{}}
	if sk, err := s.Get(ctx, slug); err == nil {
		f.Code, f.App = true, sk.App
		for _, fn := range sk.Functions {
			f.Functions = append(f.Functions, fn.Name)
		}
	}
	if drafts, err := s.repo.Drafts(slug); err == nil {
		f.Drafts = len(drafts)
	}
	for _, h := range s.deleteHooks() {
		if h.Count == nil {
			continue
		}
		if err := h.Count(ctx, slug, &f); err != nil {
			return Footprint{}, err
		}
	}
	if f.empty() {
		return Footprint{}, ErrNotFound
	}
	return f, nil
}

// Delete removes a skill and everything it keeps: its folder (a commit, so the code can come
// back from history, the data cannot), drafts, applies, approvals, tests, artifacts, binding,
// and through the hooks its tasks, Wallet items, widgets, assets and data. Runs and traces stay.
// A slug with only leftovers of a skill deleted earlier is cleared the same way.
func (s *Service) Delete(ctx context.Context, slug, author string) error {
	if err := s.notRenaming(); err != nil {
		return err
	}
	if _, err := s.Footprint(ctx, slug); err != nil {
		return err
	}
	s.mu.Lock()
	if _, err := s.repo.Delete(slug, author); err != nil && !errors.Is(err, ErrNotFound) {
		s.mu.Unlock()
		return err
	}
	if err := s.q.DeleteSkillApplies(ctx, slug); err != nil {
		s.mu.Unlock()
		return ErrStorage
	}
	if drafts, err := s.repo.Drafts(slug); err == nil {
		for _, d := range drafts {
			_ = s.repo.DeleteDraft(d.Actor, d.Slug)
		}
	}
	s.leases.End(slug, "")
	err := s.purge(ctx, slug)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	defer s.declaredChanged(ctx)
	for _, h := range s.deleteHooks() {
		if h.Delete == nil {
			continue
		}
		if err := h.Delete(ctx, slug); err != nil {
			return err
		}
	}
	return nil
}
