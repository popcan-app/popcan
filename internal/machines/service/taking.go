package service

import (
	"context"
	"net/http"

	"github.com/popcan-app/popcan/internal/machines"
)

var _ machines.MainTaker = (*Service)(nil)

func (s *Service) Taking(context.Context) (machines.MainTaking, error) {
	return machines.MainTaking{State: "none", Machines: []machines.MainFound{}, Things: []machines.MainFinding{}}, nil
}

func (s *Service) TakeOver(_ context.Context, off bool) (machines.MainTaking, error) {
	if !off {
		return machines.MainTaking{}, machines.ErrWord
	}
	return machines.MainTaking{}, machines.ErrNotBuilt
}

func (s *Service) GoWithout(context.Context) (machines.MainTaking, error) {
	return machines.MainTaking{}, machines.ErrNotBuilt
}

func (s *Service) AnswerFinding(context.Context, string, string, string, bool) (machines.MainTaking, error) {
	return machines.MainTaking{}, machines.ErrNotBuilt
}

// ServeNewer is at wire.NewerPath. It hears a wire.Newer.
func (s *Service) ServeNewer(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }
