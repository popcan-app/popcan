package admin

import (
	"context"
	"errors"
	"net/http"

	"github.com/popcan-app/popcan/internal/api"
)

// What a restart would break off.
const (
	BusyBackup = "backup"
	BusyPhone  = "phone"
)

var (
	ErrNoRestart = errors.New("admin: nothing starts popcan again on this host")
	ErrBusy      = errors.New("admin: work is going on that a restart would break")
)

type Restart struct {
	// Possible says that the host starts Popcan again when it ends.
	Possible func(ctx context.Context) bool
	Busy     func(ctx context.Context) string
	// Do ends the server the way a signal does.
	Do      func()
	Stopped func(ctx context.Context) []AdminStopped
}

type AdminStopped struct {
	Kind  string `json:"kind" enum:"run,chat"`
	ID    string `json:"id"`
	Title string `json:"title"`
	Skill string `json:"skill,omitempty"`
	Task  string `json:"task,omitempty" doc:"The task that started it"`
}

type AdminRestart struct {
	Possible bool           `json:"possible" doc:"The host starts Popcan again by itself"`
	Busy     string         `json:"busy,omitempty" enum:"backup,phone" doc:"What has to end before a restart"`
	Started  int64          `json:"started"`
	Stopped  []AdminStopped `json:"stopped" doc:"What was at work when Popcan last ended and did not go on"`
}

func (s *Service) SetRestart(r Restart) { s.restart = r }

func (s *Service) RestartState(ctx context.Context) AdminRestart {
	out := AdminRestart{Started: s.started.Unix(), Stopped: []AdminStopped{}}
	if s.restart.Possible != nil {
		out.Possible = s.restart.Possible(ctx)
	}
	if s.restart.Busy != nil {
		out.Busy = s.restart.Busy(ctx)
	}
	if s.restart.Stopped != nil {
		out.Stopped = s.restart.Stopped(ctx)
	}
	return out
}

func (s *Service) Restart(ctx context.Context) error {
	st := s.RestartState(ctx)
	switch {
	case !st.Possible || s.restart.Do == nil:
		return ErrNoRestart
	case st.Busy != "":
		return ErrBusy
	}
	s.restart.Do()
	return nil
}

func registerRestart(s *api.Server, svc *Service, recent func(context.Context) error) {
	api.Register(s, op("system-restart-state", http.MethodGet, "/api/v1/system/restart", "Whether Popcan can be restarted here, and what its last end stopped halfway (owner session only)"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body AdminRestart }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			return &struct{ Body AdminRestart }{Body: svc.RestartState(ctx)}, nil
		})
	api.Register(s, op("system-restart", http.MethodPost, "/api/v1/system/restart", "Restart Popcan; the phone goes on (owner session signed in recently)"),
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Restart(ctx))
		})
}
