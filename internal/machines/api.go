package machines

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const ScopeRead = "server.read"

func errHTTP(err error) error {
	for _, k := range []struct {
		err          error
		status       int
		code, detail string
	}{
		{ErrName, http.StatusUnprocessableEntity, "name", "this cannot be a name"},
		{ErrMain, http.StatusConflict, "main", "Popcan runs on this machine"},
		{ErrUsed, http.StatusConflict, "used", "the phone or an app is still on this machine"},
		{ErrFull, http.StatusConflict, "full", "there cannot be more machines"},
		{ErrAddress, http.StatusConflict, "address", "Popcan has no address another machine could reach"},
		{ErrPhone, http.StatusConflict, "phone", "there is a phone already, and it cannot be moved to another machine yet; delete it to make a new one there"},
		{ErrExits, http.StatusConflict, "exits", "there cannot be more ways out; turn off a VPN or another machine first"},
		{ErrFit, http.StatusConflict, "fit", "the phone cannot run on this machine"},
		{ErrMoving, http.StatusConflict, "moving", "the phone moves to another machine now; stop the move or wait for its end"},
		{ErrKept, http.StatusConflict, "kept", "a move left an older phone; go back to it or delete it first"},
		{ErrWord, http.StatusUnprocessableEntity, "word", "say first that the lost server is off and stays off"},
		{ErrLater, http.StatusConflict, "later", "another Popcan took these servers over after this backup; say again that that one is off too"},
		{ErrStore, http.StatusConflict, "store", "no copy of it is known here; accept or add the place of the backups first"},
		{ErrMainMoves, http.StatusConflict, "main-moves", "Popcan moves to another server now; stop that or wait for its end"},
		{ErrTaking, http.StatusConflict, "taking", "this server has not taken over the others yet"},
		{ErrCopying, http.StatusConflict, "copying", "a backup is made or brought back now; try again when it is done"},
		{ErrState, http.StatusConflict, "state", "this is not possible while the machine leaves or is updated"},
		{ErrTaken, http.StatusConflict, "taken", "another phone lies on this machine; take it or delete it first"},
		{ErrNewer, http.StatusConflict, "newer", "the phone on this machine was in use after it was left, so nothing is copied over it; take it with phone-move-take or delete it"},
		{devices.ErrUnfinished, http.StatusConflict, "unfinished", "a copy of the phone that was not finished lies on this machine; delete it first"},
		{wire.ErrPlacement, http.StatusConflict, "again", "this machine knows a newer place of the phone than Popcan does; try again in a minute"},
		{ErrNoPhone, http.StatusConflict, "phone", "there is no phone with data"},
		{ErrNoWay, http.StatusConflict, "way", "there is nothing to go back to or to stop"},
		{ErrFile, http.StatusUnprocessableEntity, "file", "this file does not take the place of the app: it needs the same app and signer, and code for the other processor"},
		{ErrNotBuilt, http.StatusNotImplemented, "not-built", "this version of Popcan cannot do this yet"},
		{wire.ErrProtocol, http.StatusConflict, "outdated", "the machine needs an update of Popcan first"},
		{devices.ErrState, http.StatusConflict, "busy", "Popcan is working on the phone; try again when that is done"},
		{wire.ErrAway, http.StatusServiceUnavailable, "away", "the machine does not answer"},
	} {
		if errors.Is(err, k.err) {
			return api.Coded(k.status, k.code, k.detail)
		}
	}
	if errors.Is(err, ErrNotFound) || errors.Is(err, wire.ErrClosed) {
		return huma.Error404NotFound("not found")
	}
	return api.Err(err)
}

type body[T any] struct{ Body T }

func answer[T any](v T, err error) (*body[T], error) {
	if err != nil {
		return nil, errHTTP(err)
	}
	return &body[T]{v}, nil
}

// forOthers takes out what only the owner's own session sees.
func forOthers(ctx context.Context, s Server) Server {
	if api.OwnerOnly(ctx) != nil {
		s.From = ""
	}
	return s
}

type Path struct {
	Machine string `path:"machine" maxLength:"40"`
}

type CodePath struct {
	Code string `path:"code" maxLength:"40"`
}

type Switch struct {
	On bool `json:"on"`
}

type none struct{}

