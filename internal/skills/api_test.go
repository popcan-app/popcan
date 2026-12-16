package skills_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
)

func TestAPI(t *testing.T) {
	e := apitest.New(t)
	svc := skills.New(skills.MemoryRepo(clock), e.Store.Q, runnertest.New(t), skills.Deps{Devices: fake.New()}, clock)
	skills.Register(e.API, svc)
	e.Start()
	ownerTok := e.Owner()
	body, _ := json.Marshal(map[string]any{"files": []map[string]string{{"path": "index.ts", "content": v1}}, "message": "first"})
	if c, b := e.Do(http.MethodPut, "/api/v1/skills/demo", string(body)); c != 200 || !strings.Contains(b, `"pending"`) {
		t.Fatal(c, b)
	}
	if c, b := e.Do(http.MethodPut, "/api/v1/skills/bad", `{"files":[{"path":"index.ts","content":"export const ="}]}`); c != 422 || !strings.Contains(b, "index.ts") {
		t.Fatal(c, b)
	}
	if c, _ := e.Do(http.MethodGet, "/api/v1/skills/demo/files", ""); c != 200 {
		t.Fatal(c)
	}
	if c, b := e.Do(http.MethodGet, "/api/v1/skills/types", ""); c != 200 || !strings.Contains(b, "declare module") {
		t.Fatal(c)
	}
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "agent", []string{"skills.*"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	first, err := svc.Review(t.Context(), "demo")
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/skills/demo/approve", approveBody(first, "hello")); c != 403 {
		t.Fatalf("a token approved a function: %d", c)
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/skills/demo", ""); c != 403 {
		t.Fatalf("a token deleted a skill: %d", c)
	}
	if c, b := e.Do(http.MethodPut, "/api/v1/skills/demo", string(body)); c != 200 {
		t.Fatal(c, b)
	}
	e.Token = ownerTok
	if c, b := e.Do(http.MethodPost, "/api/v1/skills/demo/approve", `{"functions":["hello"]}`); c != 422 {
		t.Fatalf("approved without naming a version: %d %s", c, b)
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/skills/demo/approve", approveBody(first, "hello")); c != 422 || !strings.Contains(b, `sneaky calls kv.set, which needs \"kv\"`) {
		t.Fatalf("approved with lint errors: %d %s", c, b)
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/skills/demo/approve-anyway", approveBody(first, "hello")); c != 200 || !strings.Contains(b, `"approved"`) {
		t.Fatal(c, b)
	}
	c, b := e.Do(http.MethodGet, "/api/v1/skills/demo/history", "")
	var hist []skills.Commit
	_ = json.Unmarshal([]byte(b), &hist)
	if c != 200 || len(hist) != 1 {
		t.Fatal(c, b)
	}
	if c, _ := e.Do(http.MethodGet, "/api/v1/skills/demo/diff?rev="+hist[0].Hash, ""); c != 200 {
		t.Fatal(c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/skills/demo/revert", `{"rev":"`+hist[0].Hash+`"}`); c != 200 {
		t.Fatal(c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/skills/demo/test", ""); c != 200 {
		t.Fatal(c)
	}
	if c, _ := e.Do(http.MethodGet, "/api/v1/skills/nope", ""); c != 404 {
		t.Fatal(c)
	}
}

func TestNeedScope(t *testing.T) {
	for need, scope := range map[string]string{"devices": "devices.read", "apps:com.a.b": "devices.control", "net": "net.fetch", "kv": "data.write", "image": "", "wallet": "wallet.write", "wallet.read": "wallet.read", "made-up": "never"} {
		if skills.NeedScope(need) != scope {
			t.Errorf("%s", need)
		}
	}
}
