package service

import (
	"encoding/json"
	"net/http"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

// ServeRemoved tells a machine that was removed so, and nobody else anything.
func (s *Service) ServeRemoved(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var a wire.AskRemoved
	if r.Method != http.MethodPost || !s.o.On(ctx) || s.newer.Load() || wire.Decode(r.Body, wire.MaxMessage, &a) != nil {
		http.NotFound(w, r)
		return
	}
	row, err := s.o.Store.Q.MachineOfKey(ctx, a.Key.String())
	if err != nil || row.State != removed {
		http.NotFound(w, r)
		return
	}
	me, err := s.loaded(ctx)
	if err != nil || me.term == (wire.Term{}) || !me.key.Asks(a) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(me.key.SayRemoved(a, me.term.Number))
}
