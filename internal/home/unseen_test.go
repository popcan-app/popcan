package home_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/home"
)

func TestAProgramLeavesTheWidgetsItCannotSeeAsTheyAre(t *testing.T) {
	e := apitest.New(t)
	svc := home.New(e.Store, nil)
	svc.AddBuiltin(home.PanelSource())
	svc.Add(home.SourceFunc{ID: "agents", Fn: func(context.Context) ([]home.HomeWidget, error) {
		return []home.HomeWidget{{ID: "a", Title: "A"}, {ID: "b", Title: "B"}, {ID: "c", Title: "C"}}, nil
	}})
	home.Register(e.API, svc)
	e.Start()
	e.Owner()
	owner := e.Token
	_, tok, _, err := e.Auth.CreateOwnerToken(t.Context(), "agent", []string{"widgets.read", "widgets.write"}, time.Hour, auth.ModeDev)
	if err != nil {
		t.Fatal(err)
	}
	look := func() string {
		t.Helper()
		w, err := svc.Widgets(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, x := range append(w.Items, w.Hidden...) {
			s := x.ID + " " + x.Size
			if x.Hidden {
				s += " hidden"
			}
			out = append(out, s)
		}
		return strings.Join(out, ", ")
	}
	const agents = `{"widgets":[{"id":"agents:c","size":"s"},{"id":"agents:b","size":"s"},{"id":"agents:a","size":"s"}]}`
	do := func(token, method, body string) {
		t.Helper()
		e.Token = token
		if c, b := e.Do(method, "/api/v1/home/layout", body); c >= 300 {
			t.Fatal(c, b)
		}
	}

	before := look()
	do(tok, http.MethodDelete, "")
	if got := look(); got != before {
		t.Errorf("a reset without a layout moved the widgets: %s, before %s", got, before)
	}
	do(tok, http.MethodPut, agents)
	if got, want := look(), "agents:c s, agents:b s, agents:a s, panel:server m, panel:today m"; got != want {
		t.Errorf("without a layout before: %s", got)
	}
	do(owner, http.MethodPut, `{"widgets":[{"id":"panel:today","size":"l"},{"id":"agents:a"},{"id":"panel:server","size":"s","hidden":true},{"id":"agents:b"}]}`)
	do(tok, http.MethodPut, strings.Replace(agents, `[`, `[{"id":"panel:server","size":"w"},`, 1))
	if got, want := look(), "panel:today l, agents:c s, agents:b s, agents:a s, panel:server s hidden"; got != want {
		t.Errorf("after a program's layout: %s", got)
	}
	do(tok, http.MethodDelete, "")
	if got := look(); !strings.HasPrefix(got, "panel:today l, ") || !strings.HasSuffix(got, ", panel:server s hidden") {
		t.Errorf("after a program's reset: %s", got)
	}
	do(owner, http.MethodPut, agents)
	if got, want := look(), "agents:c s, agents:b s, agents:a s, panel:server m, panel:today m"; got != want {
		t.Errorf("after the owner's layout: %s", got)
	}
	do(owner, http.MethodDelete, "")
	if got := look(); !strings.HasPrefix(got, "agents:a") {
		t.Errorf("after the owner's reset: %s", got)
	}
}
