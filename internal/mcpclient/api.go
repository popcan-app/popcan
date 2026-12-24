package mcpclient

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

func errHTTP(err error) error {
	if e, ok := errors.AsType[*SignInError](err); ok {
		return api.Coded(http.StatusConflict, e.Code, e.Error())
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, ErrInvalid), errors.Is(err, ErrURL), errors.Is(err, ErrAddress):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, ErrTooMany), errors.Is(err, ErrTaken), errors.Is(err, ErrChanged):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, ErrReach), errors.Is(err, ErrAuth), errors.Is(err, ErrSignIn), errors.Is(err, ErrSignInNew), errors.Is(err, ErrScope), errors.Is(err, ErrTooLarge), errors.Is(err, ErrAnswer), errors.Is(err, ErrCall), errors.Is(err, ErrTimeout):
		return huma.Error502BadGateway(err.Error())
	}
	return api.Fail(err, "MCP servers failed")
}

func ownerOnly(ctx context.Context) error {
	if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" {
		return huma.Error403Forbidden("only the owner can change MCP servers")
	}
	return nil
}

// signInErr gives failures on the way to a sign-in the code the panel has words for.
func signInErr(err error) error {
	for e, code := range errCodes {
		if errors.Is(err, e) {
			return api.Coded(http.StatusBadGateway, code, e.Error())
		}
	}
	return errHTTP(err)
}

func panelSession(ctx context.Context) (api.Request, error) {
	if err := ownerOnly(ctx); err != nil {
		return api.Request{}, err
	}
	r := api.RequestFrom(ctx)
	if r.Session == "" {
		return r, huma.Error403Forbidden("the panel's session only")
	}
	return r, nil
}

type serverOut struct{ Body ExternalServer }

type removedOut struct {
	Body struct {
		SignInLeftAt string `json:"signInLeftAt,omitempty" doc:"Host of a provider that did not confirm the end of the sign-in; the owner ends it there"`
	}
}

type signInOut struct{ Body SignInStart }

