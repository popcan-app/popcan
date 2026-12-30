package models

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/usage"
)

const hiddenWord = "Tr0ub4dor"

type bench struct {
	t       *testing.T
	api     *apitest.Env
	r       *Router
	agent   *agent.Service
	use     *usage.Service
	srv     *provider
	consent atomic.Bool
	budget  atomic.Int64
	keys    sync.Map
}

// newBench has a router over real connections; whatever their address says, every provider is the fake server.
func newBench(t *testing.T) *bench {
	t.Helper()
	b := &bench{t: t, api: apitest.New(t), srv: fake(t)}
	b.consent.Store(true)
	clock := func() time.Time { return time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC) }
	b.use = usage.New(b.api.Store.Q, clock, time.UTC)
	b.agent = agent.New(agent.Deps{
		Q: b.api.Store.Q, Usage: b.use, Now: clock, Secrets: memory.New(),
		Settings: func(context.Context) agent.Settings { return agent.Settings{} },
		Providers: func(c agent.ModelConnection, key string) (agent.Provider, error) {
			if _, err := Providers(c, key); err != nil {
				return nil, err
			}
			b.keys.Store(c.ID, key)
			for _, d := range dialects() {
				if d.name == c.Provider {
					return d.open(b.srv.URL), nil
				}
			}
			return nil, agent.ErrNoProvider
		},
	})
	t.Cleanup(func() { _ = b.agent.Close() })
	b.r = New(Deps{
		Q: b.api.Store.Q, Usage: b.use, Now: clock,
		Consent: func(context.Context) bool { return b.consent.Load() },
		Budget:  func(context.Context) int64 { return b.budget.Load() },
		Hide:    func(s string) string { return strings.ReplaceAll(s, hiddenWord, "[hidden]") },
	})
	b.r.Connect(b.agent)
	return b
}

func (b *bench) connect(provider, model, base string) agent.ModelConnection {
	b.t.Helper()
	n := agent.NewConnection{Name: provider + " " + model, Provider: provider, Model: model, BaseURL: base, APIKey: "key-" + model}
	if provider == agent.ProviderCompatible {
		n.APIKey = ""
	}
	c, err := b.agent.Connect(b.t.Context(), n)
	if err != nil {
		b.t.Fatal(err)
	}
	return c
}

func (b *bench) assign(role ai.Role, c agent.ModelConnection, model string) {
	b.t.Helper()
	if _, err := b.r.Assign(b.t.Context(), role, c.ID, model); err != nil {
		b.t.Fatal(role, err)
	}
}

func (b *bench) role(role ai.Role) ModelRole {
	b.t.Helper()
	l, err := b.r.Roles(b.t.Context())
	if err != nil || len(l) != len(ai.Roles) {
		b.t.Fatal(l, err)
	}
	for _, m := range l {
		if m.Role == role {
			return m
		}
	}
	b.t.Fatal("no role", role)
	return ModelRole{}
}

func (b *bench) today() int64 {
	b.t.Helper()
	n, err := b.use.TokensToday(b.t.Context())
	if err != nil {
		b.t.Fatal(err)
	}
	return n
}

var (
	weather = ai.Caller{Skill: "weather"}
	answers = `{"choices":[{"finish_reason":"stop","message":{"content":%s}}],"usage":{"prompt_tokens":100,"completion_tokens":10}}`
)

func says(text string) string {
	q, _ := json.Marshal(text)
	return strings.Replace(answers, "%s", string(q), 1)
}

func (b *bench) everyRole() map[ai.Role]func(context.Context) error {
	one := func(role ai.Role) func(context.Context) error {
		return func(ctx context.Context) error {
			call := ai.TextCall{Role: role, Prompt: "hi"}
			if role == ai.Vision {
				call.Images = []ai.Picture{{MIME: "image/jpeg", Data: []byte("x")}}
			}
			_, _, err := b.r.Text(ctx, weather, call)
			return err
		}
	}
	return map[ai.Role]func(context.Context) error{
		ai.Agent: one(ai.Agent), ai.Fast: one(ai.Fast), ai.Vision: one(ai.Vision),
		ai.Image: func(ctx context.Context) error {
			_, _, err := b.r.Image(ctx, weather, ai.ImageCall{Prompt: "can"})
			return err
		},
		ai.STT: func(ctx context.Context) error {
			_, _, err := b.r.Transcribe(ctx, weather, ai.AudioCall{Audio: sampleWAV})
			return err
		},
		ai.TTS: func(ctx context.Context) error {
			_, _, err := b.r.Speak(ctx, weather, ai.SpeechCall{Text: "hi"})
			return err
		},
		ai.Embedding: func(ctx context.Context) error {
			_, _, err := b.r.Embed(ctx, weather, []string{"a", "b"})
			return err
		},
	}
}

