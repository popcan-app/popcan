package appinstall

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/apphistory"
)

// Caller says who asks, with the name of a token from names.
func Caller(ctx context.Context, names func(ctx context.Context, token string) string) By {
	p, _ := api.PrincipalFrom(ctx)
	if p.Kind == "owner" {
		return By{Kind: apphistory.KindOwner, Actor: "owner"}
	}
	by := By{Kind: apphistory.KindClient, Actor: "token:" + p.TokenID}
	if names != nil {
		by.Label = names(ctx, p.TokenID)
	}
	return by
}

func Err(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid request")
	case errors.Is(err, ErrActive):
		return huma.Error409Conflict("this app is being installed already")
	case errors.Is(err, ErrVerdict):
		return huma.Error409Conflict("this file cannot be installed")
	case errors.Is(err, ErrDaily):
		return huma.Error429TooManyRequests("agents and clients brought enough new apps today; the owner can install this one")
	case errors.Is(err, ErrPhoneOff):
		return huma.Error409Conflict("the phone is off")
	case errors.Is(err, ErrLimit), errors.Is(err, ErrBusy):
		return huma.Error503ServiceUnavailable("too many installs at once")
	}
	return api.Err(err)
}

func op(id, method, path, summary, scope string) huma.Operation {
	return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Apps"}}, scope)
}

type AppJobs struct {
	Active []AppJob `json:"active" doc:"In the order they will be done"`
	Last   []AppJob `json:"last" doc:"What ended, newest first"`
}

type FilePath struct {
	File string `path:"file" maxLength:"64"`
}

func Register(s *api.Server, svc *Service, names func(ctx context.Context, token string) string) {
	api.Register(s, op("apps-jobs", http.MethodGet, "/api/v1/apps/jobs", "Installs and updates under way, and the last ones", "devices.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body AppJobs }, error) {
			a, l, err := svc.Jobs(ctx)
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body AppJobs }{AppJobs{a, l}}, nil
		})
	api.Register(s, op("apps-jobs-cancel", http.MethodDelete, "/api/v1/apps/jobs/{job}", "Cancel an install that has not reached the phone's installer", "devices.write"),
		func(ctx context.Context, in *struct {
			Job string `path:"job" maxLength:"64"`
		},
		) (*struct{}, error) {
			return nil, Err(svc.Cancel(ctx, in.Job))
		})
	api.Register(s, op("apps-update", http.MethodPost, "/api/v1/apps/updates/{package}/install", "Install the update found for an app as soon as nobody uses it", "devices.write"),
		func(ctx context.Context, in *struct {
			Package string `path:"package" maxLength:"255"`
		},
		) (*struct{ Body AppJob }, error) {
			j, err := svc.Update(ctx, in.Package, Caller(ctx, names))
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body AppJob }{j}, nil
		})
	api.Register(s, op("apps-update-all", http.MethodPost, "/api/v1/apps/updates/install", "Install every update that was found", "devices.write"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []AppJob }, error) {
			js, err := svc.UpdateAll(ctx, Caller(ctx, names))
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body []AppJob }{js}, nil
		})
	s.Mux.Handle("POST /api/v1/apps/files", s.RawObserved("devices.write", "apps-files-upload", svc.receive))
	api.Register(s, op("apps-files-get", http.MethodGet, "/api/v1/apps/files/{file}", "An uploaded app file and how it compares with the installed app", "devices.read"),
		func(_ context.Context, in *FilePath) (*struct{ Body AppFile }, error) {
			f, err := svc.File(in.File)
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body AppFile }{f}, nil
		})
	api.Register(s, op("apps-files-delete", http.MethodDelete, "/api/v1/apps/files/{file}", "Drop an uploaded app file", "devices.write"),
		func(ctx context.Context, in *FilePath) (*struct{}, error) {
			return nil, Err(svc.DropFile(ctx, in.File))
		})
	api.Register(s, op("apps-files-install", http.MethodPost, "/api/v1/apps/files/{file}/install", "Install an uploaded app file, the same bytes that were compared", "devices.write"),
		func(ctx context.Context, in *struct {
			FilePath
			Body struct {
				Permissions map[string]string `json:"permissions,omitempty" maxProperties:"12" doc:"For a new app only: a level (allow, use, ask, deny) per permission group"`
			}
		},
		) (*struct{ Body AppJob }, error) {
			j, err := svc.InstallFile(ctx, in.File, Caller(ctx, names), in.Body.Permissions)
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body AppJob }{j}, nil
		})
}

// uploadStall is how long an upload may stand still, since one at a time is read.
const uploadStall = 30 * time.Second

type moving struct {
	io.Reader
	rc    *http.ResponseController
	stall time.Duration
}

func (m moving) Read(p []byte) (int, error) {
	_ = m.rc.SetReadDeadline(time.Now().Add(m.stall))
	n, err := m.Reader.Read(p)
	if errors.Is(err, io.EOF) {
		_ = m.rc.SetReadDeadline(time.Time{})
	}
	return n, err
}

func (s *Service) receive(w http.ResponseWriter, r *http.Request) { s.receiveWithin(w, r, uploadStall) }

func (s *Service) receiveWithin(w http.ResponseWriter, r *http.Request, stall time.Duration) {
	q := r.URL.Query()
	f, err := s.Inspect(r.Context(), q.Get("name"), r.ContentLength, q.Get("package"), moving{http.MaxBytesReader(w, r.Body, max(r.ContentLength, 0)), http.NewResponseController(w), stall})
	if err != nil {
		status := http.StatusBadGateway
		if se, ok := errors.AsType[huma.StatusError](Err(err)); ok {
			status = se.GetStatus()
		}
		http.Error(w, http.StatusText(status), status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(f)
}
