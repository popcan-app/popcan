package wallet

import (
	"context"
	"encoding/json"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	lookWait  = 5 * time.Second
	LookEvery = 24 * time.Hour
)

type WalletLook struct {
	Icon  string `json:"icon,omitempty" doc:"asset:<sha256> of the app's launcher icon"`
	Color string `json:"color,omitempty" doc:"#rrggbb: the colour the app declares, else its icon's dominant colour"`
	From  string `json:"from,omitempty" enum:"theme,icon," doc:"Where color came from: the app's theme or its icon"`
}

type storedLook struct {
	WalletLook
	Package string `json:"package"`
}

type Looker interface {
	Look(ctx context.Context, device, pkg string) (WalletLook, error)
}

func (s *Service) SetLooker(l Looker) {
	s.mu.Lock()
	s.looker = l
	s.mu.Unlock()
}

func (s *Service) lookerOf() Looker {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.looker
}

func parseLook(raw string) storedLook {
	var l storedLook
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &l)
	}
	return l
}

func lookOf(raw string) *WalletLook {
	l := parseLook(raw)
	if l.Icon == "" && l.Color == "" {
		return nil
	}
	return &l.WalletLook
}

func (s *Service) ensureLook(ctx context.Context, id string) {
	l := s.lookerOf()
	if l == nil {
		return
	}
	r, err := s.st.Q.WalletGet(ctx, id)
	if err != nil {
		return
	}
	if r.Package == "" {
		if r.Kind == string(KindOffer) {
			s.inheritLook(ctx, r)
		}
		return
	}
	if parseLook(r.Look).Package == r.Package {
		return
	}
	if !s.lookUp(ctx, l, r) && r.Look != "" {
		if _, err := s.st.Q.WalletSetLook(ctx, db.WalletSetLookParams{ID: r.ID}); err == nil {
			s.touch()
		}
	}
}

func (s *Service) inheritLook(ctx context.Context, r db.WalletItem) {
	p, err := s.st.Q.WalletGet(ctx, r.ParentID)
	if err != nil || p.Look == r.Look {
		return
	}
	if n, err := s.st.Q.WalletSetLook(ctx, db.WalletSetLookParams{Look: p.Look, LookAt: p.LookAt, ID: r.ID}); err == nil && n > 0 {
		s.touch()
	}
}

func (s *Service) lookUp(ctx context.Context, l Looker, r db.WalletItem) bool {
	lctx, cancel := context.WithTimeout(ctx, lookWait)
	look, err := l.Look(lctx, r.Device, r.Package)
	cancel()
	if err != nil || (look.Icon == "" && look.Color == "") {
		return false
	}
	raw := jsonOf(storedLook{WalletLook: look, Package: r.Package})
	now := s.now().Unix()
	changed := raw != r.Look
	if _, err := s.st.Q.WalletSetLook(ctx, db.WalletSetLookParams{Look: raw, LookAt: now, ID: r.ID}); err != nil {
		return false
	}
	if r.Kind == string(KindCard) {
		if n, err := s.st.Q.WalletSetOfferLooks(ctx, db.WalletSetOfferLooksParams{Look: raw, LookAt: now, ParentID: r.ID}); err == nil && n > 0 {
			changed = true
		}
	}
	if changed {
		s.touch()
	}
	return true
}

func (s *Service) RefreshLooks(ctx context.Context, limit int) (int, error) {
	l := s.lookerOf()
	if l == nil {
		return 0, nil
	}
	ids, err := s.st.Q.WalletLooksDue(ctx, db.WalletLooksDueParams{Before: s.now().Add(-LookEvery).Unix(), Lim: int64(limit)})
	if err != nil {
		return 0, err
	}
	done := 0
	for _, id := range ids {
		if ctx.Err() != nil {
			return done, ctx.Err()
		}
		r, err := s.st.Q.WalletGet(ctx, id)
		if err != nil {
			continue
		}
		if s.lookUp(ctx, l, r) {
			done++
			continue
		}
		_, _ = s.st.Q.WalletSetLook(ctx, db.WalletSetLookParams{Look: r.Look, LookAt: s.now().Unix(), ID: r.ID})
	}
	return done, nil
}
