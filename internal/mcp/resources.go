package mcp

import (
	"context"
	"errors"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/toolbox"
)

const resourcePage = 50

// addTexts gives an agent's token the texts of the workspace and of its runs, and the ready prompts. A lite token has
// none: the box answers nothing for it.
func addTexts(s *sdk.Server, cfg Config, c toolbox.Caller) {
	templates := cfg.Box.Templates(c)
	for _, t := range templates {
		s.AddResourceTemplate(&sdk.ResourceTemplate{URITemplate: t.URI, Name: t.Name, Title: t.Title, Description: t.Description, MIMEType: t.MIME},
			func(ctx context.Context, req *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
				uri := req.Params.URI
				text, mime, err := cfg.Box.ReadResource(ctx, c, uri)
				called(ctx, cfg, c, "resources_read", err)
				if errors.Is(err, toolbox.ErrNoResource) {
					return nil, sdk.ResourceNotFoundError(uri)
				}
				if err != nil {
					return nil, errors.New(toolbox.Message(err))
				}
				return &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{{URI: uri, MIMEType: mime, Text: text}}}, nil
			})
	}
	if len(templates) > 0 {
		s.AddReceivingMiddleware(listTexts(cfg, c))
	}
	for _, p := range cfg.Box.Prompts(c) {
		args := make([]*sdk.PromptArgument, 0, len(p.Args))
		for _, a := range p.Args {
			args = append(args, &sdk.PromptArgument{Name: a.Name, Description: a.Description, Required: a.Required})
		}
		s.AddPrompt(&sdk.Prompt{Name: p.Name, Title: p.Title, Description: p.Description, Arguments: args},
			func(ctx context.Context, req *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
				text, err := cfg.Box.Prompt(ctx, c, p.Name, req.Params.Arguments)
				called(ctx, cfg, c, "prompts_get", err)
				if err != nil {
					return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: toolbox.Message(err)}
				}
				return &sdk.GetPromptResult{Description: p.Description, Messages: []*sdk.PromptMessage{{Role: "user", Content: &sdk.TextContent{Text: text}}}}, nil
			})
	}
}

func called(ctx context.Context, cfg Config, c toolbox.Caller, what string, err error) {
	if cfg.OnCall != nil {
		cfg.OnCall(context.WithoutCancel(ctx), c, what, err != nil)
	}
}

// listTexts adds the workspace's files to the resources when they are asked for, in pages. Reading the workspace for
// every other request would be a waste.
func listTexts(cfg Config, c toolbox.Caller) sdk.Middleware {
	return func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
			r, ok := req.(*sdk.ListResourcesRequest)
			if !ok || r.Params == nil {
				return next(ctx, method, req)
			}
			from := 0
			if r.Params.Cursor != "" {
				n, err := strconv.Atoi(r.Params.Cursor)
				if err != nil || n <= 0 || n > 10*toolbox.MaxResources {
					return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "the cursor is not one of this list"}
				}
				from, r.Params.Cursor = n, ""
			}
			res, err := next(ctx, method, req)
			list, ok := res.(*sdk.ListResourcesResult)
			if err != nil || !ok {
				return res, err
			}
			files, err := cfg.Box.Resources(ctx, c)
			if err != nil {
				return nil, errors.New(toolbox.Message(err))
			}
			out := *list
			all := out.Resources
			for _, f := range files {
				all = append(all, &sdk.Resource{URI: f.URI, Name: f.Name, Title: f.Title, MIMEType: f.MIME})
			}
			from = min(from, len(all))
			to := min(from+resourcePage, len(all))
			out.Resources, out.NextCursor = all[from:to], ""
			if to < len(all) {
				out.NextCursor = strconv.Itoa(to)
			}
			return &out, nil
		}
	}
}
