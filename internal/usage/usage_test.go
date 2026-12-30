package usage_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/usage"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func setup(t *testing.T) (*usage.Service, *clock) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	c := &clock{t: time.Date(2026, 12, 4, 23, 30, 0, 0, time.UTC)}
	return usage.New(st.Q, c.now, time.UTC), c
}

func find(rows []usage.UsageRow, kind, subject string) (usage.UsageRow, bool) {
	for _, r := range rows {
		if r.Kind == kind && r.Subject == subject {
			return r, true
		}
	}
	return usage.UsageRow{}, false
}

func TestRecordAndReport(t *testing.T) {
	svc, c := setup(t)
	ctx := t.Context()
	steps := []func() error{
		func() error {
			return svc.RecordTokens(ctx, usage.Tokens{Provider: "anthropic", Model: "claude-sonnet-5-5", Source: usage.KindChat, SourceID: "chat_1", Label: "Parcels", Input: 100, Output: 20, Cached: 50})
		},
		func() error {
			return svc.RecordTokens(ctx, usage.Tokens{Provider: "anthropic", Model: "claude-sonnet-5-5", Source: usage.KindTask, SourceID: "task_1", Input: 10, Output: -5})
		},
		func() error { return svc.RecordRun(ctx, "greenleaf", false, 3) },
		func() error { return svc.RecordRun(ctx, "greenleaf", true, -1) },
		func() error { return svc.RecordClient(ctx, "tok_1", "Claude Desktop\x1b[2J") },
	}
	for i, f := range steps {
		if err := f(); err != nil {
			t.Fatal(i, err)
		}
	}
	if n, _ := svc.TokensToday(ctx); n != 130 {
		t.Fatal("tokens today", n)
	}
	c.t = c.t.Add(time.Hour)
	if n, _ := svc.TokensToday(ctx); n != 0 {
		t.Fatal("budget did not reset at midnight", n)
	}
	r, err := svc.Report(ctx, 7, 1000)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		kind, subject           string
		requests, failed, input int64
		seconds                 int64
	}{
		{usage.KindModel, "anthropic", 2, 0, 110, 0},
		{usage.KindChat, "chat_1", 1, 0, 100, 0},
		{usage.KindTask, "task_1", 1, 0, 10, 0},
		{usage.KindSkill, "greenleaf", 2, 1, 0, 3},
		{usage.KindClient, "tok_1", 1, 0, 0, 0},
	}
	for _, cs := range cases {
		row, ok := find(r.Rows, cs.kind, cs.subject)
		if !ok || row.Requests != cs.requests || row.Failed != cs.failed || row.Input != cs.input || row.Seconds != cs.seconds {
			t.Errorf("%s/%s: %+v", cs.kind, cs.subject, row)
		}
	}
	if row, _ := find(r.Rows, usage.KindClient, "tok_1"); strings.ContainsRune(row.Label, 0x1b) {
		t.Fatal("control characters kept")
	}
	if len(r.Daily) != 1 || r.Daily[0].Day != "2026-12-04" || r.DailyBudget != 1000 {
		t.Fatalf("%+v", r.Daily)
	}
}

func TestRowCap(t *testing.T) {
	svc, _ := setup(t)
	ctx := t.Context()
	for i := range usage.MaxRowsPerDay + 10 {
		if err := svc.RecordRun(ctx, "s"+time.Duration(i).String(), false, 1); err != nil {
			t.Fatal(err)
		}
	}
	r, _ := svc.Report(ctx, 1, 0)
	if len(r.Rows) > usage.MaxRowsPerDay+1 {
		t.Fatal("rows unbounded", len(r.Rows))
	}
	if other, ok := find(r.Rows, usage.KindSkill, usage.Other); !ok || other.Requests != 10 {
		t.Fatalf("%+v", other)
	}
}

func TestAPI(t *testing.T) {
	e := apitest.New(t)
	c := &clock{t: time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)}
	svc := usage.New(e.Store.Q, c.now, time.UTC)
	usage.Register(e.API, svc, func(context.Context) int64 { return 5 })
	e.Start()
	e.Owner()
	_ = svc.RecordRun(t.Context(), "demo", false, 1)
	code, body := e.Do(http.MethodGet, "/api/v1/usage?days=30", "")
	var r usage.UsageReport
	if code != 200 || json.Unmarshal([]byte(body), &r) != nil || r.From != "2026-11-05" || r.DailyBudget != 5 || len(r.Rows) != 1 {
		t.Fatal(code, body)
	}
	_, tok, _ := e.Auth.CreateAPIToken(t.Context(), "x", []string{"tasks.read"})
	e.Token = tok
	if code, _ := e.Do(http.MethodGet, "/api/v1/usage", ""); code != 403 {
		t.Fatal(code)
	}
}

