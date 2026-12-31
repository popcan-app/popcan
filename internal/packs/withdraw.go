package packs

import (
	"context"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/store/db"
)

// Withdraw stops the code of packs whose version their source took back. A server app goes on: a stolen source could switch
// off everybody's passwords otherwise. An empty source means all of them.
func (s *Service) Withdraw(ctx context.Context, source string) {
	rows, err := s.o.Store.Q.PackList(ctx)
	if err != nil {
		s.o.Log.Warn("the packs cannot be read", "error", err)
		return
	}
	for _, r := range rows {
		if source == "" || r.Source == source {
			s.withdrawn(ctx, r.ID)
		}
	}
}

func (s *Service) withdrawn(ctx context.Context, id string) {
	r, err := s.row(ctx, id)
	if err != nil || r == nil || r.RunAnyway != 0 {
		return
	}
	j, err := s.work(ctx, id)
	if err != nil || j != nil && j.Do == doAdd && !j.Settled && !j.Landed {
		return
	}
	h := headerOf(*r)
	if j != nil && !j.Settled && j.Landed && j.Do != doBack {
		// Its code runs already, whatever the rest of the yes waits for.
		h = j.Header
	}
	w := s.withdrawal(ctx, r.Source, id, h.Version)
	if w == nil && r.Stopped == "" {
		return
	}
	why := r.Stopped
	if w != nil {
		why = w.Why
	}
	of, err := s.runsNow(ctx, id, j)
	if err != nil {
		s.o.Log.Error("a pack its source took back could not be stopped", "pack", id, "error", err)
		return
	}
	code := len(of) > 0
	if code {
		if err := s.o.Code.PausePack(ctx, of, why); err != nil {
			s.o.Log.Error("a pack its source took back could not be stopped", "pack", id, "error", err)
			return
		}
	}
	state := State(r.State)
	if code && state == Added {
		state = Stopped
	}
	if r.Stopped == why && r.State == string(state) {
		return
	}
	if _, err := s.o.Store.Q.PackStoppedSet(ctx, db.PackStoppedSetParams{State: string(state), Stopped: why, UpdatedAt: s.o.Now().Unix(), ID: id}); err != nil {
		s.o.Log.Error("a pack its source took back could not be noted", "pack", id, "error", err)
		return
	}
	told := Tell{Kind: TellWithdrawn, Source: r.Source, Pack: id, Name: h.Name, SourceName: r.SourceName, Version: h.Version, Why: why}
	if code {
		s.o.Tell(ctx, told)
	}
	if h.Kind() == packfile.Server {
		told.Kind = TellServer
		s.o.Tell(ctx, told)
	}
}