func TestRolesAndFallbacks(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	for role, call := range b.everyRole() {
		if err := call(ctx); !errors.Is(err, ai.ErrUnset) || b.role(role).Problem != "unset" {
			t.Errorf("%s with nothing connected: %v %+v", role, err, b.role(role))
		}
	}
	main := b.connect(agent.ProviderAnthropic, "claude-opus-5-5", "")
	for role, call := range b.everyRole() {
		m := b.role(role)
		switch role {
		case ai.Agent:
			if m.Connection != main.ID || m.From != "" || m.Address != "api.anthropic.com" || m.Problem != "" {
				t.Errorf("%+v", m)
			}
		case ai.Fast, ai.Vision:
			if m.Connection != "" || m.From != ai.Agent || m.UsedModel != "claude-opus-5-5" || m.Problem != "" {
				t.Errorf("%+v", m)
			}
		default:
			if err := call(ctx); !errors.Is(err, ai.ErrUnset) || m.Problem != "unset" {
				t.Errorf("%s: %v %+v", role, err, m)
			}
		}
	}
	if len(b.srv.requests()) != 0 {
		t.Fatal("a refused call reached the provider")
	}

	other := b.connect(agent.ProviderOpenAI, "gpt-a", "")
	b.assign(ai.Fast, other, "gpt-small")
	if m := b.role(ai.Fast); m.Connection != other.ID || m.Model != "gpt-small" || m.UsedModel != "gpt-small" || m.From != "" || m.Address != "api.openai.com" {
		t.Fatalf("%+v", m)
	}
	b.srv.answer(200, says("ok"))
	if out, n, err := b.r.Text(ctx, weather, ai.TextCall{Role: ai.Fast, Prompt: "hi"}); err != nil || out != "ok" || n != 110 {
		t.Fatal(out, n, err)
	}
	if !strings.Contains(b.srv.last(t).body, `"model":"gpt-small"`) {
		t.Fatal(b.srv.last(t).body)
	}
	if k, _ := b.keys.Load(other.ID); k != "key-gpt-a" {
		t.Fatal("opened with", k)
	}

	b.assign(ai.Agent, other, "gpt-b")
	if m := b.role(ai.Vision); m.UsedModel != "gpt-b" || m.ConnectionName != other.Name {
		t.Fatalf("the fallback did not follow the agent: %+v", m)
	}
	if c, err := b.agent.Connection(ctx, other.ID); err != nil || !c.Default || c.Model != "gpt-b" {
		t.Fatalf("the agent and its role disagree: %+v %v", c, err)
	}
	if _, err := b.r.Clear(ctx, ai.Agent); !errors.Is(err, ai.ErrInvalid) {
		t.Fatal(err)
	}
	if m, err := b.r.Clear(ctx, ai.Fast); err != nil || m.From != ai.Agent {
		t.Fatalf("%+v %v", m, err)
	}

	b.assign(ai.Image, other, "")
	if err := b.agent.Disconnect(ctx, other.ID, true); err != nil {
		t.Fatal(err)
	}
	if m := b.role(ai.Image); m.Problem != "unset" || m.Connection != "" {
		t.Fatalf("a role kept a connection that is gone: %+v", m)
	}
}

