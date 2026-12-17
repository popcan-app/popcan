package slotsapi_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/api/slotsapi"
	"github.com/popcan-app/popcan/internal/slots"
)

type ops struct{ n int }

func (o *ops) CreateDisplay(context.Context, slots.Shape) (int, error) { o.n++; return o.n, nil }
func (o *ops) RemoveDisplay(context.Context, int) error                { return nil }

func TestSlotsAPI(t *testing.T) {
	e := apitest.New(t)
	m := slots.NewManager(&ops{}, time.Now)
	m.SetBudget(slots.DefaultProfile(0, 0))
	slotsapi.Register(e.API, m)
	e.Start()
	e.Owner()
	h, err := m.Acquire(context.Background(), slots.Request{Holder: slots.Holder{Kind: slots.KindRun, ID: "r", Name: "Daily promos"}, Surface: slots.SurfaceAny})
	if err != nil {
		t.Fatal(err)
	}
	c, b := e.Do(http.MethodGet, "/api/v1/slots", "")
	if c != 200 || !strings.Contains(b, "Daily promos") {
		t.Fatalf("%d %s", c, b)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/slots/1/stop", ""); c != 204 {
		t.Fatalf("stop: %d", c)
	}
	if h.Check() == nil {
		t.Fatal("not revoked")
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/slots/7/pause", ""); c != 404 {
		t.Fatalf("empty display: %d", c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/slots/1/explode", ""); c != 422 {
		t.Fatalf("bad action: %d", c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/slots/presence", ""); c != 204 {
		t.Fatalf("presence: %d", c)
	}
}
