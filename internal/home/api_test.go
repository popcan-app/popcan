package home_test

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/home"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

type fixed home.ServerStats

func (f fixed) Server(context.Context) home.ServerStats { return home.ServerStats(f) }

func TestServerAPI(t *testing.T) {
	e := apitest.New(t)
	svc := home.New(e.Store, nil)
	svc.SetServer(fixed{Available: true, CPU: []float64{12, 30}, CPUNow: 30, MemoryUsed: 1, MemoryTotal: 2, DiskUsed: 3, DiskTotal: 4, UptimeSec: 86400})
	home.Register(e.API, svc)
	e.Start()
	if c, _ := e.Do(http.MethodGet, "/api/v1/home/server", ""); c != http.StatusUnauthorized {
		t.Fatalf("stranger got %d", c)
	}
	e.Owner()
	c, b := e.Do(http.MethodGet, "/api/v1/home/server", "")
	if c != http.StatusOK || !strings.Contains(b, `"cpuNow":30`) || !strings.Contains(b, `"uptimeSec":86400`) {
		t.Fatal(c, b)
	}
}

func TestTheOverviewDoesNotGiveAwayAHiddenValue(t *testing.T) {
	code := regexp.MustCompile(`\b[0-9]{8}\b`)
	read := func(title string) (token, owner string) {
		t.Helper()
		e := apitest.New(t)
		svc := home.New(e.Store, nil)
		svc.Add(home.SourceFunc{ID: "agents", Fn: func(context.Context) ([]home.HomeWidget, error) {
			def := &widgetdef.WidgetDefinition{Version: widgetdef.Version, ID: "docs", Title: title, Face: &widgetdef.Face{
				Title: title, Buttons: []widgetdef.FaceButton{{Label: "Sort", Action: "docs#sort"}, {Label: "Inbox", Action: "open:/inbox"}},
			}, Blocks: widgetdef.Blocks{}}
			return []home.HomeWidget{{ID: "docs", Title: title, Definition: def}}, nil
		}})
		home.Register(e.API, svc)
		e.API.Hide(func(b []byte) []byte { return code.ReplaceAll(b, []byte("[secret]")) })
		e.Start()
		e.Owner()
		_, owner = e.Do(http.MethodGet, "/api/v1/home/widgets", "")
		_, tok, _, err := e.Auth.CreateOwnerToken(t.Context(), "agent", []string{"widgets.read", "device.read"}, time.Hour, auth.ModeDev)
		if err != nil {
			t.Fatal(err)
		}
		e.Token = tok
		_, token = e.Do(http.MethodGet, "/api/v1/home/widgets", "")
		return token, owner
	}
	a, ownA := read("Code 48213977")
	b, ownB := read("Code 10293847")
	if !strings.Contains(a, "[secret]") || !strings.Contains(a, `"face.buttons.1":"hidden2"`) || a != b {
		t.Errorf("two hidden values can be told apart:\n%s\n%s", a, b)
	}
	if ownA == ownB || strings.Contains(ownA, "hidden") && strings.Contains(ownA, "hidden1") {
		t.Errorf("the owner's ids are gone: %s", ownA)
	}
}

func TestOnlyTheOwnersSessionGetsTheWidgetsThePanelFills(t *testing.T) {
	e := apitest.New(t)
	svc := home.New(e.Store, nil)
	svc.AddBuiltin(home.PanelSource())
	svc.AddBuiltin(home.WalletSource(func(context.Context) int { return 1 }))
	svc.Add(home.SourceFunc{ID: "agents", Fn: func(context.Context) ([]home.HomeWidget, error) {
		return []home.HomeWidget{{ID: "x", Title: "X", Body: home.HomeWidgetBody{Kind: home.KindPanel}}}, nil
	}})
	home.Register(e.API, svc)
	e.Start()
	e.Owner()
	if c, b := e.Do(http.MethodGet, "/api/v1/home/widgets", ""); c != http.StatusOK || !strings.Contains(b, `"panel:today"`) || !strings.Contains(b, `"panel:server"`) || strings.Count(b, `"kind":"panel"`) != 2 {
		t.Fatal(c, b)
	}
	if err := svc.SetLayout(t.Context(), []home.HomeLayoutEntry{{ID: "panel:server", Hidden: true}}); err != nil {
		t.Fatal(err)
	}
	_, tok, _, err := e.Auth.CreateOwnerToken(t.Context(), "agent", []string{"widgets.read"}, time.Hour, auth.ModeDev)
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	if c, b := e.Do(http.MethodGet, "/api/v1/home/widgets", ""); c != http.StatusOK || strings.Contains(b, "panel") || !strings.Contains(b, `"wallet:needs"`) || !strings.Contains(b, `"agents:x"`) {
		t.Fatal(c, b)
	}
}
