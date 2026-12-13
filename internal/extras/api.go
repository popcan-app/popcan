package extras

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/audit"
	"github.com/popcan-app/popcan/internal/devices"
)

type Overview struct {
	Extras   []Status       `json:"extras"`
	Warnings map[string]int `json:"warnings" doc:"Current warning version of every extra"`
}

type CatalogEntry struct {
	Name        string   `json:"name" enum:"microg,aurora"`
	Repo        string   `json:"repo" doc:"The F-Droid repository Popcan downloads from"`
	Packages    []string `json:"packages"`
	Signer      string   `json:"signer" doc:"SHA-256 of the DER-encoded signing certificate as Android reports it; every download and installed package must be signed by it (an installed microG package with the signature override may also report the certificate it spoofs on device images before the fix)"`
	IndexSigner string   `json:"indexSigner" doc:"The signer the repository's index lists for these packages, used only to choose versions from it; for microG it is the certificate microG spoofs, not the one it is signed with"`
	System      bool     `json:"system" doc:"Installed as a privileged system app, with the signature override"`
	Warning     int      `json:"warning" doc:"Version of the warning the owner must accept"`
}

type requestBody struct {
	Action  string `json:"action" enum:"install,update"`
	Consent int    `json:"consent" minimum:"0" maximum:"1000" doc:"Version of the warning the owner accepted"`
}

type ExtraPath struct {
	ID   string `path:"id" pattern:"^[a-z][a-z0-9]{1,31}$" doc:"Device id"`
	Name string `path:"name" enum:"microg,aurora"`
}

func Owner(ctx context.Context) (string, error) {
	p, _ := api.PrincipalFrom(ctx)
	if p.Kind != "owner" && p.Kind != "server" {
		return "", huma.Error403Forbidden("only the owner's own session can do this")
	}
	return audit.Actor(api.Event{Principal: p}), nil
}

func APIErr(err error) error {
	switch {
	case errors.Is(err, ErrUnknown):
		return huma.Error404NotFound("unknown extra")
	case errors.Is(err, ErrConsent):
		return huma.Error400BadRequest("consent to the current warning is required")
	case errors.Is(err, devices.ErrNotFound):
		return huma.Error404NotFound("device not found")
	}
	return api.Err(err)
}

func op(id, method, p, summary, scope string) huma.Operation {
	return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: p, Summary: summary, Tags: []string{"Devices"}}, scope)
}

func Register(s *api.Server, svc *Service) {
	s.PrefixSchemas(reflect.TypeFor[Status]().PkgPath(), "Extra")
	api.Register(s, op("extras-catalog", http.MethodGet, "/api/v1/extras", "The services a device can get from outside Popcan", "devices.read"),
		func(context.Context, *struct{}) (*struct{ Body []CatalogEntry }, error) {
			out := []CatalogEntry{}
			for _, x := range svc.cat {
				out = append(out, CatalogEntry{Name: x.Name, Repo: x.Repo, Packages: x.Packages, Signer: x.Signer, IndexSigner: cmp.Or(x.IndexSigner, x.Signer), System: x.System, Warning: x.Warning})
			}
			return &struct{ Body []CatalogEntry }{Body: out}, nil
		})
	api.Register(s, op("devices-extras", http.MethodGet, "/api/v1/devices/{id}/extras", "State of microG and Aurora Store on a device", "devices.read"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" pattern:"^[a-z][a-z0-9]{1,31}$" doc:"Device id"`
		},
		) (*struct{ Body Overview }, error) {
			list, err := svc.Statuses(ctx, in.ID)
			if err != nil {
				return nil, APIErr(err)
			}
			return &struct{ Body Overview }{Body: Overview{Extras: list, Warnings: Warnings()}}, nil
		})
	run := op("devices-extras-run", http.MethodPost, "/api/v1/devices/{id}/extras/{name}", "Install or update microG or Aurora Store (owner only)", "devices.write")
	run.DefaultStatus = http.StatusAccepted
	api.Register(s, run, func(ctx context.Context, in *struct {
		ExtraPath
		Body requestBody
	},
	) (*struct{ Body Status }, error) {
		return svc.handle(ctx, in.ID, in.Name, in.Body.Action, in.Body.Consent)
	})
	rm := op("devices-extras-remove", http.MethodDelete, "/api/v1/devices/{id}/extras/{name}", "Remove microG or Aurora Store (owner only)", "devices.write")
	rm.DefaultStatus = http.StatusAccepted
	api.Register(s, rm, func(ctx context.Context, in *ExtraPath) (*struct{ Body Status }, error) {
		return svc.handle(ctx, in.ID, in.Name, WantRemove, 0)
	})
}

func (s *Service) handle(ctx context.Context, device, name, want string, consent int) (*struct{ Body Status }, error) {
	actor, err := Owner(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := s.o.Fleet.Get(ctx, device); err != nil {
		return nil, APIErr(err)
	}
	if err := s.Request(ctx, device, name, want, consent, actor); err != nil {
		return nil, APIErr(err)
	}
	list, err := s.Statuses(ctx, device)
	if err != nil {
		return nil, APIErr(err)
	}
	for _, st := range list {
		if st.Name == name {
			return &struct{ Body Status }{Body: st}, nil
		}
	}
	return nil, APIErr(ErrUnknown)
}
