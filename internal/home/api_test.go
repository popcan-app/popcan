package home_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/home"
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
