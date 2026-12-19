//go:build it

package docker

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner"
	"github.com/popcan-app/popcan/internal/scripthost/scripthosttest"
)

func itRunners(t *testing.T, owner string) *Runners {
	t.Helper()
	image := os.Getenv("POPCAN_IT_AGENTS_IMAGE")
	if image == "" {
		t.Skip("POPCAN_IT_AGENTS_IMAGE is not set (build images/agents/Dockerfile of popcan-app/agents first)")
	}
	return NewRunners(owner, func(context.Context) Config {
		return Config{Socket: os.Getenv("POPCAN_IT_DOCKER_SOCKET"), Image: image}
	})
}

func runnerContainers(t *testing.T, r *Runners) []string {
	t.Helper()
	_, e := r.p.config(t.Context())
	var found []struct {
		ID string `json:"Id"`
	}
	if err := e.do(t.Context(), http.MethodGet, "/containers/json", mergeQ(filters(map[string][]string{"label": {labelRunner + "=" + r.owner}}), url.Values{"all": {"1"}}), nil, &found); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range found {
		out = append(out, c.ID)
	}
	return out
}

func TestITRunnersConformance(t *testing.T) {
	r := itRunners(t, "it")
	p := runner.NewPool(r, runner.Options{Wait: time.Minute})
	defer p.Close()
	scripthosttest.Run(t, func(*testing.T) scripthost.Engine { return runner.New(p) })
}

func TestITRunnerContainment(t *testing.T) {
	r := itRunners(t, "it")
	p := runner.NewPool(r, runner.Options{Wait: time.Minute, Zone: "Europe/Vilnius"})
	defer p.Close()
	h := runner.New(p)
	call := func(body string) (string, error) {
		src := scripthost.Files{"index.ts": `import { fn } from "popcan"; export const run = fn({}, async () => {` + body + `})`}
		out, err := h.Call(t.Context(), src, "index.ts", "run", json.RawMessage("{}"), false, scripthost.Env{Limits: scripthost.Limits{Timeout: 20 * time.Second}})
		return string(out), err
	}
	if out, err := call(`return new Date(2026, 6, 1).getTimezoneOffset()`); err != nil || out != "-180" {
		t.Errorf("the server's time zone: %s %v", out, err)
	}
	if _, err := call(`const a = []; for (;;) a.push(new Uint8Array(1 << 20).fill(1))`); !errors.Is(err, scripthost.ErrTooLarge) {
		t.Errorf("memory: %v", err)
	}
	if out, err := call(`return 1`); err != nil || out != "1" {
		t.Errorf("after a script ran out of memory: %s %v", out, err)
	}
	ids := runnerContainers(t, r)
	if len(ids) != 1 {
		t.Fatalf("%d containers", len(ids))
	}
	_, e := r.p.config(t.Context())
	var ci struct {
		Config struct {
			User string `json:"User"`
		} `json:"Config"`
		HostConfig hostConfig `json:"HostConfig"`
		Mounts     []any      `json:"Mounts"`
	}
	if err := e.do(t.Context(), http.MethodGet, "/containers/"+ids[0]+"/json", nil, nil, &ci); err != nil {
		t.Fatal(err)
	}
	if hc := ci.HostConfig; hc.NetworkMode != "none" || !hc.ReadonlyRootfs || len(ci.Mounts) != 0 || hc.PidsLimit != runnerPids || hc.Memory < runnerMemoryFloor || hc.Memory > runnerMemoryCeil || !strings.HasPrefix(ci.Config.User, "65532") {
		t.Errorf("%+v %+v", ci.Config, hc)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if ids := runnerContainers(t, r); len(ids) != 0 {
		t.Errorf("the container stays after its end: %v", ids)
	}
}

func TestITRunnerSweep(t *testing.T) {
	old, r, other := itRunners(t, "it-sweep"), itRunners(t, "it-sweep"), itRunners(t, "it-other")
	conn, err := old.Dial(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	theirs, err := other.Dial(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer theirs.Close()
	if len(runnerContainers(t, r)) != 1 {
		t.Fatal("no container")
	}
	if err := r.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if ids := runnerContainers(t, r); len(ids) != 0 {
		t.Fatalf("the leftover stays: %v", ids)
	}
	if ids := runnerContainers(t, other); len(ids) != 1 {
		t.Fatalf("another server's container was swept: %v", ids)
	}
}