// Register adds the operations whether the part is on or not. While svc is nil it is off.
func Register(s *api.Server, svc Service, on func(context.Context) bool, recent func(context.Context) error) {
	s.PrefixSchemas("github.com/popcan-app/popcan/internal/machines", "Machine")
	s.PrefixSchemas("github.com/popcan-app/popcan/internal/machines/wire", "Machine")
	works := func(ctx context.Context) bool { return svc != nil && on(ctx) }
	op := func(id, method, at, summary string) huma.Operation {
		return api.Switched(huma.Operation{OperationID: id, Method: method, Path: "/api/v1" + at, Summary: summary, Tags: []string{"Servers"}}, works)
	}
	read := func(o huma.Operation) huma.Operation { return api.Scoped(o, ScopeRead) }

	api.Register(s, read(op("machines-list", http.MethodGet, "/machines", "The machines Popcan runs on, the one with the panel first")),
		func(ctx context.Context, _ *none) (*body[[]Server], error) {
			list, err := svc.List(ctx)
			list = slices.Clone(list)
			for i := range list {
				list[i] = forOthers(ctx, list[i])
			}
			return answer(list, err)
		})
	api.Register(s, read(op("machines-get", http.MethodGet, "/machines/{machine}", "One machine with its checks and whether the phone could run there")),
		func(ctx context.Context, in *Path) (*body[ServerDetail], error) {
			d, err := svc.Get(ctx, in.Machine)
			if api.OwnerOnly(ctx) != nil {
				d.Server, d.Checks = forOthers(ctx, d.Server), slices.Clone(d.Checks)
				for i := range d.Checks {
					d.Checks[i].Detail = ""
				}
			}
			return answer(d, err)
		})
	api.Register(s, op("machines-uses", http.MethodGet, "/machines/{machine}/uses", "What stops, waits or cannot be reached while a machine is away, and what keeps it from being removed (owner only)"),
		func(ctx context.Context, in *Path) (*body[[]Use], error) { return answer(svc.Uses(ctx, in.Machine)) })
	api.Register(s, op("machines-rename", http.MethodPatch, "/machines/{machine}", "Give a machine another name (owner only)"),
		func(ctx context.Context, in *struct {
			Path
			Body struct {
				Name string `json:"name" minLength:"1" maxLength:"40"`
			}
		},
		) (*body[Server], error) {
			return answer(svc.Rename(ctx, in.Machine, in.Body.Name))
		})
	api.Register(s, op("machines-exit-put", http.MethodPut, "/machines/{machine}/exit", "Let apps of the phone use the internet from a machine, or not (owner only, recent sign-in)"),
		func(ctx context.Context, in *struct {
			Path
			Body Switch
		},
		) (*body[Server], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(svc.SetExit(ctx, in.Machine, in.Body.On))
		})
	api.Register(s, op("machines-check", http.MethodPost, "/machines/{machine}/check", "Ask a machine how it is and measure the line to it (owner only)"),
		func(ctx context.Context, in *Path) (*body[ServerDetail], error) {
			return answer(svc.Check(ctx, in.Machine))
		})
	api.Register(s, op("machines-update", http.MethodPost, "/machines/{machine}/update", "Bring a machine to the version of this Popcan now (owner only)"),
		func(ctx context.Context, in *Path) (*body[Server], error) { return answer(svc.Update(ctx, in.Machine)) })
	api.Register(s, op("machines-remove", http.MethodDelete, "/machines/{machine}", "Remove a machine and delete what Popcan put there. 409 with the code used while the phone or an app is on it (owner only, recent sign-in)"),
		func(ctx context.Context, in *struct {
			Path
			Lost bool `query:"lost" doc:"It is gone for good: it is not asked, and never let in again, whatever is on it"`
		},
		) (*body[Server], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(svc.Remove(ctx, in.Machine, in.Lost))
		})

	api.Register(s, op("machines-code-create", http.MethodPost, "/machine-codes", "Make a code with which one machine can join in the next 15 minutes (owner only, recent sign-in)"),
		func(ctx context.Context, _ *none) (*body[NewCode], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(svc.NewCode(ctx))
		})
	api.Register(s, op("machines-code-get", http.MethodGet, "/machine-codes/{code}", "Whether a machine joined with a code (owner only)"),
		func(ctx context.Context, in *CodePath) (*body[Code], error) { return answer(svc.Code(ctx, in.Code)) })
	api.Register(s, op("machines-code-drop", http.MethodDelete, "/machine-codes/{code}", "Let nobody join with a code any more (owner only)"),
		func(ctx context.Context, in *CodePath) (*none, error) {
			if err := svc.DropCode(ctx, in.Code); err != nil {
				return nil, errHTTP(err)
			}
			return nil, nil //nolint:nilnil // huma answers 204
		})
	hello := op("machines-hello", http.MethodGet, "/machines/hello", "Who this Popcan is, for a machine that joins. 404 while no code is open")
	hello.Path = wire.HelloPath
	api.Register(s, api.Public(hello), func(ctx context.Context, _ *none) (*body[wire.Hello], error) { return answer(svc.Hello(ctx)) })

	api.Register(s, op("phone-place", http.MethodGet, "/device/place", "The machine the phone is on, or where a new one could be made (owner only)"),
		func(ctx context.Context, _ *none) (*body[PhonePlace], error) { return answer(svc.Phone(ctx)) })
	api.Register(s, op("phone-place-put", http.MethodPut, "/device/place", "Say where a new phone will be made; 409 with the code phone while there is one, or kept while a move left an older one (owner only, recent sign-in)"),
		func(ctx context.Context, in *struct {
			Body struct {
				Machine string `json:"machine" maxLength:"40"`
			}
		},
		) (*body[PhonePlace], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(svc.PlacePhone(ctx, in.Body.Machine))
		})
	api.Register(s, op("phone-delete", http.MethodDelete, "/device/place", "Delete the phone with its apps, its data and the copies on its machine; it stays off, and a new one can be placed anywhere; 409 with the code moving while it moves (owner only, recent sign-in)"),
		func(ctx context.Context, _ *none) (*body[PhonePlace], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(svc.DeletePhone(ctx))
		})
	api.Register(s, op("phone-logins", http.MethodGet, "/device/logins", "The logins a phone on another machine asked for, and whether they are stopped (owner only)"),
		func(ctx context.Context, _ *none) (*body[PhoneLogins], error) { return answer(svc.Logins(ctx)) })
	api.Register(s, op("phone-logins-put", http.MethodPut, "/device/logins", "Go on filling in logins on another machine after too many were asked for, or stop it (owner only, recent sign-in)"),
		func(ctx context.Context, in *struct{ Body Switch }) (*body[PhoneLogins], error) {
			if err := recent(ctx); err != nil {
				return nil, err
			}
			return answer(svc.AllowLogins(ctx, in.Body.On))
		})
}
