package mcpclient

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

func errHTTP(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, ErrInvalid), errors.Is(err, ErrURL), errors.Is(err, ErrAddress):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, ErrTooMany), errors.Is(err, ErrTaken), errors.Is(err, ErrChanged):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, ErrReach), errors.Is(err, ErrAuth), errors.Is(err, ErrTooLarge), errors.Is(err, ErrAnswer), errors.Is(err, ErrTimeout):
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

type serverOut struct{ Body ExternalServer }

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
	api.Register(s, api.Scoped(huma.Operation{OperationID: "mcp-server-add", Method: http.MethodPost, Path: "/api/v1/agent/mcp-servers", Summary: "Add an MCP server over streamable HTTP; its token goes to Stash (owner only)", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				Name    string `json:"name" minLength:"1" maxLength:"12" pattern:"^[a-z][a-z0-9-]{0,11}$"`
				URL     string `json:"url" minLength:"1" maxLength:"512"`
				Auth    string `json:"auth" enum:"none,bearer"`
				Token   string `json:"token,omitempty" maxLength:"4096"`
				Private bool   `json:"private,omitempty" doc:"Let the server's own address be on the home network"`
				Reach   string `json:"reach" enum:"chat,runtime,both" doc:"chat: the owner's chats; runtime: skills that hold the need mcp:<name>; both"`
			}
		},
		) (*serverOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			b := in.Body
			out, err := svc.Add(ctx, NewServer{Name: b.Name, URL: b.URL, Auth: b.Auth, Token: b.Token, Private: b.Private, Reach: b.Reach})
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
	api.Register(s, api.Scoped(huma.Operation{OperationID: "mcp-server-delete", Method: http.MethodDelete, Path: "/api/v1/agent/mcp-servers/{id}", Summary: "Remove an MCP server and its token from Stash (owner only)", Tags: tags}, "settings.write"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"40"`
		},
		) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, errHTTP(svc.Delete(ctx, in.ID))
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
