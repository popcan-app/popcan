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
	t.Parallel()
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
	t.Parallel()
	for need, scope := range map[string]string{"devices": "devices.read", "apps:com.a.b": "devices.control", "net": "net.fetch", "kv": "data.write", "image": "", "wallet": "wallet.write", "wallet.read": "wallet.read", "made-up": "never"} {
		if skills.NeedScope(need) != scope {
			t.Errorf("%s", need)
		}
	}
}

func TestAPIEditing(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	svc := skills.New(skills.MemoryRepo(clock), e.Store.Q, runnertest.New(t), skills.Deps{Devices: fake.New()}, clock)
	skills.Register(e.API, svc)
	e.Start()
	ownerTok := e.Owner()
	body, _ := json.Marshal(map[string]any{"files": []map[string]string{{"path": "index.ts", "content": v1}}})
	if c, b := e.Do(http.MethodPut, "/api/v1/skills/demo", string(body)); c != 200 || !strings.Contains(b, `"kind":"workflow"`) || strings.Contains(b, `"editing"`) {
		t.Fatal(c, b)
	}
	if err := svc.Hold(t.Context(), skills.Caller{Kind: "token", ID: "tok_9"}, "Claude", "demo"); err != nil {
		t.Fatal(err)
	}
	if c, b := e.Do(http.MethodGet, "/api/v1/skills", ""); c != 200 || !strings.Contains(b, `"by":"Claude"`) {
		t.Fatal("the list says who edits", c, b)
	}
	if c, b := e.Do(http.MethodPut, "/api/v1/skills/demo", string(body)); c != 409 || !strings.Contains(b, `"editing"`) || !strings.Contains(b, "Claude") {
		t.Fatal("a save does not write over another editor", c, b)
	}
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "agent", []string{"skills.*"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		if c, _ := e.Do(method, "/api/v1/skills/demo/editing", ""); c != 403 {
			t.Fatalf("a token took the editing over with %s: %d", method, c)
		}
	}
	e.Token = ownerTok
	if c, b := e.Do(http.MethodPost, "/api/v1/skills/demo/editing", ""); c != 200 || !strings.Contains(b, `"actor":"owner"`) {
		t.Fatal(c, b)
	}
	if c, b := e.Do(http.MethodPut, "/api/v1/skills/demo", string(body)); c != 200 {
		t.Fatal(c, b)
	}
	if c, b := e.Do(http.MethodDelete, "/api/v1/skills/demo/editing", ""); c != 200 || strings.Contains(b, `"editing"`) {
		t.Fatal(c, b)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/skills/nope/editing", ""); c != 404 {
		t.Fatal("no lease on a skill that is not there")
	}
}

func TestChoosingAVariantNamesTheOneShown(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	svc := skills.New(skills.MemoryRepo(clock), e.Store.Q, runnertest.New(t), skills.Deps{Devices: fake.New()}, clock)
	skills.Register(e.API, svc)
	e.Start()
	e.Owner()
	ring := variant("Ring", `<Figure kind="ring" label="Cups" value={n} max={8} />`)
	bars := variant("Bars", `<Figure kind="bars" label="Cups" values={[1, n]} />`)
	first, err := svc.ProposeVariants(t.Context(), agent, "cups", []skills.VariantInput{ring, bars}, cupsFixture)
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.ProposeVariants(t.Context(), agent, "cups", []skills.VariantInput{bars, ring}, cupsFixture)
	if err != nil {
		t.Fatal(err)
	}
	actor := skills.ActorOf(agent)
	c, b := e.Do(http.MethodGet, "/api/v1/skills/cups/variants", "")
	if c != 200 || !strings.Contains(b, second.Variants[1].Commit) {
		t.Fatal(c, b)
	}
	choose := func(commit string) (int, string) {
		return e.Do(http.MethodPost, "/api/v1/skills/cups/variants/choose", `{"actor":"`+actor+`","n":2,"commit":"`+commit+`"}`)
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/skills/cups/variants/choose", `{"actor":"`+actor+`","n":2}`); c != 422 {
		t.Fatalf("a choice without the variant shown: %d %s", c, b)
	}
	if c, b := choose(first.Variants[1].Commit); c != 409 || !strings.Contains(b, "proposed other variants") {
		t.Fatalf("a stale card chose: %d %s", c, b)
	}
	if c, b := choose(second.Variants[1].Commit); c != 200 {
		t.Fatal(c, b)
	}
}