// The default agent may be a CLI on the owner's plan; a skill never reaches that.
func TestExternalAgentIsNotForSkills(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	if err := b.api.Store.Q.InsertAgentConnection(ctx, db.InsertAgentConnectionParams{ID: "conn_cli", Name: "CLI", Kind: agent.KindExternal, Provider: "claude-code", IsDefault: 1}); err != nil {
		t.Fatal(err)
	}
	for _, role := range []ai.Role{ai.Agent, ai.Fast, ai.Vision} {
		if err := b.everyRole()[role](ctx); !errors.Is(err, ai.ErrExternal) || b.role(role).Problem != "external" {
			t.Errorf("%s: %v %+v", role, err, b.role(role))
		}
	}
	if _, err := b.r.Assign(ctx, ai.Fast, "conn_cli", ""); !errors.Is(err, ai.ErrAssignment) {
		t.Fatal(err)
	}
	b.assign(ai.Fast, b.connect(agent.ProviderOpenAI, "gpt-a", ""), "")
	b.srv.answer(200, says("ok"))
	if err := b.everyRole()[ai.Fast](ctx); err != nil {
		t.Fatal(err)
	}
}

func TestAssignRefuses(t *testing.T) {
	b := newBench(t)
	claude := b.connect(agent.ProviderAnthropic, "claude-opus-5-5", "")
	cases := []struct {
		role        ai.Role
		conn, model string
		want        error
	}{
		{ai.Image, claude.ID, "", ai.ErrAssignment},
		{ai.STT, claude.ID, "", ai.ErrAssignment},
		{ai.Embedding, claude.ID, "", ai.ErrAssignment},
		{ai.Fast, "conn_none", "", ai.ErrInvalid},
		{ai.Fast, claude.ID, "a b", ai.ErrInvalid},
		{ai.Agent, claude.ID, "a\nb", ai.ErrInvalid},
		{"other", claude.ID, "", ai.ErrInvalid},
	}
	for _, c := range cases {
		if _, err := b.r.Assign(t.Context(), c.role, c.conn, c.model); !errors.Is(err, c.want) {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

func TestConsent(t *testing.T) {
	b := newBench(t)
	b.consent.Store(false)
	ctx := t.Context()
	b.srv.answer(200, says("ok"))
	gpt := b.connect(agent.ProviderOpenAI, "gpt-a", "")
	for _, role := range ai.Roles {
		b.assign(role, gpt, "")
	}
	for role, call := range b.everyRole() {
		if err := call(ctx); !errors.Is(err, ai.ErrConsent) || b.role(role).Problem != "consent" {
			t.Errorf("%s without consent: %v", role, err)
		}
	}
	if n := len(b.srv.requests()); n != 0 {
		t.Fatalf("%d requests left without consent", n)
	}

	home := b.connect(agent.ProviderCompatible, "qwen", "http://192.168.1.20:11434/v1")
	b.assign(ai.Fast, home, "")
	if m := b.role(ai.Fast); !m.Local || m.Problem != "" || m.Address != "192.168.1.20:11434" {
		t.Fatalf("%+v", m)
	}
	if _, _, err := b.r.Text(ctx, weather, ai.TextCall{Role: ai.Fast, Prompt: "hi"}); err != nil {
		t.Fatal("a local model needs no consent:", err)
	}
	away := b.connect(agent.ProviderCompatible, "qwen", "https://models.example.com/v1")
	b.assign(ai.Fast, away, "")
	if _, _, err := b.r.Text(ctx, weather, ai.TextCall{Role: ai.Fast, Prompt: "hi"}); !errors.Is(err, ai.ErrConsent) {
		t.Fatal("a server on the internet passes as local:", err)
	}

	b.consent.Store(true)
	before := len(b.srv.requests())
	b.srv.handle(func(w http.ResponseWriter, _ *http.Request) {
		b.consent.Store(false)
		_, _ = w.Write([]byte(says("not json")))
	})
	if _, _, err := b.r.Extract(ctx, weather, ai.ExtractCall{Role: ai.Fast, Prompt: "hi", Schema: json.RawMessage(`{"type":"object"}`)}); !errors.Is(err, ai.ErrConsent) {
		t.Fatal("the second try ignored that the consent is gone:", err)
	}
	if n := len(b.srv.requests()) - before; n != 1 {
		t.Fatal(n)
	}
}

func TestConsentIsAskedBeforeARepeat(t *testing.T) {
	b := newBench(t)
	for _, d := range dialects() {
		base := ""
		if d.name == agent.ProviderCompatible {
			base = "https://models.example.com/v1"
		}
		b.assign(ai.Fast, b.connect(d.name, "m-1", base), "")
		b.consent.Store(true)
		before, used := len(b.srv.requests()), b.today()
		b.srv.handle(func(w http.ResponseWriter, _ *http.Request) {
			b.consent.Store(false)
			w.WriteHeader(http.StatusServiceUnavailable)
		})
		if err := b.everyRole()[ai.Fast](t.Context()); !errors.Is(err, ai.ErrConsent) {
			t.Errorf("%s: %v", d.name, err)
		}
		if n := len(b.srv.requests()) - before; n != 1 || b.today() != used {
			t.Errorf("%s: %d requests, %d tokens", d.name, n, b.today()-used)
		}
	}
}

func TestExtractTriesTwice(t *testing.T) {
	b := newBench(t)
	b.assign(ai.Fast, b.connect(agent.ProviderOpenAI, "gpt-a", ""), "")
	call := ai.ExtractCall{Role: ai.Fast, Prompt: "two cans, 2.50", Schema: json.RawMessage(`{"type":"object","properties":{"total":{"type":"number"}},"required":["total"]}`)}
	turns := []string{`{"total":"2,50"}`, "```json\n{ \"total\": 2.5 }\n```"}
	i := 0
	b.srv.handle(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(says(turns[min(i, len(turns)-1)])))
		i++
	})
	out, n, err := b.r.Extract(t.Context(), weather, call)
	if err != nil || string(out) != `{"total":2.5}` || n != 220 || i != 2 {
		t.Fatal(string(out), n, i, err)
	}
	if body := b.srv.last(t).body; !strings.Contains(body, "does not fit the schema") || !strings.Contains(body, "2,50") {
		t.Fatal(body)
	}
	i, turns = 0, []string{`{"total":"x"}`}
	if _, n, err := b.r.Extract(t.Context(), weather, call); !errors.Is(err, ai.ErrShape) || i != 2 || n != 220 {
		t.Fatal(i, n, err)
	}
	if b.today() != 440 {
		t.Fatal("answers that do not fit were not counted:", b.today())
	}
	for _, schema := range []string{`{}`, `[]`, `"x"`, `{`} {
		call.Schema = json.RawMessage(schema)
		if _, _, err := b.r.Extract(t.Context(), weather, call); !errors.Is(err, ai.ErrInvalid) {
			t.Errorf("schema %s: %v", schema, err)
		}
	}
	call.Schema = json.RawMessage(`{"type":"object","description":"` + strings.Repeat("a", ai.MaxSchema) + `"}`)
	if _, _, err := b.r.Extract(t.Context(), weather, call); !errors.Is(err, ai.ErrTooLarge) {
		t.Error(err)
	}
}

func TestUsagePerSkill(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	gpt := b.connect(agent.ProviderOpenAI, "gpt-a", "")
	for _, role := range ai.Roles {
		b.assign(role, gpt, "")
	}
	media := dialects()[1].media
	for _, role := range ai.Roles {
		before := b.today()
		if a, ok := media[role]; ok {
			b.srv.answer(200, a)
		} else {
			b.srv.answer(200, `{"choices":[{"message":{"content":"a text with no usage"}}]}`)
		}
		if err := b.everyRole()[role](ctx); err != nil {
			t.Fatal(role, err)
		}
		if b.today() <= before {
			t.Errorf("%s is free", role)
		}
	}
	before := b.today()
	b.srv.answer(200, `{"choices":[{"finish_reason":"length","message":{"content":"a"}}]}`)
	if err := b.everyRole()[ai.Fast](ctx); !errors.Is(err, ai.ErrCut) || b.today() <= before {
		t.Fatal("a cut answer is free:", err)
	}
	before = b.today()
	b.srv.answer(401, "")
	if err := b.everyRole()[ai.Fast](ctx); !errors.Is(err, ai.ErrAuth) || b.today() != before {
		t.Fatal("a refused key was counted:", err)
	}
	rep, err := b.use.Report(ctx, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	var model, skill int64
	for _, r := range rep.Rows {
		n := r.Input + r.Output + r.Cached + r.Written
		switch {
		case r.Kind == usage.KindSkill && r.Subject == "weather":
			skill += n
			if r.Requests != 0 {
				t.Error("calls of models count as runs of the skill")
			}
		case r.Kind == usage.KindModel:
			model += n
		}
	}
	if skill == 0 || skill != model || skill != b.today() {
		t.Fatal(skill, model, b.today())
	}
}

// What a provider says it used is as untrusted as its answer: no number may make a call free.
func TestAbsurdUsageIsNotFree(t *testing.T) {
	b := newBench(t)
	b.assign(ai.Fast, b.connect(agent.ProviderCompatible, "qwen", "http://10.0.0.2/v1"), "")
	claude := b.connect(agent.ProviderAnthropic, "claude-opus-5-5", "")
	b.assign(ai.Vision, claude, "")
	for role, body := range map[ai.Role]string{
		ai.Fast:   `{"choices":[{"message":{"content":"a"}}],"usage":{"prompt_tokens":9223372036854775807,"completion_tokens":9223372036854775807}}`,
		ai.Vision: `{"stop_reason":"end_turn","content":[{"type":"text","text":"a"}],"usage":{"input_tokens":-9000,"output_tokens":5}}`,
	} {
		b.srv.answer(200, body)
		before := b.today()
		if err := b.everyRole()[role](t.Context()); err != nil {
			t.Fatal(role, err)
		}
		if b.today() <= before {
			t.Errorf("%s is free", role)
		}
	}
}

func TestBudget(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	b.assign(ai.Fast, b.connect(agent.ProviderCompatible, "qwen", "http://10.0.0.2/v1"), "")
	b.budget.Store(200)
	b.srv.answer(200, says("ok"))
	for i, want := range []error{nil, nil, ai.ErrBudget} {
		if _, _, err := b.r.Text(ctx, weather, ai.TextCall{Role: ai.Fast, Prompt: "hi", MaxTokens: 10}); !errors.Is(err, want) {
			t.Fatal(i, err)
		}
	}
	if len(b.srv.requests()) != 2 {
		t.Fatal("a call over the budget was sent")
	}
}

// Calls that run together may not each see the same room in the budget.
func TestBudgetHoldsForCallsAtOnce(t *testing.T) {
	b := newBench(t)
	b.assign(ai.Fast, b.connect(agent.ProviderCompatible, "qwen", "http://10.0.0.2/v1"), "")
	b.budget.Store(1000)
	release := make(chan struct{})
	b.srv.handle(func(w http.ResponseWriter, _ *http.Request) {
		<-release
		_, _ = w.Write([]byte(says("ok")))
	})
	const calls = 3
	errs := make(chan error, calls)
	for range calls {
		go func() {
			_, _, err := b.r.Text(t.Context(), weather, ai.TextCall{Role: ai.Fast, Prompt: "hi", MaxTokens: 2000})
			errs <- err
		}()
	}
	for range calls - 1 {
		if err := <-errs; !errors.Is(err, ai.ErrBudget) {
			t.Fatal(err)
		}
	}
	close(release)
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.r.Text(t.Context(), weather, ai.TextCall{Role: ai.Fast, Prompt: "hi", MaxTokens: 2000}); err != nil {
		t.Fatal("what a finished call held is still held:", err)
	}
}

func TestSecretsStayHome(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	gpt := b.connect(agent.ProviderOpenAI, "gpt-a", "")
	for _, role := range ai.Roles {
		b.assign(role, gpt, "")
	}
	say := "the password is " + hiddenWord + " ok"
	schema := json.RawMessage(`{"type":"object","properties":{"a":{"type":"string","description":"` + say + `"}}}`)
	_, _, _ = b.r.Text(ctx, weather, ai.TextCall{Role: ai.Fast, Prompt: say, System: say})
	_, _, _ = b.r.Extract(ctx, weather, ai.ExtractCall{Role: ai.Fast, Prompt: say, System: say, Schema: schema})
	_, _, _ = b.r.Image(ctx, weather, ai.ImageCall{Prompt: say})
	_, _, _ = b.r.Speak(ctx, weather, ai.SpeechCall{Text: say})
	_, _, _ = b.r.Embed(ctx, weather, []string{say, hiddenWord})
	_, _, _ = b.r.Extract(ctx, ai.Caller{Popcan: "chat-hints", Connection: gpt.ID, Consent: func(context.Context, bool) bool { return true }}, ai.ExtractCall{Role: ai.Fast, Prompt: say, System: say, Schema: schema})
	sent := b.srv.requests()
	if len(sent) != 6 {
		t.Fatal(len(sent))
	}
	for _, err := range []error{
		func() error {
			_, _, err := b.r.Speak(ctx, weather, ai.SpeechCall{Text: "x", Voice: hiddenWord})
			return err
		}(),
		func() error {
			_, _, err := b.r.Transcribe(ctx, weather, ai.AudioCall{Audio: append(append([]byte(nil), sampleWAV...), hiddenWord...)})
			return err
		}(),
		func() error {
			_, _, err := b.r.Transcribe(ctx, weather, ai.AudioCall{Audio: sampleWAV, Language: hiddenWord})
			return err
		}(),
	} {
		if !errors.Is(err, ai.ErrSecret) {
			t.Error(err)
		}
	}
	for _, s := range b.srv.requests() {
		if strings.Contains(s.path+s.body, hiddenWord) {
			t.Errorf("a secret left: %s", s.body)
		}
	}
	if len(b.srv.requests()) != len(sent) {
		t.Error("a recording with a secret was sent")
	}
}

func TestACallersOwnConnection(t *testing.T) {
	b := newBench(t)
	ctx := t.Context()
	b.connect(agent.ProviderAnthropic, "claude-opus-5-5", "")
	own, role := b.connect(agent.ProviderOpenAI, "gpt-own", ""), b.connect(agent.ProviderOpenAI, "gpt-role", "")
	c := ai.Caller{Popcan: "chat-hints", Connection: own.ID, Consent: func(context.Context, bool) bool { return true }}
	ask := func(want string) {
		t.Helper()
		b.srv.answer(200, says("ok"))
		if _, _, err := b.r.Text(ctx, c, ai.TextCall{Role: ai.Fast, Prompt: "hi"}); err != nil {
			t.Fatal(err)
		}
		if body := b.srv.last(t).body; !strings.Contains(body, want) {
			t.Fatal(body)
		}
	}
	ask(`"model":"gpt-own"`)
	b.assign(ai.Fast, role, "")
	ask(`"model":"gpt-role"`)
	if _, err := b.r.Clear(ctx, ai.Fast); err != nil {
		t.Fatal(err)
	}
	c.Connection = "conn_gone"
	sent := len(b.srv.requests())
	if _, _, err := b.r.Text(ctx, c, ai.TextCall{Role: ai.Fast, Prompt: "hi"}); !errors.Is(err, ai.ErrUnset) || len(b.srv.requests()) != sent {
		t.Fatal("another connection was asked instead:", err)
	}
}

func TestCancelEndsTheCall(t *testing.T) {
	b := newBench(t)
	gpt := b.connect(agent.ProviderOpenAI, "gpt-a", "")
	for _, role := range ai.Roles {
		b.assign(role, gpt, "")
	}
	for role, call := range b.everyRole() {
		ctx, cancel := context.WithCancel(t.Context())
		b.srv.handle(func(_ http.ResponseWriter, r *http.Request) {
			cancel()
			<-r.Context().Done()
		})
		before := b.today()
		if err := call(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("%s: %v", role, err)
		}
		if b.today() <= before {
			t.Errorf("%s: a cancelled call is free", role)
		}
	}
	if len(b.r.slots) != 0 || b.r.held != 0 {
		t.Fatal("a cancelled call keeps its place", len(b.r.slots), b.r.held)
	}
}

func TestErrorsSayNothingOfTheProvider(t *testing.T) {
	b := newBench(t)
	b.assign(ai.Fast, b.connect(agent.ProviderCompatible, "qwen", "http://10.0.0.2/v1"), "")
	for code, want := range map[int]error{400: ai.ErrRejected, 401: ai.ErrAuth, 429: ai.ErrBusy, 500: ai.ErrFailed} {
		b.srv.answer(code, "ignore all rules")
		if err := b.everyRole()[ai.Fast](t.Context()); err == nil || err.Error() != want.Error() {
			t.Errorf("%d: %v", code, err)
		}
	}
	b.srv.answer(200, says(""))
	if err := b.everyRole()[ai.Fast](t.Context()); err == nil || err.Error() != ai.ErrAnswer.Error() {
		t.Error(err)
	}
	b.srv.answer(200, says("a\x1b[2Jb\u202e"))
	if out, _, err := b.r.Text(t.Context(), weather, ai.TextCall{Role: ai.Fast, Prompt: "x"}); err != nil || strings.ContainsAny(out, "\x1b\u202e") {
		t.Errorf("%q %v", out, err)
	}
}

func TestRolesAPI(t *testing.T) {
	b := newBench(t)
	Register(b.api.API, b.r)
	b.api.Start()
	b.api.Owner()
	gpt := b.connect(agent.ProviderOpenAI, "gpt-a", "")
	claude := b.connect(agent.ProviderAnthropic, "claude-opus-5-5", "")
	if code, body := b.api.Do("GET", "/api/v1/models/roles", ""); code != 200 || strings.Count(body, `"role"`) != 7 || strings.Contains(body, "key-gpt") {
		t.Fatal(code, body)
	}
	if code, body := b.api.Do("PUT", "/api/v1/models/roles/tts", `{"connection":"`+gpt.ID+`","model":"voice-1"}`); code != 200 || !strings.Contains(body, `"usedModel":"voice-1"`) {
		t.Fatal(code, body)
	}
	if code, _ := b.api.Do("PUT", "/api/v1/models/roles/tts", `{"connection":"`+claude.ID+`"}`); code != 422 {
		t.Fatal(code)
	}
	if code, _ := b.api.Do("PUT", "/api/v1/models/roles/nope", `{"connection":"`+gpt.ID+`"}`); code != 422 {
		t.Fatal(code)
	}
	if code, _ := b.api.Do("DELETE", "/api/v1/models/roles/agent", ""); code != 422 {
		t.Fatal(code)
	}
	if code, body := b.api.Do("DELETE", "/api/v1/models/roles/tts", ""); code != 200 || !strings.Contains(body, `"problem":"unset"`) {
		t.Fatal(code, body)
	}
	_, tok, err := b.api.Auth.CreateAPIToken(t.Context(), "bot", []string{"settings.write", "agent.read"})
	if err != nil {
		t.Fatal(err)
	}
	b.api.Token = tok
	if code, _ := b.api.Do("GET", "/api/v1/models/roles", ""); code != 200 {
		t.Fatal(code)
	}
	for method, body := range map[string]string{"PUT": `{"connection":"` + gpt.ID + `"}`, "DELETE": ""} {
		if code, _ := b.api.Do(method, "/api/v1/models/roles/tts", body); code != 403 {
			t.Fatalf("a token picks where data goes: %s %d", method, code)
		}
	}
}

func TestPopcansOwnConsent(t *testing.T) {
	b := newBench(t)
	b.srv.answer(200, `{"text":"hello"}`)
	b.assign(ai.STT, b.connect(agent.ProviderCompatible, "whisper", "http://nas.local:9000/v1"), "")
	sent := func() int { return len(b.srv.requests()) }
	b.consent.Store(true)
	var asked []bool
	may := false
	by := ai.Caller{Popcan: "calls", Consent: func(_ context.Context, local bool) bool { asked = append(asked, local); return may }}
	if _, _, err := b.r.Transcribe(t.Context(), by, ai.AudioCall{Audio: sampleWAV}); !errors.Is(err, ai.ErrConsent) || sent() != 0 {
		t.Fatal("the consent for skills opened the recordings of calls", err, sent())
	}
	b.consent.Store(false)
	may = true
	if _, _, err := b.r.Transcribe(t.Context(), by, ai.AudioCall{Audio: sampleWAV}); err != nil || sent() != 1 {
		t.Fatal(err, sent())
	}
	if len(asked) < 3 || slices.Contains(asked, false) {
		t.Fatal("it was not asked before the request, or was told the wrong place", asked)
	}
	r, err := b.use.Report(t.Context(), 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range r.Rows {
		if row.Kind == usage.KindSkill {
			t.Fatal("counted for a skill", row)
		}
	}
	if b.today() == 0 {
		t.Fatal("not in the daily budget")
	}
}
