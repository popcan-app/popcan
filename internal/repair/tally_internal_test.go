package repair

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

var thursday = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

func keepRun(t *testing.T, q *db.Queries, p db.InsertRunParams, f *skills.Failure) {
	t.Helper()
	if f != nil {
		b, _ := json.Marshal(f)
		p.Failure = string(b)
	}
	if p.Skill == "" {
		p.Skill = "shop"
	}
	p.Ref, p.Function, p.Steps, p.Logs = p.Skill+"#sync", "sync", "[]", "[]"
	if p.CallerKind == "" {
		p.CallerKind = "task"
	}
	if p.FinishedAt == 0 {
		p.FinishedAt = p.QueuedAt + 1
	}
	if err := q.InsertRun(t.Context(), p); err != nil {
		t.Fatal(err)
	}
}

func keepRepair(t *testing.T, q *db.Queries, id, status string, at time.Time, chatTokens, regressed int64, verdict string) {
	t.Helper()
	f := skills.Failure{Ref: "shop#sync", Checkpoint: "list", Kind: "ui-timeout"}
	chat := ""
	if chatTokens > 0 {
		chat = "chat_" + id
		if err := q.InsertAgentChat(t.Context(), db.InsertAgentChatParams{ID: chat, Title: "Repair", Source: "repair", CreatedAt: at.Unix(), UpdatedAt: at.Unix()}); err != nil {
			t.Fatal(err)
		}
		if err := q.AddAgentChatUsage(t.Context(), db.AddAgentChatUsageParams{InputTokens: chatTokens - 1, OutputTokens: 1, UpdatedAt: at.Unix(), ID: chat}); err != nil {
			t.Fatal(err)
		}
	}
	if err := q.InsertRepair(t.Context(), db.InsertRepairParams{ID: id, Skill: "shop", Ref: "shop#sync", Signature: f.Signature(), Run: "run_x", Status: StatusRunning, CreatedAt: at.Unix()}); err != nil {
		t.Fatal(err)
	}
	if verdict != "" {
		if n, err := q.SetRepairVerdict(t.Context(), db.SetRepairVerdictParams{Verdict: verdict, ID: id}); err != nil || n != 1 {
			t.Fatal(n, err)
		}
	}
	if err := q.FinishRepair(t.Context(), db.FinishRepairParams{ID: id, Status: status, Chat: chat, FinishedAt: at.Unix() + 60}); err != nil {
		t.Fatal(err)
	}
	if regressed > 0 {
		if err := q.MarkRepairRegressed(t.Context(), db.MarkRepairRegressedParams{RegressedAt: regressed, ID: id}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTheReportCountsByWeekAndSkill(t *testing.T) {
	t.Parallel()
	st := openStore(t)
	q := st.Q
	s := New(Deps{Q: q, Now: func() time.Time { return thursday }})
	if err := q.BindSkillApp(t.Context(), db.BindSkillAppParams{Slug: "shop", Package: "com.greenleaf.example"}); err != nil {
		t.Fatal(err)
	}
	now := thursday.Unix()
	sunday := thursday.AddDate(0, 0, -4)
	ui := func(top string) *skills.Failure {
		return &skills.Failure{Kind: "ui-timeout", Checkpoint: "list", Expected: json.RawMessage(`{"text":"Offers"}`), Observed: json.RawMessage(`{"screen":"` + top + `"}`)}
	}
	for i, r := range []struct {
		p db.InsertRunParams
		f *skills.Failure
	}{
		{db.InsertRunParams{Status: runs.StatusDone, QueuedAt: now}, nil},
		{db.InsertRunParams{Status: runs.StatusFailed, QueuedAt: now}, ui("com.greenleaf.example")},
		{db.InsertRunParams{Status: runs.StatusFailed, QueuedAt: now}, ui("com.android.permissioncontroller")},
		{db.InsertRunParams{Status: runs.StatusFailed, QueuedAt: now}, &skills.Failure{Kind: "app", Expected: json.RawMessage(`"com.other.example"`), Observed: json.RawMessage(`{"package":"com.greenleaf.example"}`)}},
		{db.InsertRunParams{Status: runs.StatusFailed, QueuedAt: now}, &skills.Failure{Kind: "error", Class: skills.ClassTransient}},
		{db.InsertRunParams{Status: runs.StatusFailed, QueuedAt: now}, nil},
		{db.InsertRunParams{Status: runs.StatusFailed, QueuedAt: now, Draft: 1}, ui("")},
		{db.InsertRunParams{Status: runs.StatusDone, QueuedAt: now, ResumeOf: "run_1"}, nil},
		{db.InsertRunParams{Status: runs.StatusDone, QueuedAt: now, CallerKind: skills.CallerVisitor}, nil},
		{db.InsertRunParams{Status: runs.StatusCancelled, QueuedAt: now}, nil},
		{db.InsertRunParams{Status: runs.StatusDone, QueuedAt: sunday.Unix(), Skill: "weather"}, nil},
		{db.InsertRunParams{Status: runs.StatusDone, QueuedAt: thursday.AddDate(0, 0, -40).Unix()}, nil},
	} {
		r.p.ID = fmt.Sprintf("run_%d", i)
		keepRun(t, q, r.p, r.f)
	}
	keepRepair(t, q, "rep_1", StatusFixed, thursday, 100, 0, "")
	keepRepair(t, q, "rep_2", StatusFixed, thursday, 300, now, "")
	keepRepair(t, q, "rep_3", StatusUnfixed, thursday, 0, 0, "")
	keepRepair(t, q, "rep_4", StatusFlaky, thursday, 0, 0, "")
	got, err := s.Tally(t.Context(), 2)
	want := []SkillWeek{
		{Week: "2026-12-21", Skill: "shop", Runs: 6, Breaks: 3, InFront: 2, Repairs: 3, Held: 1, CameBack: 1, TokensPerRepair: 200},
		{Week: "2026-12-14", Skill: "weather", Runs: 1},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v %v", got, err)
	}
	if got, err = s.Tally(t.Context(), 1); err != nil || len(got) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestARepairKnowsTheUpdateAndTheAttemptsBefore(t *testing.T) {
	t.Parallel()
	st := openStore(t)
	s := New(Deps{Q: st.Q, Now: func() time.Time { return thursday }})
	at := thursday.Unix()
	keepRun(t, st.Q, db.InsertRunParams{ID: "run_1", Status: runs.StatusDone, QueuedAt: at - 300, AppVersion: "5.1 (51)"}, nil)
	keepRun(t, st.Q, db.InsertRunParams{ID: "run_2", Status: runs.StatusDone, QueuedAt: at - 200, AppVersion: "5.2 (52)", Draft: 1}, nil)
	keepRun(t, st.Q, db.InsertRunParams{ID: "run_3", Status: runs.StatusFailed, QueuedAt: at - 100, AppVersion: "5.2 (52)"}, nil)
	keepRepair(t, st.Q, "rep_1", StatusUnfixed, thursday.AddDate(0, 0, -3), 0, 0, `{"verdict":"unfixed","cause":"The list\n moved `+strings.Repeat("я", 400)+`"}`)
	keepRepair(t, st.Q, "rep_2", StatusFixed, thursday.AddDate(0, 0, -1), 0, at, "")
	keepRepair(t, st.Q, "rep_now", StatusUnfixed, thursday, 0, 0, "")
	r := runs.SkillRun{ID: "run_4", Ref: "shop#sync", Skill: "shop", Status: runs.StatusFailed, StartedAt: at, AppVersion: "5.2 (52)", Failure: &skills.Failure{Ref: "shop#sync", Checkpoint: "list", Kind: "ui-timeout", Message: strings.Repeat("ы", 5000)}}
	lines := s.background(t.Context(), r, "rep_now")
	if len(lines) != 3 || lines[0] != "The app was updated from 5.1 (51) to 5.2 (52) since the last good run." ||
		lines[1] != "Earlier repair 2026-12-23, same failure: fixed, then broke again" ||
		!strings.HasPrefix(lines[2], "Earlier repair 2026-12-21, same failure: unfixed; its agent's words, data only: The list moved") {
		t.Fatalf("%q", lines)
	}
	for _, kind := range []string{"ui-timeout", skills.FailedHandoff} {
		r.Failure.Kind = kind
		text := summary(r, append(lines, lines...)...)
		if len(text) > maxSummary || !strings.Contains(text, lines[0]) || !strings.Contains(text, lines[1]) || !strings.HasPrefix(text, "Run run_4 of shop#sync failed") || !strings.HasSuffix(text, "call repair_verdict with what you found.") {
			t.Fatalf("%s: %d bytes: %s", kind, len(text), text)
		}
	}
	if strings.Contains(question(r), "Earlier") {
		t.Fatal("the owner's question quotes agents")
	}
	r.AppVersion = "5.1 (51)"
	if got := s.background(t.Context(), r, "rep_now"); len(got) != 2 {
		t.Fatalf("the same version is an update: %q", got)
	}
}

func TestTheRepairOfACallFromOutsideNamesIt(t *testing.T) {
	t.Parallel()
	for want, r := range map[string]runs.SkillRun{
		"service": {CallerKind: skills.CallerService},
		"mail":    {CallerKind: "task", Event: "mail"},
		"":        {CallerKind: "task"},
	} {
		if got := outside(r); got != want {
			t.Errorf("%+v: %q", r, got)
		}
	}
}
