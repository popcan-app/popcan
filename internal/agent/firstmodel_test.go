package agent_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
)

type listing struct {
	model string
	err   error
	tried error
}

func (l *listing) Name() string { return agent.ProviderOpenAI }

func (l *listing) FirstModel(context.Context) (string, error) { return l.model, l.err }

func (l *listing) Complete(context.Context, agent.Request) (agent.Response, error) {
	return agent.Response{StopReason: agent.StopEnd}, l.tried
}

func TestAConnectionWithoutAModelGetsOneAndIsTried(t *testing.T) {
	t.Parallel()
	l := &listing{}
	e := bareWith(t, false, func(d *agent.Deps) {
		d.Providers = func(agent.ModelConnection, string) (agent.Provider, error) { return l, nil }
	})
	agent.Register(e.api.API, e.svc)
	e.api.Start()
	e.api.Owner()
	create := func(name string) (int, string) {
		return e.api.Do(http.MethodPost, "/api/v1/agent/connections", `{"name":"`+name+`","provider":"openai","apiKey":"sample-key"}`)
	}
	for code, err := range map[string]error{"key-refused": agent.ErrAuth, "provider-busy": agent.ErrRateLimited, "provider-failed": agent.ErrProvider, "model-needed": agent.ErrPickModel} {
		l.err = err
		if c, b := create("Bad"); c < 400 || !strings.Contains(b, `"code":"`+code+`"`) {
			t.Errorf("%s: %d %s", code, c, b)
		}
	}
	l.err, l.model = nil, "not a model"
	if c, b := create("Bad"); c != http.StatusUnprocessableEntity || !strings.Contains(b, "model-needed") {
		t.Errorf("%d %s", c, b)
	}
	if list, err := e.svc.Connections(t.Context()); err != nil || len(list) != 0 {
		t.Fatalf("a refused key is kept: %+v %v", list, err)
	}
	l.model = "gpt-9"
	if c, b := create("Good"); c != http.StatusOK || !strings.Contains(b, `"model":"gpt-9"`) || !strings.Contains(b, `"testOk":true`) {
		t.Fatalf("%d %s", c, b)
	}
	l.tried = agent.ErrRateLimited
	if c, b := create("No credit"); c != http.StatusOK || !strings.Contains(b, `"testOk":false`) || !strings.Contains(b, `"testError":"`) {
		t.Fatalf("%d %s", c, b)
	}
}
