package skills_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
)

func saveBody(files map[string]string) string {
	list := []map[string]string{}
	for p, c := range files {
		list = append(list, map[string]string{"path": p, "content": c})
	}
	b, _ := json.Marshal(map[string]any{"files": list})
	return string(b)
}

func TestAPIProblemsArtifactsReview(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	svc := skills.New(skills.MemoryRepo(clock), e.Store.Q, runnertest.New(t), skills.Deps{Devices: fake.New()}, clock)
	skills.Register(e.API, svc)
	e.Start()
	ownerTok := e.Owner()

	c, b := e.Do(http.MethodPost, "/api/v1/skills/demo/check", saveBody(map[string]string{"index.ts": "export const o = { a: 1, a: 2 }"}))
	var check skills.CheckOut
	if err := json.Unmarshal([]byte(b), &check); c != 200 || err != nil || len(check.Problems) != 1 || check.Problems[0].Severity != "warning" || check.Problems[0].Column != 26 {
		t.Fatal(c, b)
	}
	c, b = e.Do(http.MethodPut, "/api/v1/skills/demo", saveBody(map[string]string{"index.ts": "export const a = 1\nexport const =\n"}))
	var perr struct {
		Detail   string               `json:"detail"`
		Problems []skills.CodeProblem `json:"problems"`
	}
	if err := json.Unmarshal([]byte(b), &perr); c != 422 || err != nil || !strings.Contains(perr.Detail, "index.ts") || len(perr.Problems) != 1 || perr.Problems[0].Line != 2 || perr.Problems[0].Column != 14 {
		t.Fatal(c, b)
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/skills/demo/check", saveBody(map[string]string{"main.ts": "1"})); c != 422 || !strings.Contains(b, `"problems":[{`) {
		t.Fatal(c, b)
	}

	if c, b := e.Do(http.MethodPut, "/api/v1/skills/demo", saveBody(map[string]string{"index.ts": artifactSkill})); c != 200 {
		t.Fatal(c, b)
	}
	shown := func() string {
		rv, err := svc.Review(t.Context(), "demo")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(rv.Shown)
		return string(b)
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/skills/demo/reject", shown()); c != 409 {
		t.Fatalf("rejected without an approved version: %d %s", c, b)
	}
	if _, err := svc.Call(t.Context(), skills.Caller{Kind: "owner"}, "demo#keep", nil, skills.Hooks{RunID: "run_1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Call(t.Context(), skills.Caller{Kind: "owner"}, "demo#shot", nil, skills.Hooks{RunID: "run_1"}); err != nil {
		t.Fatal(err)
	}
	c, b = e.Do(http.MethodGet, "/api/v1/skills/demo/artifacts", "")
	var arts []skills.SkillArtifact
	if err := json.Unmarshal([]byte(b), &arts); c != 200 || err != nil || len(arts) != 3 || arts[2].ID != "state" || arts[2].RunID != "run_1" || arts[2].Description != `{"n":1}` {
		t.Fatal(c, b)
	}
	if c, b := e.Do(http.MethodGet, "/api/v1/skills/demo/artifacts/state", ""); c != 200 || b != `{"n":1}` {
		t.Fatal(c, b)
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, e.Server.URL+"/api/v1/skills/demo/artifacts/screen", nil)
	req.Header.Set("Authorization", "Bearer "+ownerTok)
	res, err := e.Server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	png, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "image/png" || res.Header.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(string(png), "\x89PNG") {
		t.Fatal(res.StatusCode, res.Header)
	}
	for _, path := range []string{"/api/v1/skills/demo/artifacts/..%2Fx", "/api/v1/skills/demo/artifacts/Nope", "/api/v1/skills/demo/artifacts/nope", "/api/v1/skills/nope/artifacts"} {
		if c, _ := e.Do(http.MethodGet, path, ""); c != 404 && c != 422 {
			t.Errorf("%s: %d", path, c)
		}
	}
	c, b = e.Do(http.MethodGet, "/api/v1/skills/demo/review", "")
	var rv skills.SkillReview
	if err := json.Unmarshal([]byte(b), &rv); c != 200 || err != nil || rv.Reject != nil || len(rv.Files) != 1 || rv.Files[0].Before != "" || len(rv.Needs.Added) != 2 {
		t.Fatal(c, b)
	}

	_, stranger, err := e.Auth.CreateAPIToken(t.Context(), "agent", []string{"skills.*"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = stranger
	if c, _ := e.Do(http.MethodGet, "/api/v1/skills/demo/review", ""); c != 200 {
		t.Fatalf("a skills.read token could not read the review: %d", c)
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/skills/demo/artifacts/state", ""); c != 403 {
		t.Fatalf("a token deleted an artifact: %d", c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/skills/demo/reject", shown()); c != 403 {
		t.Fatalf("a token rejected a change: %d", c)
	}
	_, reader, err := e.Auth.CreateAPIToken(t.Context(), "reader", []string{"devices.read"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = reader
	for _, path := range []string{"/api/v1/skills/demo/artifacts", "/api/v1/skills/demo/artifacts/state", "/api/v1/skills/demo/review"} {
		if c, _ := e.Do(http.MethodGet, path, ""); c != 403 {
			t.Errorf("%s without skills.read: %d", path, c)
		}
	}

	e.Token = ownerTok
	if c, b := e.Do(http.MethodPost, "/api/v1/skills/demo/approve-anyway", approveBody(rv, namesOf(rv)...)); c != 200 {
		t.Fatal(c, b)
	}
	stale := map[string]string{"approve": approveBody(rv, namesOf(rv)...), "reject": shown()}
	if c, b := e.Do(http.MethodPut, "/api/v1/skills/demo", saveBody(map[string]string{"index.ts": artifactSkill + "export const z = 1\n"})); c != 200 {
		t.Fatal(c, b)
	}
	for _, op := range []string{"approve", "reject"} {
		if c, b := e.Do(http.MethodPost, "/api/v1/skills/demo/"+op, stale[op]); c != 409 || !strings.Contains(b, "changed since") {
			t.Fatalf("%s of a version the owner did not see: %d %s", op, c, b)
		}
		if c, b := e.Do(http.MethodPost, "/api/v1/skills/demo/"+op, ""); c == 200 {
			t.Fatalf("%s without a version: %d %s", op, c, b)
		}
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/skills/demo/reject", shown()); c != 200 || !strings.Contains(b, `"approved"`) || strings.Contains(b, `"pending"`) {
		t.Fatal(c, b)
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/skills/demo/artifacts/state", ""); c != 204 && c != 200 {
		t.Fatalf("owner could not delete an artifact: %d", c)
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/skills/demo/artifacts/state", ""); c != 404 {
		t.Fatalf("deleted twice: %d", c)
	}
}
