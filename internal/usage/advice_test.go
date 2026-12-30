package usage_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/popcan-app/contracts/bundle"
	"github.com/popcan-app/contracts/contractstest"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/usage"
)

func connect(t *testing.T, st *store.Store, providers ...string) {
	t.Helper()
	for _, p := range providers {
		kind := "model"
		if p == bundle.ConnectionClaude || p == bundle.ConnectionCodex {
			kind = "external"
		}
		if err := st.Q.InsertAgentConnection(t.Context(), db.InsertAgentConnectionParams{ID: "conn_" + p, Name: p, Kind: kind, Provider: p}); err != nil {
			t.Fatal(err)
		}
	}
}

func opened(t *testing.T) (*store.Store, *clock) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, &clock{t: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)}
}

func published(m *bundle.Models, a []bundle.Advice) usage.Config {
	return usage.Config{
		Models: func(context.Context) (bundle.Models, int64, bool) { return *m, 77, true },
		Advice: func(context.Context) []bundle.Advice { return a },
	}
}

func line(purpose, connection, model string) bundle.Advice {
	return bundle.Advice{For: purpose, Connection: connection, Model: model, Why: map[string]string{"en": "Why.", "de": "Warum."}, CheckedOn: "2026-12-01"}
}

func TestAdviceIsForTheConnectionsOfTheOwner(t *testing.T) {
	st, c := opened(t)
	svc := usage.New(st.Q, c.now, time.UTC)
	task := &bundle.Task{Input: 300_000, CacheRead: 100_000, Output: 10_000}
	large := line(bundle.ForEveryday, bundle.ConnectionAnthropic, "large-for-them")
	large.Ref, large.Level, large.Task, large.CheckedOn = "example-large", bundle.LevelLow, task, "2026-10-31"
	plan := line(bundle.ForHard, bundle.ConnectionClaude, "example-large")
	plan.Task, plan.CheckedOn = task, "2026-10-30"
	unknown := line(bundle.ForPictures, bundle.ConnectionAnthropic, "mystery")
	unknown.Task = task
	svc.Configure(published(contractstest.Models(1), []bundle.Advice{
		large, line(bundle.ForQuick, bundle.ConnectionOpenAI, "gpt"), plan, line(bundle.ForQuick, bundle.ConnectionAnthropic, "example-old"), unknown,
	}))
	if l, err := svc.Advice(t.Context(), "en"); err != nil || l.Items == nil || len(l.Items) != 0 {
		t.Fatalf("advice without a connection: %+v %v", l, err)
	}
	connect(t, st, "compatible", "claude", "anthropic")
	l, err := svc.Advice(t.Context(), "de-AT")
	if err != nil || len(l.Items) != 3 {
		t.Fatalf("%+v %v", l, err)
	}
	// A task is a sum of requests, so the step above 200,000 stays out: 200,000 × 2 + 100,000 × 0.20 + 10,000 × 10.
	const cost = 520_000
	a := l.Items[0]
	if a.Model != "large-for-them" || a.Name != "Example Large" || a.Level != "low" || a.Why != "Warum." || a.Cost == nil || *a.Cost != cost || a.Plan || a.Old {
		t.Fatalf("%+v", a)
	}
	if p := l.Items[1]; p.Connection != "claude" || !p.Plan || p.Cost == nil || *p.Cost != cost || !p.Old {
		t.Fatalf("%+v", p)
	}
	if u := l.Items[2]; u.Model != "mystery" || u.Name != "" || u.Cost != nil {
		t.Fatalf("%+v", u)
	}
	if l, _ := svc.Advice(t.Context(), "fr"); l.Items[0].Why != "Why." {
		t.Fatalf("%+v", l.Items[0])
	}
}

