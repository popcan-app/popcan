//go:build it

package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/repair"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/trace"
	"github.com/popcan-app/popcan/internal/work"
)

const (
	browserPkg  = agenttools.Browser
	browserSlug = "org-chromium-chrome"
)

type script func(first string, turn int, results []string) (name, input string, ok bool)

type autoModel struct {
	mu      sync.Mutex
	scripts []script
	seen    map[string][]string
}

func (m *autoModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Messages []struct {
			Role    string `json:"role"`
			Content []struct {
				Type    string            `json:"type"`
				Text    string            `json:"text"`
				Content []json.RawMessage `json:"content"`
			} `json:"content"`
		} `json:"messages"`
	}
	b, _ := io.ReadAll(r.Body)
	if json.Unmarshal(b, &req) != nil || len(req.Messages) == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var first strings.Builder
	turn := 0
	var results []string
	for i, msg := range req.Messages {
		if msg.Role == "assistant" {
			turn++
		}
		for _, c := range msg.Content {
			if i == 0 && c.Type == "text" {
				first.WriteString(c.Text)
			}
			if c.Type == "tool_result" {
				var sb strings.Builder
				for _, raw := range c.Content {
					var tb struct {
						Text string `json:"text"`
					}
					_ = json.Unmarshal(raw, &tb)
					sb.WriteString(tb.Text)
				}
				results = append(results, sb.String())
			}
		}
	}
	m.mu.Lock()
	if m.seen == nil {
		m.seen = map[string][]string{}
	}
	m.seen[first.String()] = results
	m.mu.Unlock()
	content := []any{map[string]any{"type": "text", "text": "Done."}}
	stop := "end_turn"
	for _, s := range m.scripts {
		if name, input, ok := s(first.String(), turn, results); ok {
			content = []any{map[string]any{"type": "tool_use", "id": "t" + strconv.Itoa(turn), "name": name, "input": json.RawMessage(input)}}
			stop = "tool_use"
			break
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": "msg_" + strconv.Itoa(turn), "type": "message", "role": "assistant", "model": "fake",
		"content": content, "stop_reason": stop, "usage": map[string]int{"input_tokens": 1, "output_tokens": 1},
	})
}

func (m *autoModel) results(prefix string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for k, v := range m.seen {
		// The small request for a title quotes the first message too, and has no results.
		if strings.Contains(k, prefix) && len(v) > len(out) {
			out = v
		}
	}
	return out
}

type autoBench struct {
	s     *itServer
	dev   string
	model *autoModel
}