func TestCostAndBudget(t *testing.T) {
	svc, c := setup(t)
	ctx := t.Context()
	prices := "claude-opus-5-5 4 20\nlocal 0 0\nbroken"
	svc.Configure(usage.Config{
		Prices:        func(context.Context) string { return prices },
		MonthlyBudget: func(context.Context) int64 { return 25_000_000 },
	})
	r, _ := svc.Report(ctx, 1, 0)
	for _, p := range r.Prices {
		if p.Custom || p.Origin != usage.OriginBuiltin {
			t.Fatalf("an invalid list was used: %+v", p)
		}
	}
	if !r.PricesInvalid || len(r.Prices) == 0 {
		t.Fatalf("invalid list must fall back to the built-in table: %v %d", r.PricesInvalid, len(r.Prices))
	}
	prices = "local 0 0\n# comment"
	c.t = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	record := func(tok usage.Tokens) {
		t.Helper()
		if err := svc.RecordTokens(ctx, tok); err != nil {
			t.Fatal(err)
		}
	}
	record(usage.Tokens{Provider: "anthropic", Model: "claude-opus-5-5", Source: usage.KindChat, SourceID: "c1", Input: 1_000_000})
	c.t = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	record(usage.Tokens{Provider: "anthropic", Model: "claude-opus-5-5", Source: usage.KindTask, SourceID: "t1", Input: 1_000_000, Cached: 1_000_000, Written: 1_000_000, TTL: usage.TTL1h})
	record(usage.Tokens{Provider: "lab", Model: "local", Input: 5_000_000, Output: 1_000_000})
	record(usage.Tokens{Provider: "lab", Model: "unknown-model", Input: 5_000_000})
	r, err := svc.Report(ctx, 30, 0)
	if err != nil {
		t.Fatal(err)
	}
	if r.PricesInvalid || r.MonthFrom != "2026-12-01" || r.MonthlyBudget != 25_000_000 {
		t.Fatalf("%+v", r)
	}
	if r.MonthCost != 4_000_000+200_000+8_000_000 {
		t.Fatalf("month cost %d", r.MonthCost)
	}
	task, _ := find(r.Rows, usage.KindTask, "t1")
	if task.Cost != 12_200_000 || task.Written != 1_000_000 || task.Input != 2_000_000 || task.Saved != 3_800_000-4_000_000 {
		t.Fatalf("task %+v", task)
	}
	for _, row := range r.Rows {
		if row.Subject == "lab" && row.Cost != 0 {
			t.Fatalf("free or unpriced model got a cost: %+v", row)
		}
	}
	var daily int64
	for _, d := range r.Daily {
		daily += d.Cost
	}
	if daily != 4_000_000+12_200_000 {
		t.Fatalf("daily cost %d", daily)
	}
}