func TestPublishedPricesAreCountedWithOnTheirDay(t *testing.T) {
	st, c := opened(t)
	svc := usage.New(st.Q, c.now, time.UTC)
	models := contractstest.Models(1)
	svc.Configure(published(models, nil))
	record := func(tok usage.Tokens) {
		t.Helper()
		if err := svc.RecordTokens(t.Context(), tok); err != nil {
			t.Fatal(err)
		}
	}
	key := usage.Tokens{Provider: "compatible", Model: "example-large-20261101", Input: 100_000, Output: 1000}
	c.t = time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	record(key)
	c.t = c.t.Add(time.Second)
	record(key)
	plan := usage.Tokens{Provider: "codex", Model: "example-large", Source: usage.KindChat, SourceID: "c", Input: 300_000, Cached: 100_000, Output: 1000, Plan: true}
	record(plan)
	record(usage.Tokens{Provider: "codex", Model: "example-large", Source: usage.KindChat, SourceID: "c", Output: 1000, Plan: true, Correction: true})
	look := func() {
		t.Helper()
		r, err := svc.Report(t.Context(), 7, 0)
		if err != nil {
			t.Fatal(err)
		}
		// 100,000 × 2 + 1000 × 10, then 100,000 × 3 + 1000 × 12.
		if row, _ := find(r.Rows, usage.KindModel, "compatible"); row.Cost != 210_000+312_000 || row.Worth != 0 {
			t.Fatalf("%+v", row)
		}
		// 300,000 × 3 + 100,000 × 0.20 + 2000 × 12.
		chat, _ := find(r.Rows, usage.KindChat, "c")
		if chat.Worth != 944_000 || chat.Cost != 0 || chat.Saved != 0 || r.MonthWorth != 944_000 || r.MonthCost != 312_000 {
			t.Fatalf("%+v %d %d", chat, r.MonthWorth, r.MonthCost)
		}
		byName := map[string]usage.Price{}
		for _, p := range r.Prices {
			byName[p.Model] = p
		}
		if p := byName["example-large-20261101"]; p.Name != "Example Large" || p.Origin != usage.OriginPublished || p.Custom {
			t.Fatalf("%+v", p)
		}
	}
	look()
	for i := range models.List[0].Prices {
		models.List[0].Prices[i].Input *= 100
	}
	look()
}

func TestModelsSayWhosePriceHolds(t *testing.T) {
	st, c := opened(t)
	svc := usage.New(st.Q, c.now, time.UTC)
	m, err := svc.Models(t.Context())
	if err != nil || len(m.Items) == 0 || m.Sources == nil || len(m.Sources) != 0 || m.ChangedAt != 0 || m.Items[0].Origin != usage.OriginBuiltin {
		t.Fatalf("%+v %v", m, err)
	}
	cfg := published(contractstest.Models(1), nil)
	cfg.Prices = func(context.Context) string { return "broken" }
	m, err = svc.Configure(cfg).Models(t.Context())
	if err != nil || !m.Invalid || m.FetchedAt != 77 || m.ChangedAt != contractstest.Epoch().Unix() || len(m.Sources) != 1 || m.Sources[0].Notice == "" {
		t.Fatalf("%+v %v", m, err)
	}
	for _, x := range m.Items {
		if x.Model == "example-large" {
			if x.From != "2026-11-01" || len(x.Tiers) != 1 || x.Tiers[0].Above != 200_000 || x.Tiers[0].Rates.CacheRead != nil || x.Rates.CacheWrite1h != nil {
				t.Fatalf("%+v", x)
			}
			return
		}
	}
	t.Fatal("not listed")
}