func newAutoBench(t *testing.T) *autoBench {
	t.Helper()
	sidecarImage := os.Getenv("POPCAN_IT_SIDECAR_IMAGE")
	if sidecarImage == "" {
		t.Skip("POPCAN_IT_SIDECAR_IMAGE is needed")
	}
	ctx := t.Context()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger(), WithScripts(runnertest.New(t)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	waitSkills(t, a)
	setup, err := a.Auth.NewSetupToken(ctx, auth.PurposeSetup, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := a.Auth.Setup(ctx, setup, "Owner", "correct horse battery", "")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)
	s := &itServer{a: a, url: srv.URL, tok: tok}
	model := &autoModel{}
	ms := httptest.NewServer(model)
	t.Cleanup(ms.Close)
	for k, v := range map[string]string{
		"devices.sidecarImage":  sidecarImage,
		"devices.image":         os.Getenv("POPCAN_IT_DEVICE_IMAGE"),
		"devices.network":       "popcan-it",
		"devices.uplinkNetwork": "popcan-it-uplink",
		"docker.socket":         os.Getenv("POPCAN_IT_DOCKER_SOCKET"),
		"agent.consent":         "true",
		"agent.enabled":         "true",
		"agents.signIn":         "saved",
		"agents.send":           "limit",
		"agents.delete":         "yes",
	} {
		if v != "" {
			s.ok(t, http.MethodPut, "/api/v1/settings/"+k, `{"value":`+strconv.Quote(v)+`}`, nil)
		}
	}
	s.ok(t, http.MethodPost, "/api/v1/agent/connections", `{"name":"Fake","provider":"anthropic","model":"fake-model","baseUrl":"`+ms.URL+`","apiKey":"not-a-real-key"}`, nil)
	var d fleet.Device
	leaveNoPhone(t, a)
	s.start(t, &d)
	s.awake(t)
	return &autoBench{s: s, dev: d.ID, model: model}
}

func (b *autoBench) approved(t *testing.T, slug, src string) skills.Skill {
	t.Helper()
	sk := b.s.a.Agents.Skills
	if _, err := sk.Save(t.Context(), slug, scripthost.Files{"index.ts": src}, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	rv, err := sk.Review(t.Context(), slug)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range rv.Functions {
		names = append(names, f.Name)
	}
	got, err := sk.ApproveAnyway(t.Context(), slug, names, rv.Shown)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func (b *autoBench) start(t *testing.T, slug, fn, source string) runs.SkillRun {
	t.Helper()
	body := `{"params":{"profile":0}`
	if source != "" {
		body += `,"source":"` + source + `"`
	}
	var r runs.SkillRun
	b.s.ok(t, http.MethodPost, "/api/v1/skills/"+slug+"/functions/"+fn+"/run", body+"}", &r)
	return r
}

func (b *autoBench) finished(t *testing.T, id string) runs.SkillRun {
	t.Helper()
	var r runs.SkillRun
	eventually(t, "run "+id+" finished", 5*time.Minute, func() bool {
		b.s.ok(t, http.MethodGet, "/api/v1/runs/"+id, "", &r)
		return r.FinishedAt != 0
	})
	return r
}

func (b *autoBench) trace(t *testing.T, wk string) []trace.TraceRecord {
	t.Helper()
	var out []trace.TraceRecord
	b.s.ok(t, http.MethodGet, "/api/v1/traces/"+wk+"?limit=500", "", &out)
	return out
}

const holdSkill = `import { devices, fn, step } from "popcan"
export const meta = { name: "Hold", app: "` + browserPkg + `", needs: ["devices", "devices.control", "apps:` + browserPkg + `"] }
export const hold = fn({ why: "Open the browser and look for a while", needs: ["devices", "devices.control", "apps:` + browserPkg + `"], mutates: true }, () => {
  step("open", () => devices.launch(0, "` + browserPkg + `"))
  step("look", () => checkpoint.soft("never", { ui: { text: "zz-never-on-screen-zz" }, timeoutMs: 6000 }))
  return true
})
`

func TestITRunsQueueOnOneApp(t *testing.T) {
	b := newAutoBench(t)
	b.approved(t, browserSlug, holdSkill)
	first := b.start(t, browserSlug, "hold", "")
	second := b.start(t, browserSlug, "hold", "")
	var h work.Holdings
	eventually(t, "the second run waits for the app", time.Minute, func() bool {
		b.s.ok(t, http.MethodGet, "/api/v1/works", "", &h)
		holding, waiting := 0, 0
		for _, w := range h.Works {
			if slices.ContainsFunc(w.Leases, func(l work.LeaseView) bool { return slices.Contains(l.Apps, browserPkg) }) {
				holding++
			}
			if w.Waiting != nil && slices.ContainsFunc(w.Waiting.Need, func(l work.LeaseView) bool { return slices.Contains(l.Apps, browserPkg) }) {
				waiting++
			}
		}
		return holding == 1 && waiting == 1
	})
	r1, r2 := b.finished(t, first.ID), b.finished(t, second.ID)
	if r1.Status != runs.StatusDone || r2.Status != runs.StatusDone {
		t.Fatalf("runs %s %s: %s / %s", r1.Status, r2.Status, r1.Error, r2.Error)
	}
	a, z := r1, r2
	if z.StartedAt < a.StartedAt {
		a, z = z, a
	}
	if z.StartedAt < a.FinishedAt {
		t.Fatalf("the runs overlapped: %d-%d and %d-%d", a.StartedAt, a.FinishedAt, z.StartedAt, z.FinishedAt)
	}
}

const promoSkill = `import { devices, fn, step } from "popcan"
export const meta = { name: "Promo", app: "` + browserPkg + `", needs: ["devices", "devices.control", "apps:` + browserPkg + `"] }
export const claim = fn({ why: "Open the browser and find the screen", needs: ["devices", "devices.control", "apps:` + browserPkg + `"], mutates: true }, () => {
  const opened = step("open", () => { devices.launch(0, "` + browserPkg + `"); return "opened" })
  const seen = step("find", () => checkpoint("screen", { ui: { text: "zz-promoz-zz" }, timeoutMs: 4000 }).node.package)
  return opened + ":" + seen
})
`

var runRef = regexp.MustCompile(`Run (run_[A-Za-z0-9]+)`)

func repairScript(first string, turn int, _ []string) (string, string, bool) {
	g := runRef.FindStringSubmatch(first)
	if g == nil {
		return "", "", false
	}
	fixed := strings.Replace(promoSkill, `{ text: "zz-promoz-zz" }`, `{ package: "`+browserPkg+`" }`, 1)
	files, _ := json.Marshal([]map[string]string{{"path": "index.ts", "content": fixed}})
	steps := [][2]string{
		{"runs_get", `{"run":"` + g[1] + `","part":"bundle"}`},
		{"skills_save", `{"slug":"` + browserSlug + `","files":` + string(files) + `,"message":"Look for the browser's screen itself"}`},
		{"skills_apply", `{"slug":"` + browserSlug + `","note":"The checkpoint looked for a label the screen does not have"}`},
	}
	if turn >= len(steps) {
		return "", "", false
	}
	return steps[turn][0], steps[turn][1], true
}

func TestITCheckpointRepairAndResume(t *testing.T) {
	b := newAutoBench(t)
	b.model.scripts = []script{repairScript}
	before := b.approved(t, browserSlug, promoSkill)
	failed := b.finished(t, b.start(t, browserSlug, "claim", "widget").ID)
	if failed.Status != runs.StatusFailed || failed.Failure == nil || failed.Failure.Step != 2 || failed.Failure.Checkpoint != "screen" {
		t.Fatalf("first run %+v failure %+v", failed, failed.Failure)
	}
	var reps []repair.RepairItem
	for begin, end := time.Now(), time.Now().Add(5*time.Minute); ; time.Sleep(2 * time.Second) {
		b.s.ok(t, http.MethodGet, "/api/v1/repairs?skill="+browserSlug, "", &reps)
		if len(reps) == 1 && reps[0].Status != repair.StatusRunning && reps[0].Status != repair.StatusAsked {
			break
		}
		if time.Now().After(end) || len(reps) == 0 && time.Since(begin) > 30*time.Second {
			b.model.mu.Lock()
			seen := b.model.seen
			b.model.mu.Unlock()
			_, status := b.s.do(t, http.MethodGet, "/api/v1/agent/status", nil, nil)
			t.Fatalf("no finished repair: %+v; run caller %q; failure %+v; agent %s; the model saw %q", reps, failed.CallerKind, failed.Failure, status, seen)
		}
	}
	if reps[0].Status != repair.StatusFixed || reps[0].Resumed == "" {
		t.Fatalf("repair %+v, agent saw %q", reps[0], b.model.results("Run "+failed.ID))
	}
	after, err := b.s.a.Agents.Skills.Get(t.Context(), browserSlug)
	if err != nil || after.TreeHash == before.TreeHash || after.Functions[0].Status != skills.StatusApproved {
		t.Fatalf("the fix was not applied on its own: %+v %v", after, err)
	}
	resumed := b.finished(t, reps[0].Resumed)
	if resumed.Status != runs.StatusDone || resumed.ResumeOf != failed.ID || string(resumed.Result) != `"opened:`+browserPkg+`"` {
		t.Fatalf("resumed %+v", resumed)
	}
	replayed := false
	for _, r := range b.trace(t, resumed.Work) {
		var st struct {
			Run     string `json:"run"`
			Name    string `json:"name"`
			Skipped bool   `json:"skipped"`
		}
		if r.Kind == skills.TraceStep && json.Unmarshal(r.Data, &st) == nil && st.Run == resumed.ID && st.Name == "open" {
			replayed = st.Skipped
		}
	}
	if !replayed {
		t.Fatal("the resumed run ran the finished step again")
	}
	var items []inbox.InboxItem
	var page struct {
		Items []inbox.InboxItem `json:"items"`
	}
	b.s.ok(t, http.MethodGet, "/api/v1/inbox", "", &page)
	items = page.Items
	if !slices.ContainsFunc(items, func(it inbox.InboxItem) bool {
		return it.Kind == inbox.KindQuestion && strings.Contains(it.Details, "+") && slices.Contains(it.Options, answerRevert)
	}) {
		t.Fatalf("no change card with a diff and Revert: %+v", items)
	}
}
