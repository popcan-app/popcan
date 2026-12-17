package mcp

import (
	"context"
	"slices"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/cards"
	"github.com/popcan-app/popcan/internal/toolbox"
)

const (
	// ExtensionUI is MCP Apps, specification 2026-01-26.
	ExtensionUI = "io.modelcontextprotocol/ui"
	CardMIME    = "text/html;profile=mcp-app"
	CardURI     = "ui://popcan/"
)

// CardSupport is what a client's capabilities say about MCP Apps.
type CardSupport int

const (
	// CardsUnknown is a request that carries no capabilities: before protocol 2026-07-28 a client sends them
	// only with initialize, and this endpoint keeps no sessions.
	CardsUnknown CardSupport = iota
	CardsNo
	CardsYes
)

func SupportOf(caps *sdk.ClientCapabilities) CardSupport {
	if caps == nil {
		return CardsUnknown
	}
	ext, ok := caps.Extensions[ExtensionUI].(map[string]any)
	if !ok {
		return CardsNo
	}
	types, _ := ext["mimeTypes"].([]any)
	if slices.Contains(types, any(CardMIME)) {
		return CardsYes
	}
	return CardsNo
}

// supportFor lets the owner's word about a token stand for what its client does not say.
func supportFor(c toolbox.Caller, caps *sdk.ClientCapabilities) CardSupport {
	if c.ShowsCards {
		return CardsYes
	}
	return SupportOf(caps)
}

func uiMeta(t toolbox.Tool) sdk.Meta {
	if t.Card == nil && t.Group != toolbox.GroupCard {
		return nil
	}
	ui := map[string]any{"visibility": []string{"model", "app"}}
	if t.Group == toolbox.GroupCard {
		ui["visibility"] = []string{"app"}
	}
	meta := sdk.Meta{"ui": ui}
	if t.Card != nil {
		ui["resourceUri"] = CardURI + t.Card.Name
		// The deprecated key, which hosts from before the specification read; the official server helper writes both.
		meta["ui/resourceUri"] = CardURI + t.Card.Name
	}
	return meta
}

func resourceMeta() sdk.Meta {
	none := []string{}
	return sdk.Meta{"ui": map[string]any{
		"csp":           map[string]any{"connectDomains": none, "resourceDomains": none, "frameDomains": none, "baseUriDomains": none},
		"prefersBorder": true,
	}}
}

func addCard(s *sdk.Server, name string) {
	uri := CardURI + name
	s.AddResource(&sdk.Resource{URI: uri, Name: name, Title: "Popcan card: " + name, MIMEType: CardMIME, Meta: resourceMeta()},
		func(context.Context, *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
			html, ok := cards.HTML(name)
			if !ok {
				return nil, sdk.ResourceNotFoundError(uri)
			}
			return &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{{URI: uri, MIMEType: CardMIME, Text: html, Meta: resourceMeta()}}}, nil
		})
}

// plainTools takes the cards out of the tool list of a client that says it cannot show them.
func plainTools(c toolbox.Caller) sdk.Middleware {
	return func(next sdk.MethodHandler) sdk.MethodHandler { return plainList(c, next) }
}

func plainList(c toolbox.Caller, next sdk.MethodHandler) sdk.MethodHandler {
	return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
		res, err := next(ctx, method, req)
		list, ok := res.(*sdk.ListToolsResult)
		r, isList := req.(*sdk.ListToolsRequest)
		if err != nil || !ok || !isList || supportFor(c, r.ClientCapabilities()) != CardsNo {
			return res, err
		}
		out := *list
		out.Tools = make([]*sdk.Tool, 0, len(list.Tools))
		for _, t := range list.Tools {
			ui, ok := t.Meta["ui"].(map[string]any)
			if !ok {
				out.Tools = append(out.Tools, t)
				continue
			}
			if v, _ := ui["visibility"].([]string); !slices.Contains(v, "model") {
				continue
			}
			plain := *t
			plain.Meta = nil
			out.Tools = append(out.Tools, &plain)
		}
		return &out, nil
	}
}

// withCard adds the card's data for the client to show. The text already says all of it.
func withCard(ctx context.Context, out *sdk.CallToolResult, c *toolbox.Card, support CardSupport) {
	if c == nil || support == CardsNo {
		return
	}
	out.StructuredContent = c.Data
	if c.Private != nil && (!c.Confirms || support == CardsYes) {
		out.Meta = c.Private(ctx)
	}
	if c.Brief == nil {
		return
	}
	out.StructuredContent = c.Brief
	if out.Meta == nil {
		out.Meta = sdk.Meta{}
	}
	out.Meta[toolbox.CardData] = c.Data
}