func TestHintAfterADearChat(t *testing.T) {
	quick := []bundle.Advice{line(bundle.ForQuick, bundle.ConnectionAnthropic, "claude-haiku-5-5")}
	// 100,000 × 4 + 1000 × 20 with Opus; 100,000 × 0.10 + 1000 × 0.50 with Haiku.
	dear := usage.Tokens{Provider: "anthropic", Model: "claude-opus-5-6", Source: usage.KindChat, SourceID: "dear", Label: "Parcels", Input: 100_000, Output: 1000}
	change := func(f func(*usage.Tokens)) usage.Tokens {
		d := dear
		f(&d)
		return d
	}
	cases := []struct {
		name   string
		calls  []usage.Tokens
		advice []bundle.Advice
		would  int64
	}{
		{name: "dear and small", calls: []usage.Tokens{dear}, would: 10_500},
		// Above 100,000 tokens a request Haiku costs more: 200,000 × 0.50 + 1000 × 2.50.
		{name: "large requests", calls: []usage.Tokens{change(func(d *usage.Tokens) { d.Input = 200_000 })}, would: 102_500},
		{name: "cheap", calls: []usage.Tokens{change(func(d *usage.Tokens) { d.Input = 50_000 })}},
		{name: "much written", calls: []usage.Tokens{change(func(d *usage.Tokens) { d.Output = 8001 })}},
		{name: "many steps", calls: []usage.Tokens{dear, dear, dear, dear, dear, dear, dear, dear, dear, dear, dear}},
		{name: "in a plan", calls: []usage.Tokens{change(func(d *usage.Tokens) { d.Provider, d.Plan = "claude", true })}},
		{name: "a task", calls: []usage.Tokens{change(func(d *usage.Tokens) { d.Source = usage.KindTask })}},
		{name: "a deleted chat", calls: []usage.Tokens{change(func(d *usage.Tokens) { d.Label = "" })}},
		{name: "not much cheaper", calls: []usage.Tokens{dear}, advice: []bundle.Advice{line(bundle.ForQuick, bundle.ConnectionAnthropic, "claude-sonnet-5-6")}},
		{name: "advice for another purpose", calls: []usage.Tokens{dear}, advice: []bundle.Advice{line(bundle.ForHard, bundle.ConnectionAnthropic, "claude-haiku-5-5")}},
		{name: "advice for another connection", calls: []usage.Tokens{dear}, advice: []bundle.Advice{line(bundle.ForQuick, bundle.ConnectionOpenAI, "claude-haiku-5-5")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st, c := opened(t)
			connect(t, st, "anthropic", "claude", "openai")
			advice := quick
			if tc.advice != nil {
				advice = tc.advice
			}
			svc := usage.New(st.Q, c.now, time.UTC).Configure(usage.Config{Advice: func(context.Context) []bundle.Advice { return advice }})
			for _, call := range tc.calls {
				if err := svc.RecordTokens(t.Context(), call); err != nil {
					t.Fatal(err)
				}
			}
			h, err := svc.Hint(t.Context(), "en")
			if err != nil || (h.Hint != nil) != (tc.would > 0) {
				t.Fatalf("%+v %v", h.Hint, err)
			}
			if h.Hint != nil && (h.Hint.Would != tc.would || h.Hint.Chat != "dear" || h.Hint.Instead.Model != "claude-haiku-5-5") {
				t.Fatalf("%+v", h.Hint)
			}
		})
	}
}

func TestAHintComesOnceAWeekAndCanBeTurnedOff(t *testing.T) {
	st, c := opened(t)
	connect(t, st, "anthropic")
	on := true
	svc := usage.New(st.Q, c.now, time.UTC).Configure(usage.Config{
		Advice: func(context.Context) []bundle.Advice {
			return []bundle.Advice{line(bundle.ForQuick, bundle.ConnectionAnthropic, "claude-haiku-5-5")}
		},
		Hints: func(context.Context) bool { return on },
	})
	shown := func(want bool) {
		t.Helper()
		if err := svc.RecordTokens(t.Context(), usage.Tokens{Provider: "anthropic", Model: "claude-opus-5-6", Source: usage.KindChat, SourceID: c.t.String(), Label: "Parcels", Input: 100_000}); err != nil {
			t.Fatal(err)
		}
		if h, err := svc.Hint(t.Context(), "en"); err != nil || (h.Hint != nil) != want {
			t.Fatalf("%+v %v", h.Hint, err)
		}
	}
	shown(true)
	shown(true)
	if err := svc.SeeHint(t.Context()); err != nil {
		t.Fatal(err)
	}
	shown(false)
	c.t = c.t.Add(usage.HintEvery - time.Second)
	shown(false)
	c.t = c.t.Add(time.Second)
	shown(true)
	on = false
	shown(false)
}

func TestModelsAdviceAndHintOverHTTP(t *testing.T) {
	e := apitest.New(t)
	svc := usage.New(e.Store.Q, time.Now, time.UTC)
	usage.Register(e.API, svc, nil)
	e.Start()
	e.Owner()
	var m usage.UsageModels
	if code, body := e.Do(http.MethodGet, "/api/v1/usage/models", ""); code != 200 || json.Unmarshal([]byte(body), &m) != nil || len(m.Items) == 0 {
		t.Fatal(code, body)
	}
	if code, body := e.Do(http.MethodGet, "/api/v1/usage/advice?locale=en", ""); code != 200 {
		t.Fatal(code, body)
	}
	if code, body := e.Do(http.MethodGet, "/api/v1/usage/hint", ""); code != 200 {
		t.Fatal(code, body)
	}
	if code, body := e.Do(http.MethodPost, "/api/v1/usage/hint/seen", ""); code != 204 {
		t.Fatal(code, body)
	}
	_, tok, _ := e.Auth.CreateAPIToken(t.Context(), "x", []string{"usage.read"})
	e.Token = tok
	if code, _ := e.Do(http.MethodGet, "/api/v1/usage/models", ""); code != 200 {
		t.Fatal(code)
	}
	if code, _ := e.Do(http.MethodPost, "/api/v1/usage/hint/seen", ""); code != 403 {
		t.Fatal(code)
	}
}