func Register(s *api.Server, svc *Service) {
	tags := []string{"MCP servers"}
	api.Register(s, api.Scoped(huma.Operation{OperationID: "mcp-servers", Method: http.MethodGet, Path: "/api/v1/agent/mcp-servers", Summary: "MCP servers the owner added for chats and skills, with their tools; tokens are never returned (owner only: addresses may hold secrets)", Tags: tags}, "settings.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []ExternalServer }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			l, err := svc.List(ctx)
			return &struct{ Body []ExternalServer }{Body: l}, errHTTP(err)
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "mcp-server-add", Method: http.MethodPost, Path: "/api/v1/agent/mcp-servers", Summary: "Add an MCP server over streamable HTTP; its token goes to Stash; with auth oauth the owner signs in next, through mcp-server-sign-in (owner only)", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				Name         string `json:"name" minLength:"1" maxLength:"12" pattern:"^[a-z][a-z0-9-]{0,11}$"`
				URL          string `json:"url" minLength:"1" maxLength:"512"`
				Auth         string `json:"auth" enum:"none,bearer,oauth"`
				Token        string `json:"token,omitempty" maxLength:"4096"`
				ClientID     string `json:"clientId,omitempty" maxLength:"1024" doc:"For oauth: a client ID the owner got from the provider; without one Popcan introduces itself"`
				ClientSecret string `json:"clientSecret,omitempty" maxLength:"2048"`
				Private      bool   `json:"private,omitempty" doc:"Let the server's own address be on the home network"`
				Reach        string `json:"reach" enum:"chat,runtime,both" doc:"chat: the owner's chats; runtime: skills that hold the need mcp:<name>; both"`
			}
		},
		) (*serverOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			b := in.Body
			out, err := svc.Add(ctx, NewServer{Name: b.Name, URL: b.URL, Auth: b.Auth, Token: b.Token, ClientID: b.ClientID, ClientSecret: b.ClientSecret, Private: b.Private, Reach: b.Reach})
			if err != nil {
				return nil, errHTTP(err)
			}
			return &serverOut{Body: out}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "mcp-server-update", Method: http.MethodPatch, Path: "/api/v1/agent/mcp-servers/{id}", Summary: "Switch an MCP server on or off, or change who reaches it (owner only)", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Enabled *bool   `json:"enabled,omitempty"`
				Reach   *string `json:"reach,omitempty" enum:"chat,runtime,both"`
				Private *bool   `json:"private,omitempty"`
			}
		},
		) (*serverOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			out, err := svc.Update(ctx, in.ID, ServerPatch{Enabled: in.Body.Enabled, Reach: in.Body.Reach, Private: in.Body.Private})
			if err != nil {
				return nil, errHTTP(err)
			}
			return &serverOut{Body: out}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "mcp-server-delete", Method: http.MethodDelete, Path: "/api/v1/agent/mcp-servers/{id}", Summary: "Remove an MCP server and its token from Stash, and take an OAuth sign-in back at the provider (owner only)", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"40"`
		},
		) (*removedOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			left, err := svc.Delete(ctx, in.ID)
			if err != nil {
				return nil, errHTTP(err)
			}
			out := &removedOut{}
			out.Body.SignInLeftAt = left
			return out, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "mcp-server-sign-in", Method: http.MethodPost, Path: "/api/v1/agent/mcp-servers/{id}/sign-in", Summary: "Start an OAuth sign-in: answers the provider the MCP server names and, once the owner agreed to it, the address to open in this browser (the owner's panel session only)", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Provider string `json:"provider,omitempty" maxLength:"2048" doc:"The provider the owner agreed to, as the first answer named it; not needed for one the owner has signed in at"`
			}
		},
		) (*signInOut, error) {
			r, err := panelSession(ctx)
			if err != nil {
				return nil, err
			}
			start, err := svc.BeginSignIn(ctx, in.ID, r.Session, r.Origin(), in.Body.Provider)
			if err != nil {
				return nil, signInErr(err)
			}
			return &signInOut{Body: start}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "mcp-server-sign-in-finish", Method: http.MethodPost, Path: "/api/v1/agent/mcp-servers/sign-in/finish", Summary: "Finish an OAuth sign-in with what the provider sent the browser back with (the panel session that started it only)", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				State string `json:"state" minLength:"1" maxLength:"128"`
				Code  string `json:"code,omitempty" maxLength:"4096"`
				Iss   string `json:"iss,omitempty" maxLength:"2048"`
				Error string `json:"error,omitempty" maxLength:"128"`
			}
		},
		) (*serverOut, error) {
			r, err := panelSession(ctx)
			if err != nil {
				return nil, err
			}
			b := in.Body
			out, err := svc.FinishSignIn(ctx, r.Session, SignInAnswer{State: b.State, Code: b.Code, Issuer: b.Iss, Error: b.Error})
			if err != nil {
				return nil, signInErr(err)
			}
			return &serverOut{Body: out}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "mcp-server-client", Method: http.MethodPut, Path: "/api/v1/agent/mcp-servers/{id}/client", Summary: "Set the OAuth client ID the owner got from the provider, or none; ends the present sign-in (owner only)", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				ClientID     string `json:"clientId" maxLength:"1024"`
				ClientSecret string `json:"clientSecret,omitempty" maxLength:"2048"`
			}
		},
		) (*serverOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			out, err := svc.SetClient(ctx, in.ID, in.Body.ClientID, in.Body.ClientSecret)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &serverOut{Body: out}, nil
		})
	s.Mux.HandleFunc("GET "+DocumentPath, func(w http.ResponseWriter, r *http.Request) {
		b, ok := svc.ClientDocument(r.Context(), api.OriginOf(r))
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(b)
	})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "mcp-server-check", Method: http.MethodPost, Path: "/api/v1/agent/mcp-servers/{id}/check", Summary: "List an MCP server's tools again; changed tools stay off until allowed (owner only)", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"40"`
		},
		) (*serverOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			if err := svc.Check(ctx, in.ID); errors.Is(err, ErrNotFound) || errors.Is(err, ErrStorage) {
				return nil, errHTTP(err)
			}
			out, err := svc.Get(ctx, in.ID)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &serverOut{Body: out}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "mcp-server-tool", Method: http.MethodPatch, Path: "/api/v1/agent/mcp-servers/{id}/tools/{name}", Summary: "Allow a tool as it is now, switch it, mark it as changing things, or ask before each call (owner only)", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Name string `path:"name" maxLength:"64"`
			Body struct {
				Enabled *bool  `json:"enabled,omitempty"`
				Mutates *bool  `json:"mutates,omitempty"`
				Ask     *bool  `json:"ask,omitempty"`
				Allow   bool   `json:"allow,omitempty" doc:"Take the tool in the version hash names"`
				Hash    string `json:"hash,omitempty" maxLength:"64" doc:"The hash of the version the owner read; needed with allow"`
			}
		},
		) (*serverOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			b := in.Body
			out, err := svc.SetTool(ctx, in.ID, in.Name, ToolPatch{Enabled: b.Enabled, Mutates: b.Mutates, Ask: b.Ask, Allow: b.Allow, Hash: b.Hash})
			if err != nil {
				return nil, errHTTP(err)
			}
			return &serverOut{Body: out}, nil
		})
}
