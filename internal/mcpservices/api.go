package mcpservices

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/skills"
)

func errHTTP(err error) error {
	if e, ok := errors.AsType[*RightsError](err); ok {
		return api.Coded(http.StatusConflict, "rights", e.Error())
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrNoKey):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, ErrInvalid), errors.Is(err, skills.ErrInvalid), errors.Is(err, skills.ErrNotFound), errors.Is(err, skills.ErrDenied):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, ErrTaken):
		return api.Coded(http.StatusConflict, "taken", err.Error())
	case errors.Is(err, ErrTooMany):
		return api.Coded(http.StatusConflict, "full", err.Error())
	case errors.Is(err, ErrFile), errors.Is(err, skills.ErrNotApproved):
		return huma.Error409Conflict(err.Error())
	}
	return api.Fail(err, "MCP services failed")
}

type serviceOut struct{ Body McpService }

type McpServiceKeyCreated struct {
	McpServiceKey
	Key string `json:"key" doc:"Shown once"`
}

// Register adds the operations, all for the owner's own session: what is on a list is lent to a program.
func Register(s *api.Server, svc *Service) {
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1/mcp-services" + path, Summary: summary, Tags: []string{"MCP services"}}
	}
	api.Register(s, op("mcp-services", http.MethodGet, "", "The owner's MCP services, each with an address, a closed list of tools, limits and its keys"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []McpService }, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			l, err := svc.List(ctx)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &struct{ Body []McpService }{Body: l}, nil
		})
	api.Register(s, op("mcp-service-ready", http.MethodGet, "/ready-tools", "Popcan's own tools a service can have without code, and what can be fixed in them"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []McpReadyTool }, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{ Body []McpReadyTool }{Body: svc.Ready()}, nil
		})
	api.Register(s, op("mcp-service-drafts", http.MethodGet, "/drafts", "New services from code that have no address yet: those agents write, and those that wait for the owner"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []McpServiceDraft }, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			l, err := svc.Drafts(ctx)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &struct{ Body []McpServiceDraft }{Body: l}, nil
		})
	api.Register(s, op("mcp-service-create", http.MethodPost, "", "Make an MCP service; a tool's rights are what the owner accepts for it"),
		func(ctx context.Context, in *struct {
			Body struct {
				Name string `json:"name" minLength:"1" maxLength:"32" pattern:"^[a-z][a-z0-9-]{0,31}$" doc:"The end of its address"`
				McpServiceInput
			}
		},
		) (*serviceOut, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			v, err := svc.Create(ctx, in.Body.Name, in.Body.McpServiceInput)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &serviceOut{Body: v}, nil
		})
	api.Register(s, op("mcp-service-update", http.MethodPut, "/{name}", "Replace an MCP service; of one made from code only enabled and limits change; 409 with the code rights when a function may do more than was accepted"),
		func(ctx context.Context, in *struct {
			Name string `path:"name" maxLength:"64"`
			Body McpServiceInput
		},
		) (*serviceOut, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			v, err := svc.Update(ctx, in.Name, in.Body)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &serviceOut{Body: v}, nil
		})
	api.Register(s, op("mcp-service-delete", http.MethodDelete, "/{name}", "Remove an MCP service and its keys. One made from code goes with its skill: code, tasks, widgets and data (skills-delete)"),
		func(ctx context.Context, in *struct {
			Name string `path:"name" maxLength:"64"`
		},
		) (*struct{}, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			return nil, errHTTP(svc.Delete(ctx, in.Name))
		})
	api.Register(s, op("mcp-service-key-create", http.MethodPost, "/{name}/keys", "Make a key for one program; it opens this service and nothing else"),
		func(ctx context.Context, in *struct {
			Name string `path:"name" maxLength:"64"`
			Body struct {
				Name string `json:"name" minLength:"1" maxLength:"80" doc:"The program that gets it"`
			}
		},
		) (*struct{ Body McpServiceKeyCreated }, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			key, k, err := svc.CreateKey(ctx, in.Name, in.Body.Name)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &struct{ Body McpServiceKeyCreated }{Body: McpServiceKeyCreated{McpServiceKey: k, Key: key}}, nil
		})
	api.Register(s, op("mcp-service-key-delete", http.MethodDelete, "/{name}/keys/{key}", "Take a key back; it stops working at once"),
		func(ctx context.Context, in *struct {
			Name string `path:"name" maxLength:"64"`
			Key  string `path:"key" maxLength:"40"`
		},
		) (*struct{}, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			return nil, errHTTP(svc.DeleteKey(ctx, in.Name, in.Key))
		})
}
