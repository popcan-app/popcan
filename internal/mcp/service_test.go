package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/mcp"
	"github.com/popcan-app/popcan/internal/toolbox"
)

type opened struct{ calls *int }

func (opened) About() (title, text string) { return "Library", "Books of the city" }
func (opened) ID() string                  { return "svk_1" }
func (opened) Label() string               { return "Library (Claude)" }

func (opened) Tools() []toolbox.Tool {
	return []toolbox.Tool{{Name: "search", Description: "Search", Schema: json.RawMessage(`{"type":"object"}`)}}
}

func (o opened) Call(context.Context, string, json.RawMessage) (toolbox.Result, bool) {
	*o.calls++
	return toolbox.Result{Text: "no such book"}, true
}

func TestAServiceAnswersItsKeyOnly(t *testing.T) {
	t.Parallel()
	calls, on := 0, true
	var used []string
	mux := http.NewServeMux()
	mux.Handle(mcp.ServicePath, mcp.ServiceHandler(mcp.ServiceConfig{
		Enabled: func(context.Context) bool { return on },
		OnCall:  func(_ context.Context, id, label string) { used = append(used, id+" "+label) },
		Open: func(_ context.Context, service, key string) (mcp.Opened, error) {
			if service != "library" || key != "pck_right" {
				return nil, errors.New("the reason stays inside")
			}
			return opened{&calls}, nil
		},
	}))
	post := func(path, auth, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("Cookie", "popcan_session=pck_right")
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	const call = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search","arguments":{}}}`
	for _, c := range [][2]string{{"/mcp/library", ""}, {"/mcp/library", "pck_right"}, {"/mcp/library", "Bearer pck_wrong"}, {"/mcp/garden", "Bearer pck_right"}} {
		if w := post(c[0], c[1], call); w.Code != http.StatusUnauthorized || w.Header().Get("WWW-Authenticate") == "" || strings.Contains(w.Body.String(), "reason") {
			t.Errorf("%v: %d %s", c, w.Code, w.Body)
		}
	}
	if w := post("/mcp/library", "Bearer pck_right", call); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"isError":true`) || calls != 1 || len(used) != 1 || used[0] != "svk_1 Library (Claude)" {
		t.Fatalf("%d %s %d %v", w.Code, w.Body, calls, used)
	}
	big := strings.Replace(call, "{}", `{"q":"`+strings.Repeat("x", mcp.MaxServiceBody)+`"}`, 1)
	if w := post("/mcp/library", "Bearer pck_right", big); w.Code < 400 || calls != 1 {
		t.Fatalf("%d, %d calls", w.Code, calls)
	}
	on = false
	if w := post("/mcp/library", "Bearer pck_right", call); w.Code != http.StatusNotFound {
		t.Fatal(w.Code)
	}
}