func TestHostileTokenCounts(t *testing.T) {
	svc, _ := setup(t)
	ctx := t.Context()
	for range 3 {
		if err := svc.RecordTokens(ctx, usage.Tokens{Provider: "anthropic", Model: "claude-opus-5-5", Input: 1 << 62, Output: 1 << 62, Cached: -1, Written: 1 << 62, TTL: "forever"}); err != nil {
			t.Fatal(err)
		}
	}
	r, err := svc.Report(ctx, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	row, _ := find(r.Rows, usage.KindModel, "anthropic")
	if row.Cost <= 0 || row.Input <= 0 || row.Output <= 0 || row.Cached != 0 {
		t.Fatalf("overflow or negative: %+v", row)
	}
}

func TestPlanTokensAreNotMoney(t *testing.T) {
	svc, _ := setup(t)
	ctx := t.Context()
	for _, in := range []usage.Tokens{
		{Provider: "agent-x", Model: "claude-sonnet-5-5", Source: usage.KindChat, SourceID: "chat_1", Input: 1_000_000, Output: 1000, Plan: true},
		{Provider: "agent-x", Model: "claude-sonnet-5-5", Source: usage.KindChat, SourceID: "chat_1", Output: 500, Plan: true, Correction: true},
	} {
		if err := svc.RecordTokens(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	r, err := svc.Report(ctx, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	row, ok := find(r.Rows, usage.KindChat, "chat_1")
	if !ok || row.Plan != 1_001_500 || row.Cost != 0 || row.Worth != 2_015_000 || row.Requests != 1 {
		t.Fatalf("%+v", row)
	}
	if n, _ := svc.TokensToday(ctx); n != 1_001_500 {
		t.Fatal("plan tokens count towards the budget", n)
	}
}

func TestTokensOfASkillAreNotItsRuns(t *testing.T) {
	svc, _ := setup(t)
	ctx := t.Context()
	if err := svc.RecordRun(ctx, "greenleaf", false, 3); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := svc.RecordTokens(ctx, usage.Tokens{Provider: "openai", Model: "m-1", Source: usage.KindSkill, SourceID: "greenleaf", Input: 40, Output: 2}); err != nil {
			t.Fatal(err)
		}
	}
	rep, err := svc.Report(ctx, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	skill, ok := find(rep.Rows, usage.KindSkill, "greenleaf")
	if !ok || skill.Requests != 1 || skill.Input != 80 || skill.Output != 4 {
		t.Fatalf("%+v", rep.Rows)
	}
	if n, _ := svc.TokensToday(ctx); n != 84 {
		t.Fatal("counted twice in the budget:", n)
	}
}

func TestADeletedChatTakesItsTitle(t *testing.T) {
	svc, c := setup(t)
	ctx := t.Context()
	for _, id := range []string{"chat_1", "chat_2"} {
		for range 2 {
			if err := svc.RecordTokens(ctx, usage.Tokens{Provider: "anthropic", Model: "claude-sonnet-5-5", Source: usage.KindChat, SourceID: id, Label: "Parcels", Input: 100}); err != nil {
				t.Fatal(err)
			}
			c.t = c.t.Add(24 * time.Hour)
		}
	}
	if err := svc.ForgetChat(ctx, "chat_1"); err != nil {
		t.Fatal(err)
	}
	r, err := svc.Report(ctx, 7, 0)
	if err != nil {
		t.Fatal(err)
	}
	gone, _ := find(r.Rows, usage.KindChat, "chat_1")
	kept, _ := find(r.Rows, usage.KindChat, "chat_2")
	if gone.Label != "" || gone.Input != 200 || kept.Label != "Parcels" {
		t.Fatalf("%+v %+v", gone, kept)
	}
}

func TestTheTitleOfAGoneChatIsTakenLater(t *testing.T) {
	svc, _ := setup(t)
	ctx := t.Context()
	for kind, id := range map[string]string{usage.KindChat: "chat_gone", usage.KindTask: "task_1"} {
		if err := svc.RecordTokens(ctx, usage.Tokens{Provider: "anthropic", Model: "claude-sonnet-5-5", Source: kind, SourceID: id, Label: "Parcels", Input: 100}); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.Prune(ctx); err != nil {
		t.Fatal(err)
	}
	r, err := svc.Report(ctx, 7, 0)
	if err != nil {
		t.Fatal(err)
	}
	gone, _ := find(r.Rows, usage.KindChat, "chat_gone")
	task, _ := find(r.Rows, usage.KindTask, "task_1")
	if gone.Label != "" || gone.Input != 100 || task.Label != "Parcels" {
		t.Fatalf("%+v %+v", gone, task)
	}
}

func TestEveryRequestIsCountedOnceWithoutTheCache(t *testing.T) {
	svc, _ := setup(t)
	var got []int64
	svc.Configure(usage.Config{Counted: func(provider, model string, tokens int64) {
		if provider != "claude" || model != "claude-opus-5-6" {
			t.Errorf("%s %s", provider, model)
		}
		got = append(got, tokens)
	}})
	if err := svc.RecordTokens(t.Context(), usage.Tokens{Provider: "claude", Model: "claude-opus-5-6", Source: usage.KindChat, SourceID: "c", Input: 100, Written: 30, Output: 7, Cached: 5000, Plan: true}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != 137 {
		t.Fatalf("counted %v", got)
	}
}
