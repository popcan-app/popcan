package mcp_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/mcp"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

const (
	previewURI = mcp.CardURI + "widget-preview"
	liveURI    = mcp.CardURI + "widget"
	draft      = `{"id":"card","definition":{"title":"Card","blocks":[{"type":"code","format":"qr","value":"GL-1","label":"Card"}]}}`
)

type cardEnv struct {
	env
	widgets *widgets.Service
}

func cardSetup(t *testing.T) cardEnv {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	clock := func() time.Time { return time.Unix(1000, 0) }
	a := auth.New(st.Q, clock)
	w := widgets.New(st.Q, clock)
	box, err := toolbox.Default(toolbox.Deps{Devices: fake.New(), Widgets: w})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle(mcp.Path, mcp.Handler(mcp.Config{Auth: a, Box: box}))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return cardEnv{url: srv.URL + mcp.Path, auth: a, widgets: w}
}

func (e cardEnv) token(t *testing.T, scopes ...string) string {
	t.Helper()
	_, tok, err := e.auth.CreateAPIToken(t.Context(), "c", append([]string{mcp.Scope}, scopes...))
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func (e cardEnv) client(t *testing.T, token string, ui map[string]any) *sdk.ClientSession {
	t.Helper()
	caps := &sdk.ClientCapabilities{}
	if ui != nil {
		caps.AddExtension(mcp.ExtensionUI, ui)
	}
	c := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, &sdk.ClientOptions{Capabilities: caps})
	cs, err := c.Connect(t.Context(), &sdk.StreamableClientTransport{Endpoint: e.url, MaxRetries: -1, DisableStandaloneSSE: true, HTTPClient: &http.Client{Transport: bearer{token, http.DefaultTransport}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

var showsCards = map[string]any{"mimeTypes": []string{mcp.CardMIME}}

func toolNamed(t *testing.T, cs *sdk.ClientSession, name string) *sdk.Tool {
	t.Helper()
	l, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(l.Tools, func(x *sdk.Tool) bool { return x.Name == name })
	if i < 0 {
		return nil
	}
	return l.Tools[i]
}

func preview(t *testing.T, cs *sdk.ClientSession, args string) *sdk.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &sdk.CallToolParams{Name: "widget_preview", Arguments: json.RawMessage(args)})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestCardsFollowTheClient(t *testing.T) {
	e := cardSetup(t)
	tok := e.token(t, "widgets.read", "widgets.write")
	for _, tc := range []struct {
		name string
		ui   map[string]any
		card bool
	}{
		{"shows cards", showsCards, true},
		{"says nothing of cards", nil, false},
		{"another content type", map[string]any{"mimeTypes": []string{"text/uri-list"}}, false},
		{"malformed", map[string]any{"mimeTypes": "text/html;profile=mcp-app"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cs := e.client(t, tok, tc.ui)
			ui, _ := toolNamed(t, cs, "widget_preview").Meta["ui"].(map[string]any)
			if got := ui["resourceUri"] == previewURI; got != tc.card {
				t.Fatalf("tool names its card=%v: %v", got, ui)
			}
			if got := toolNamed(t, cs, "widget_preview").Meta["ui/resourceUri"] == previewURI; got != tc.card {
				t.Fatalf("the key of hosts from before the specification is there=%v", got)
			}
			res := preview(t, cs, draft)
			if res.IsError || !strings.Contains(res.Content[0].(*sdk.TextContent).Text, `"value":"GL-1"`) {
				t.Fatalf("the text is not a full answer: %+v", res.Content)
			}
			if got := res.StructuredContent != nil; got != tc.card {
				t.Fatalf("structured content sent=%v", got)
			}
			if _, got := res.Meta[toolbox.CardImages]; got != tc.card {
				t.Fatalf("private data sent=%v", got)
			}
		})
	}
	if l, _ := e.widgets.List(t.Context(), ""); len(l) != 0 {
		t.Fatal("a preview was stored")
	}
}

func legacy(t *testing.T, e cardEnv, token, body string) string {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, e.url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Mcp-Protocol-Version", "2025-06-18")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatal(resp.StatusCode, err, string(b))
	}
	return string(b)
}

func TestWhatATokenSeesIsNotCachedForOthers(t *testing.T) {
	e := cardSetup(t)
	cs := e.client(t, e.token(t, "widgets.read"), showsCards)
	tools, err := cs.ListTools(t.Context(), nil)
	if err != nil || tools.CacheScope != "private" {
		t.Fatal(tools, err)
	}
	list, err := cs.ListResources(t.Context(), nil)
	if err != nil || list.CacheScope != "private" {
		t.Fatal(list, err)
	}
	page, err := cs.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: previewURI})
	if err != nil || page.CacheScope != "private" {
		t.Fatal(page, err)
	}
}

