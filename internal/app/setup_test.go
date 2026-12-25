package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestTheFirstSetupIsKeptOnTheServer(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	srv := httptest.NewServer(a.Handler())
	defer srv.Close()
	bearer := ""
	do := func(method, path, body string) (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, srv.URL+"/api/v1/"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Popcan", "1")
		if bearer != "" {
			req.AddCookie(&http.Cookie{Name: "popcan_session", Value: bearer})
		}
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	tok, err := a.Auth.NewSetupToken(ctx, auth.PurposeSetup, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if c, b := do(http.MethodPost, "session/setup/check", `{"token":"`+tok+`","purpose":"setup"}`); c != 200 || !strings.Contains(b, `"server":{`) || !strings.Contains(b, `"cores":`) {
		t.Fatal(c, b)
	}
	if c, b := do(http.MethodPost, "session/setup/check", `{"token":"pcu_guess","purpose":"setup"}`); c != 400 || strings.Contains(b, "cores") {
		t.Fatal(c, b)
	}
	if bearer, err = a.Auth.Setup(ctx, tok, "Me", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	if c, b := do(http.MethodPut, "setup/steps/agent", `{"answer":"openai"}`); c != 200 || !strings.Contains(b, `"agentReady":false`) {
		t.Fatal(c, b)
	}
	conn, err := a.Agents.Agent.Connect(ctx, agent.NewConnection{Name: "Main", Provider: agent.ProviderOpenAI, Model: "gpt-9", APIKey: "sample-key"})
	if err != nil {
		t.Fatal(err)
	}
	if c, b := do(http.MethodPost, "agreements", `{"consents":[{"id":"apps","version":1}]}`); c != 200 {
		t.Fatal(c, b)
	}
	if c, b := do(http.MethodGet, "setup", ""); c != 200 || !strings.Contains(b, `"agentReady":true`) || !strings.Contains(b, `{"step":"agent","done":true`) || !strings.Contains(b, `"finished":false`) {
		t.Fatal(c, b)
	}
	for ok, ready := range map[int64]string{0: "false", 1: "true"} {
		if err := a.Store.Q.SetAgentConnectionTest(ctx, db.SetAgentConnectionTestParams{TestedAt: time.Now().Unix(), TestOk: ok, ID: conn.ID}); err != nil {
			t.Fatal(err)
		}
		if c, b := do(http.MethodGet, "setup", ""); c != 200 || !strings.Contains(b, `"agentReady":`+ready) {
			t.Fatal("after a try:", ok, c, b)
		}
	}
}