// ChatGPT hands structuredContent to the model, and some clients drop the text when it is there.
func TestStructuredContentSaysNothingIsSaved(t *testing.T) {
	e := cardSetup(t)
	res := preview(t, e.client(t, e.token(t, "widgets.read"), showsCards), draft)
	data, _ := res.StructuredContent.(map[string]any)
	next, _ := data["next"].(string)
	if data["saved"] != false || !strings.Contains(next, "widgets.write") || !strings.Contains(res.Content[0].(*sdk.TextContent).Text, next) {
		t.Fatalf("%+v", data)
	}
}

func TestClientsThatCannotSayGetBoth(t *testing.T) {
	e := cardSetup(t)
	tok := e.token(t, "widgets.read")
	if got := legacy(t, e, tok, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); !strings.Contains(got, `"resourceUri":"`+previewURI+`"`) {
		t.Fatal(got)
	}
	got := legacy(t, e, tok, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"widget_preview","arguments":`+draft+`}}`)
	if !strings.Contains(got, `"structuredContent"`) || !strings.Contains(got, `"type":"text"`) {
		t.Fatal(got)
	}
}

func TestSupportOf(t *testing.T) {
	with := func(v any) *sdk.ClientCapabilities {
		return &sdk.ClientCapabilities{Extensions: map[string]any{mcp.ExtensionUI: v}}
	}
	for i, tc := range []struct {
		caps *sdk.ClientCapabilities
		want mcp.CardSupport
	}{
		{nil, mcp.CardsUnknown},
		{&sdk.ClientCapabilities{}, mcp.CardsNo},
		{with(nil), mcp.CardsNo},
		{with("yes"), mcp.CardsNo},
		{with(map[string]any{}), mcp.CardsNo},
		{with(map[string]any{"mimeTypes": []any{5, map[string]any{}, "text/html"}}), mcp.CardsNo},
		{with(map[string]any{"mimeTypes": []any{"text/html", mcp.CardMIME}}), mcp.CardsYes},
	} {
		if got := mcp.SupportOf(tc.caps); got != tc.want {
			t.Errorf("%d: %d", i, got)
		}
	}
}

func TestCardResources(t *testing.T) {
	e := cardSetup(t)
	cs := e.client(t, e.token(t, "widgets.read"), showsCards)
	l, err := cs.ListResources(t.Context(), nil)
	if err != nil || len(l.Resources) != 2 {
		t.Fatalf("%+v %v", l, err)
	}
	for _, r := range l.Resources {
		if r.URI != previewURI && r.URI != liveURI || r.MIMEType != mcp.CardMIME {
			t.Fatalf("%+v", r)
		}
	}
	res, err := cs.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: previewURI})
	if err != nil || len(res.Contents) != 1 || res.Contents[0].MIMEType != mcp.CardMIME || !strings.HasPrefix(strings.ToLower(res.Contents[0].Text), "<!doctype html>") {
		t.Fatal(res, err)
	}
	csp, _ := res.Contents[0].Meta["ui"].(map[string]any)["csp"].(map[string]any)
	for _, k := range []string{"connectDomains", "resourceDomains", "frameDomains", "baseUriDomains"} {
		if v, ok := csp[k].([]any); !ok || len(v) != 0 {
			t.Errorf("%s: %v", k, csp[k])
		}
	}
	for _, uri := range []string{"ui://popcan/", "ui://popcan/missing", "ui://popcan/../widget-preview", "ui://popcan/widget-preview?x=1", "ui://popcan/widget-preview/", "ui://other/widget-preview", "file:///etc/passwd"} {
		if res, err := cs.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: uri}); err == nil {
			t.Errorf("%s was served: %+v", uri, res)
		}
	}
}

func TestCardsNeedTheScope(t *testing.T) {
	e := cardSetup(t)
	none := e.client(t, e.token(t, "devices.read"), showsCards)
	if toolNamed(t, none, "widget_preview") != nil {
		t.Fatal("listed without widgets.read")
	}
	if _, err := none.CallTool(t.Context(), &sdk.CallToolParams{Name: "widget_preview", Arguments: json.RawMessage(draft)}); err == nil {
		t.Fatal("callable without widgets.read")
	}
	if _, err := none.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: previewURI}); err == nil {
		t.Fatal("the card was served without widgets.read")
	}

	reader := e.client(t, e.token(t, "widgets.read"), showsCards)
	res := preview(t, reader, draft)
	card, _ := res.StructuredContent.(map[string]any)
	if res.IsError || card["canSave"] != false {
		t.Fatalf("%+v", card)
	}
	if _, err := reader.CallTool(t.Context(), &sdk.CallToolParams{Name: "widget_define", Arguments: json.RawMessage(draft)}); err == nil {
		t.Fatal("the Save button worked for a token without widgets.write")
	}
	if l, _ := e.widgets.List(t.Context(), ""); len(l) != 0 {
		t.Fatal("stored", l)
	}

	writer := e.client(t, e.token(t, "widgets.read", "widgets.write"), showsCards)
	card, _ = preview(t, writer, draft).StructuredContent.(map[string]any)
	saved, err := writer.CallTool(t.Context(), &sdk.CallToolParams{Name: "widget_define", Arguments: map[string]any{"id": card["id"], "definition": card["draft"]}})
	if err != nil || saved.IsError {
		t.Fatalf("%v %+v", err, saved)
	}
	if l, _ := e.widgets.List(t.Context(), ""); len(l) != 1 || l[0].ID != "card" {
		t.Fatal(l)
	}
}

func TestPreviewErrorsCarryNoCard(t *testing.T) {
	e := cardSetup(t)
	cs := e.client(t, e.token(t, "widgets.read"), showsCards)
	for name, tc := range map[string]struct{ args, want string }{
		"oversized": {`{"id":"card","definition":{"title":"T","blocks":[{"type":"text","text":"` + strings.Repeat("x", 200<<10) + `"}]}}`, ""},
		"hostile":   {`{"id":"card","definition":{"title":"T","blocks":[{"type":"html","html":"<script>alert(1)</script>"}]}}`, "blocks.0.type: unknown_type"},
	} {
		res := preview(t, cs, tc.args)
		text := res.Content[0].(*sdk.TextContent).Text
		if !res.IsError || res.StructuredContent != nil || res.Meta[toolbox.CardImages] != nil || !strings.Contains(text, tc.want) || strings.Contains(text, "alert(1)") {
			t.Errorf("%s: %v %.200q", name, res.IsError, text)
		}
	}
}

func TestCardOnlyToolsAreHiddenFromModels(t *testing.T) {
	e := cardSetup(t)
	box, err := toolbox.New(toolbox.Tool{
		Name: "submit", Scope: "widgets.write", Group: toolbox.GroupCard, Schema: json.RawMessage(`{"type":"object"}`),
		Call: func(context.Context, toolbox.Caller, json.RawMessage) (toolbox.Result, error) {
			return toolbox.Result{Text: "ok"}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mcp.Handler(mcp.Config{Auth: e.auth, Box: box}))
	defer srv.Close()
	e.url = srv.URL
	tool := toolNamed(t, e.client(t, e.token(t, "widgets.write"), showsCards), "submit")
	if tool == nil {
		t.Fatal("not listed for a client with cards")
	}
	ui, _ := tool.Meta["ui"].(map[string]any)
	if v, _ := ui["visibility"].([]any); len(v) != 1 || v[0] != "app" {
		t.Fatal(tool.Meta)
	}
	if toolNamed(t, e.client(t, e.token(t, "widgets.write"), nil), "submit") != nil {
		t.Fatal("listed for a client that cannot show cards")
	}
	if toolNamed(t, e.client(t, e.token(t, "widgets.read"), showsCards), "submit") != nil {
		t.Fatal("listed without its scope")
	}
	if _, err := e.client(t, e.token(t, "widgets.read"), showsCards).CallTool(t.Context(), &sdk.CallToolParams{Name: "submit"}); err == nil {
		t.Fatal("visibility stood in for the scope")
	}
}

func TestABriefCardKeepsItsDataFromTheModel(t *testing.T) {
	e := cardSetup(t)
	box, err := toolbox.New(toolbox.Tool{
		Name: "show", Schema: json.RawMessage(`{"type":"object"}`), Card: &toolbox.CardSpec{Name: "skill-diff"},
		Call: func(context.Context, toolbox.Caller, json.RawMessage) (toolbox.Result, error) {
			return toolbox.Result{Text: "ok", Card: &toolbox.Card{Name: "skill-diff", Data: json.RawMessage(`{"a":"long"}`), Brief: json.RawMessage(`{"a":"short"}`)}}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mcp.Handler(mcp.Config{Auth: e.auth, Box: box}))
	defer srv.Close()
	e.url = srv.URL
	call := func(ui map[string]any) string {
		res, err := e.client(t, e.token(t), ui).CallTool(t.Context(), &sdk.CallToolParams{Name: "show"})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal([]any{res.StructuredContent, res.Meta[toolbox.CardData]})
		return string(b)
	}
	if got := call(showsCards); got != `[{"a":"short"},{"a":"long"}]` {
		t.Fatal(got)
	}
	if got := call(nil); got != `[null,null]` {
		t.Fatal(got)
	}
}

func TestALiveWidgetIsForDevTokensAndPressedOnlyByTheOwner(t *testing.T) {
	e := cardSetup(t)
	if _, err := e.widgets.Define(t.Context(), "skill:shop", "orders", widgets.Definition{Title: "Orders", Blocks: widgetdef.Blocks{&widgetdef.Text{Text: "Two open"}}}); err != nil {
		t.Fatal(err)
	}
	dev := e.client(t, e.token(t, "widgets.read", "widgets.write"), showsCards)
	show, tap := toolNamed(t, dev, toolbox.WidgetShow), toolNamed(t, dev, "widget_tap")
	if show == nil || tap == nil {
		t.Fatal("not listed")
	}
	if ui, _ := show.Meta["ui"].(map[string]any); ui["resourceUri"] != liveURI {
		t.Fatalf("%+v", show.Meta)
	}
	if ui, _ := tap.Meta["ui"].(map[string]any); !slices.Equal(ui["visibility"].([]any), []any{"app"}) {
		t.Fatalf("%+v", tap)
	}
	res, err := dev.CallTool(t.Context(), &sdk.CallToolParams{Name: toolbox.WidgetShow, Arguments: map[string]any{"id": "orders"}})
	if err != nil || res.IsError {
		t.Fatalf("%v %+v", err, res)
	}
	card, _ := res.StructuredContent.(map[string]any)
	if card["id"] != "orders" || card["canPress"] != false || !strings.Contains(res.Content[0].(*sdk.TextContent).Text, "Two open") {
		t.Fatalf("%+v", card)
	}
	page, err := dev.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: liveURI})
	if err != nil || len(page.Contents) != 1 || page.Contents[0].MIMEType != mcp.CardMIME {
		t.Fatal(page, err)
	}
	pressed, err := dev.CallTool(t.Context(), &sdk.CallToolParams{Name: "widget_tap", Arguments: map[string]any{"id": "orders", "action": "abcdefghijklmnop", "version": 1, "key": "0123456789abcdef"}})
	if err != nil || !pressed.IsError || pressed.Content[0].(*sdk.TextContent).Text != toolbox.ErrOwnerPresses.Error() {
		t.Fatalf("a token pressed: %v %+v", err, pressed)
	}

	_, token, _, err := e.auth.CreateOwnerToken(t.Context(), "Lite", []string{mcp.Scope, "widgets.read", "widgets.write"}, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	lite := e.client(t, token, showsCards)
	if toolNamed(t, lite, toolbox.WidgetShow) != nil || toolNamed(t, lite, "widget_tap") != nil {
		t.Fatal("a lite token is offered a live widget")
	}
	if _, err := lite.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: liveURI}); err == nil {
		t.Fatal("a lite token read the widget card")
	}
	if res, err := lite.CallTool(t.Context(), &sdk.CallToolParams{Name: toolbox.WidgetShow, Arguments: map[string]any{"id": "orders"}}); err == nil && !res.IsError {
		t.Fatalf("a lite token was shown a widget: %+v", res)
	}
}
