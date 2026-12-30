package repair_test

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	clifake "github.com/popcan-app/popcan/internal/agentcli/fake"
	"github.com/popcan-app/popcan/internal/agentcli/host"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/repair"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/trace"
	"github.com/popcan-app/popcan/internal/work"
	"github.com/popcan-app/popcan/internal/workspace"
)

const promo = `import { fn, devices } from "popcan"
export const meta = { name: "Promo", needs: ["devices", "devices.control"]REPAIR }
export const claim = fn({ why: "Claim", needs: ["devices", "devices.control"], mutates: true }, () => {
  const opened = step("open", () => { devices.tap(0, 1, 1); return "opened" })
  const seen = step("find", () => checkpoint("promos", { ui: { text: "Promoz" }, timeoutMs: 50 }).node.text)
  return opened + ":" + seen
})
`

var runID = regexp.MustCompile(`Run (run_[A-Za-z0-9]+)`)

type model struct {
	src     string
	mu      sync.Mutex
	resume  bool
	prompts []string
	turn    map[string]int
	// stuck makes the model think until its chat is stopped; it says so on it.
	stuck chan struct{}
	// verdict, when set, is all the model does: it gives that verdict and changes nothing.
	verdict string
	// fail, when set, is how every call of the model ends.
	fail error
}

func (m *model) Name() string { return "fake" }

func (m *model) Complete(ctx context.Context, req agent.Request) (agent.Response, error) {
	if m.stuck != nil {
		close(m.stuck)
		<-ctx.Done()
		return agent.Response{}, ctx.Err()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return agent.Response{}, m.fail
	}
	var sb strings.Builder
	for _, b := range req.Messages[0].Content {
		sb.WriteString(b.Text)
	}
	first := sb.String()
	id := ""
	if g := runID.FindStringSubmatch(first); g != nil {
		id = g[1]
	}
	n := m.turn[id]
	m.turn[id]++
	if n == 0 {
		m.prompts = append(m.prompts, first)
	}
	fixed := strings.Replace(strings.Replace(m.src, "REPAIR", "", 1), "Promoz", "Promos", 1)
	files, _ := json.Marshal([]map[string]string{{"path": "index.ts", "content": fixed}})
	if m.verdict != "" {
		if n == 0 {
			return use("v1", "repair_verdict", `{"verdict":"`+m.verdict+`","cause":"The tab is gone","evidence":"The screen shows Offers"}`), nil
		}
		return agent.Response{StopReason: agent.StopEnd, Content: []agent.Block{{Type: agent.BlockText, Text: "Done."}}, Usage: agent.Usage{Input: 1, Output: 1}}, nil
	}
	steps := []agent.Response{
		use("t1", "runs_get", `{"run":"`+id+`","part":"bundle"}`),
		use("t2", "skills_save", `{"slug":"promo","files":`+string(files)+`,"message":"The tab is called Promos now"}`),
		use("t3", "skills_apply", `{"slug":"promo","note":"Checkpoint promos looked for an old label"}`),
	}
	if m.resume {
		steps = append(steps, use("t4", "runs_resume", `{"run":"`+id+`"}`))
	}
	if n < len(steps) {
		return steps[n], nil
	}
	return agent.Response{StopReason: agent.StopEnd, Content: []agent.Block{{Type: agent.BlockText, Text: "Fixed."}}, Usage: agent.Usage{Input: 1, Output: 1}}, nil
}

func use(id, name, input string) agent.Response {
	return agent.Response{StopReason: agent.StopToolUse, Usage: agent.Usage{Input: 10, Output: 5}, Content: []agent.Block{{Type: agent.BlockToolUse, ID: id, Name: name, Input: json.RawMessage(input)}}}
}

type leases struct{ w *work.Service }

func (l leases) Hold(ctx context.Context, req runs.Request, label string) (context.Context, string, func(), error) {
	w, release := req.Work, func() {}
	if w == nil {
		var err error
		if w, err = l.w.Begin(work.KindRun, req.Caller.Kind+":"+req.Caller.ID, label, 0); err != nil {
			return nil, "", nil, err
		}
		release = func() { l.w.End(w) }
	}
	if err := l.w.Acquire(ctx, w, work.Need{Display: req.Display, DisplaySet: true}, time.Second); err != nil {
		release()
		return nil, "", nil, err
	}
	return work.With(ctx, w), w.ID, release, nil
}

type asks struct {
	mu   sync.Mutex
	got  []string
	body string
}

func (a *asks) Ask(_ context.Context, run, _, body string) error {
	a.mu.Lock()
	a.got, a.body = append(a.got, run), body
	a.mu.Unlock()
	return nil
}

type bench struct {
	t      *testing.T
	sk     *skills.Service
	runs   *runs.Service
	rep    *repair.Service
	dev    *fake.Devices
	works  *work.Service
	model  *model
	asks   *asks
	done   chan repair.Repair
	caller skills.Caller
	agent  *agent.Service
	drafts agent.Workspace

	confirmed string
	st        *store.Store
}

// drafts gives external agents their files as the server does.
type drafts struct{ s *skills.Service }

func (d drafts) Checkout(c toolbox.Caller, label string) host.Files {
	return d.s.Checkout(c.Skills(), label)
}

func (d drafts) Discard(ctx context.Context, c toolbox.Caller) {
	_ = d.s.DiscardUnlessProposed(ctx, c.Skills())
}

func newBench(t *testing.T, policy string) *bench { return newBenchOn(t, policy, nil, false) }

// newBenchOn uses an external agent instead of the model when ext is set.
func newBenchOn(t *testing.T, policy string, ext agent.External, files bool) *bench {
	t.Helper()
	return newBenchFrom(t, promo, policy, ext, files)
}

// options change what newBenchWith builds: the phone the skill sees and the repair's own dependencies.
type options struct {
	phone func(*fake.Devices) agenttools.Devices
	deps  func(*repair.Deps)
}

type verdicts struct{ b *bench }

func (v verdicts) Verdict(ctx context.Context, chat string, x toolbox.RepairVerdict) error {
	return v.b.rep.Verdict(ctx, chat, repair.Verdict(x))
}

func (v verdicts) State(ctx context.Context, chat string) (toolbox.RepairState, error) {
	it, skill, err := v.b.rep.ByChat(ctx, chat)
	if err != nil {
		return toolbox.RepairState{}, toolbox.ErrNoRepair
	}
	return toolbox.RepairState{ID: it.ID, Skill: skill, Ref: it.Ref, Run: it.Run, Status: it.Status}, nil
}

func (v verdicts) Earlier(ctx context.Context, ref string) []toolbox.RepairState {
	var out []toolbox.RepairState
	for _, it := range v.b.rep.Earlier(ctx, ref) {
		x := toolbox.RepairState{ID: it.ID, Status: it.Status}
		if it.Verdict != nil {
			said := toolbox.RepairVerdict(*it.Verdict)
			x.Verdict = &said
		}
		out = append(out, x)
	}
	return out
}

func (v verdicts) Report(context.Context, int) (json.RawMessage, error) { return nil, nil }

func newBenchFrom(t *testing.T, src, policy string, ext agent.External, files bool) *bench {
	t.Helper()
	return newBenchWith(t, src, policy, ext, files, options{})
}

func newBenchWith(t *testing.T, src, policy string, ext agent.External, files bool, o options) *bench {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Now
	m := slots.NewManager(nil, now)
	m.DisplaysPresent([]int{0})
	works := work.New(work.Options{Slots: m})
	dev := fake.New()
	dev.SetTree(agenttools.UINode{Package: "com.greenleaf.example", Children: []agenttools.UINode{{Text: "Promos", Package: "com.greenleaf.example"}}})
	var phone agenttools.Devices = dev
	if o.phone != nil {
		phone = o.phone(dev)
	}
	sk := skills.New(skills.MemoryRepo(now), st.Q, runnertest.New(t), skills.Deps{Devices: phone, Traces: trace.New(st.Q, t.TempDir(), now)}, now)
	meta := ""
	if policy != "" {
		meta = `, repair: "` + policy + `"`
	}
	if _, err := sk.Save(t.Context(), "promo", scripthost.Files{"index.ts": strings.Replace(src, "REPAIR", meta, 1)}, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	rv, err := sk.Review(t.Context(), "promo")
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, f := range rv.Functions {
		names = append(names, f.Name)
	}
	if _, err := sk.Approve(t.Context(), "promo", names, rv.Shown); err != nil {
		t.Fatal(err)
	}
	rs := runs.New(st.Q, sk, now, runs.Config{Leases: leases{works}})
	rs.Start(t.Context())
	t.Cleanup(func() { _ = rs.Close() })
	b := &bench{}
	box, err := toolbox.Default(toolbox.Deps{Skills: sk, Runs: rs, Devices: dev, Works: works, Wait: 10 * time.Second, Repairs: verdicts{b}})
	if err != nil {
		t.Fatal(err)
	}
	*b = bench{t: t, sk: sk, runs: rs, dev: dev, works: works, model: &model{src: src, turn: map[string]int{}}, asks: &asks{}, done: make(chan repair.Repair, 4), caller: skills.Caller{Kind: "widget", ID: "widget"}}
	if files {
		b.drafts = drafts{sk}
	}
	settings := agent.Settings{Enabled: true, Consent: true, DailyBudget: 1_000_000, Scopes: []string{"devices.read", "skills.read", "skills.run", "skills.draft"}, Ask: agent.AskNever}
	b.st = st
	ag := agent.New(agent.Deps{
		Q: st.Q, Box: box, Now: now, Secrets: memory.New(), External: ext, Workspace: b.drafts,
		Settings:  func(context.Context) agent.Settings { return settings },
		Providers: func(agent.ModelConnection, string) (agent.Provider, error) { return b.model, nil },
		Work: func(ctx context.Context, c agent.Chat) (context.Context, func()) {
			if c.Source == agent.SourceRepair {
				ctx = skills.AsBackground(ctx)
			}
			if w, ok := b.rep.WorkFor(c.ID); ok {
				return work.With(ctx, w), func() {}
			}
			return ctx, func() {}
		},
	})
	ag.Start(t.Context())
	t.Cleanup(func() { _ = ag.Close() })
	if ext != nil {
		if _, err := ag.ConnectExternal(t.Context(), clifake.ID, ""); err != nil {
			t.Fatal(err)
		}
	} else if _, err := ag.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", APIKey: "test-key"}); err != nil {
		t.Fatal(err)
	}
	b.agent = ag
	rd := repair.Deps{Q: st.Q, Runs: rs, Skills: sk, Agent: ag, Works: works, Asks: b.asks, Wait: 20 * time.Second}
	if o.deps != nil {
		o.deps(&rd)
	}
	b.rep = repair.New(rd)
	sk.OnYield(b.rep.Yield)
	b.rep.OnDone(func(r repair.Repair) { b.done <- r })
	b.rep.Start(t.Context())
	t.Cleanup(func() { _ = b.rep.Close() })
	return b
}

func (b *bench) claim() runs.SkillRun {
	b.t.Helper()
	r, err := b.runs.Submit(b.t.Context(), runs.Request{Ref: "promo#claim", Caller: b.caller, CallerLabel: "Widget", Confirmed: b.confirmed})
	if err != nil {
		b.t.Fatal(err)
	}
	r, err = b.runs.Wait(b.t.Context(), r.ID, 10*time.Second)
	if err != nil {
		b.t.Fatal(err)
	}
	return r
}

func (b *bench) repaired() repair.Repair {
	b.t.Helper()
	select {
	case r := <-b.done:
		return r
	case <-time.After(30 * time.Second):
		b.t.Fatal("the repair did not finish")
	}
	return repair.Repair{}
}

func TestRepairFixesAndResumes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		agentResumes bool
	}{
		{"the agent resumes the run", true},
		{"the repair resumes it after a green fix", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newBench(t, "")
			b.model.resume = tc.agentResumes
			before, _ := b.sk.Get(t.Context(), "promo")
			failed := b.claim()
			if failed.Status != runs.StatusFailed || failed.Failure == nil || failed.Failure.Kind != scripthost.FailUI || failed.Failure.Step != 2 {
				t.Fatalf("first run %+v %+v", failed, failed.Failure)
			}
			taps := len(b.dev.Log())
			rep := b.repaired()
			if rep.Status != repair.StatusFixed || rep.Run != failed.ID || rep.Resumed == "" || rep.Chat == "" {
				t.Fatalf("repair %+v", rep)
			}
			after, _ := b.sk.Get(t.Context(), "promo")
			if after.TreeHash == before.TreeHash || after.Functions[0].Status != skills.StatusApproved {
				t.Fatalf("the fix was not applied: %+v", after)
			}
			resumed, err := b.runs.Get(t.Context(), rep.Resumed)
			if err != nil || resumed.Status != runs.StatusDone || string(resumed.Result) != `"opened:Promos"` || resumed.ResumeOf != failed.ID || resumed.Work != failed.Work {
				t.Fatalf("resumed %+v %v", resumed, err)
			}
			if got := b.dev.Log()[taps:]; len(got) != 0 {
				t.Fatalf("the done step ran again: %v", got)
			}
			if len(b.works.List()) != 0 {
				t.Fatalf("the lease was kept: %+v", b.works.List())
			}
			if l, err := b.rep.List(t.Context(), "promo"); err != nil || len(l) != 1 || l[0].Status != repair.StatusFixed || l[0].Run != failed.ID || l[0].Resumed != rep.Resumed {
				t.Fatalf("list %+v %v", l, err)
			}
			if len(b.model.prompts) != 1 || !strings.Contains(b.model.prompts[0], `checkpoint "promos" (ui-timeout)`) || len(b.model.prompts[0]) > 1500 {
				t.Fatalf("prompt %q", b.model.prompts)
			}
		})
	}
}

var notes = []skills.FileChange{{Path: "notes.md", Content: new("Mine")}}

func TestRepairYieldsToALiveEditor(t *testing.T) {
	t.Parallel()
	b := newBench(t, "")
	b.model.stuck = make(chan struct{})
	failed := b.claim()
	select {
	case <-b.model.stuck:
	case <-time.After(20 * time.Second):
		t.Fatal("no repair started")
	}
	if l, ok := b.sk.EditedBy("promo"); !ok || !l.Background {
		t.Fatal("a repair holds what it repairs", l, ok)
	}
	live := skills.Caller{Kind: "token", ID: "tok_1"}
	if _, _, err := b.sk.SaveDraft(t.Context(), live, "Editor", "promo", notes, false, "Notes"); err != nil {
		t.Fatal("a live editor waits for a repair", err)
	}
	if rep := b.repaired(); rep.Status != repair.StatusUnfixed || rep.Run != failed.ID {
		t.Fatalf("%+v", rep)
	}
	if l, ok := b.sk.EditedBy("promo"); !ok || l.Actor != skills.ActorOf(live) {
		t.Fatal("the end of the repair took the editor's lease", l, ok)
	}
	if len(b.works.List()) != 0 {
		t.Fatalf("the repair kept its lease on the phone: %+v", b.works.List())
	}
}

func TestNoRepairWhileTheSkillIsEdited(t *testing.T) {
	t.Parallel()
	for _, policy := range []string{"", "ask"} {
		b := newBench(t, policy)
		live := skills.Caller{Kind: "token", ID: "tok_1"}
		if _, _, err := b.sk.SaveDraft(t.Context(), live, "Editor", "promo", notes, false, "Notes"); err != nil {
			t.Fatal(err)
		}
		failed := b.claim()
		if failed.Status != runs.StatusFailed {
			t.Fatal("main still runs", failed)
		}
		select {
		case rep := <-b.done:
			t.Fatalf("repaired under an editor: %+v", rep)
		case <-time.After(300 * time.Millisecond):
		}
		if len(b.asks.got) != 0 {
			t.Fatal("asked to repair under an editor")
		}
		if _, err := b.rep.Repair(t.Context(), failed.ID); !errors.Is(err, workspace.ErrEditing) {
			t.Fatal("the owner is told who edits", err)
		}
		if err := b.sk.DiscardDraft(live, "promo"); err != nil {
			t.Fatal(err)
		}
		if _, err := b.rep.Repair(t.Context(), failed.ID); err != nil {
			t.Fatal(err)
		}
		if rep := b.repaired(); rep.Status != repair.StatusFixed {
			t.Fatalf("%+v", rep)
		}
		if _, held := b.sk.EditedBy("promo"); held {
			t.Fatal("a finished repair keeps the skill")
		}
	}
}

func TestABreakOfAPackLooksForANewerVersionFirst(t *testing.T) {
	t.Parallel()
	for _, newer := range []bool{true, false} {
		var asked atomic.Int32
		b := newBenchWith(t, promo, "", nil, false, options{deps: func(d *repair.Deps) {
			d.Newer = func(_ context.Context, slug string) func() bool {
				if slug != "promo" {
					t.Errorf("asked about %s", slug)
				}
				return func() bool { asked.Add(1); return newer }
			}
		}})
		b.claim()
		if !newer {
			if rep := b.repaired(); rep.Status != repair.StatusFixed || asked.Load() != 1 {
				t.Fatalf("%+v, asked %d", rep, asked.Load())
			}
			continue
		}
		select {
		case r := <-b.done:
			t.Fatalf("repaired although a newer version waits: %+v", r)
		case <-time.After(300 * time.Millisecond):
		}
		if asked.Load() != 1 || len(b.works.List()) != 0 {
			t.Fatalf("asked %d, works %+v", asked.Load(), b.works.List())
		}
	}
}

func TestRepairPolicyAndLimits(t *testing.T) {
	t.Parallel()
	t.Run("off", func(t *testing.T) {
		b := newBench(t, "off")
		b.claim()
		select {
		case r := <-b.done:
			t.Fatalf("repaired with repair off: %+v", r)
		case <-time.After(200 * time.Millisecond):
		}
	})
	t.Run("ask", func(t *testing.T) {
		b := newBench(t, "ask")
		r := b.claim()
		var got []string
		for range 200 {
			b.asks.mu.Lock()
			got = b.asks.got
			b.asks.mu.Unlock()
			if len(got) > 0 && len(b.works.List()) == 0 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if len(got) != 1 || got[0] != r.ID || len(b.works.List()) != 0 {
			t.Fatalf("asked %v, works %+v", got, b.works.List())
		}
		started, err := b.rep.Answer(t.Context(), r.ID, true)
		if err != nil || started.Chat == "" || started.Status != repair.StatusRunning {
			t.Fatal(started, err)
		}
		if rep := b.repaired(); rep.Status != repair.StatusFixed || rep.Chat != started.Chat {
			t.Fatalf("%+v", rep)
		}
		if _, err := b.rep.Answer(t.Context(), r.ID, true); !errors.Is(err, repair.ErrNotFailed) {
			t.Fatalf("answered twice: %v", err)
		}
	})
	t.Run("owner runs are not repaired on their own", func(t *testing.T) {
		b := newBench(t, "")
		b.caller = skills.Caller{Kind: "owner"}
		r := b.claim()
		select {
		case rep := <-b.done:
			t.Fatalf("repaired an owner run: %+v", rep)
		case <-time.After(200 * time.Millisecond):
		}
		if _, err := b.rep.Repair(t.Context(), r.ID); err != nil {
			t.Fatal(err)
		}
		if rep := b.repaired(); rep.Status != repair.StatusFixed {
			t.Fatalf("%+v", rep)
		}
	})
	t.Run("a payment the owner confirmed is not run again", func(t *testing.T) {
		for _, policy := range []string{"", "ask"} {
			b := newBenchFrom(t, strings.Replace(promo, "mutates: true", `mutates: true, risk: ["pays"]`, 1), policy, nil, false)
			sk, err := b.sk.Get(t.Context(), "promo")
			if err != nil {
				t.Fatal(err)
			}
			b.confirmed = sk.TreeHash
			if r := b.claim(); r.Failure == nil || r.Failure.Kind != scripthost.FailUI {
				t.Fatalf("%+v", r)
			}
			select {
			case rep := <-b.done:
				t.Fatalf("repaired a payment: %+v", rep)
			case <-time.After(300 * time.Millisecond):
			}
			b.asks.mu.Lock()
			if len(b.asks.got) != 0 {
				t.Fatal("offered to repair a payment")
			}
			b.asks.mu.Unlock()
		}
	})
	t.Run("a repair the owner asks for does not pay again", func(t *testing.T) {
		b := newBenchFrom(t, strings.Replace(promo, "mutates: true", `mutates: true, risk: ["pays"]`, 1), "", nil, false)
		sk, err := b.sk.Get(t.Context(), "promo")
		if err != nil {
			t.Fatal(err)
		}
		b.confirmed = sk.TreeHash
		r := b.claim()
		if _, err := b.rep.Repair(t.Context(), r.ID); err != nil {
			t.Fatal(err)
		}
		rep := b.repaired()
		list, err := b.runs.List(t.Context(), "promo", "", 10)
		if err != nil || rep.Resumed != "" || len(list) != 1 {
			t.Fatalf("the payment ran again: %+v %v %v", rep, list, err)
		}
		if after, err := b.sk.Get(t.Context(), "promo"); err != nil || after.TreeHash == sk.TreeHash {
			t.Fatal("the skill was not fixed", err)
		}
	})
	t.Run("a fix that fails the same way is not retried", func(t *testing.T) {
		b := newBench(t, "")
		b.model.resume = true
		b.claim()
		if rep := b.repaired(); rep.Status != repair.StatusFixed {
			t.Fatalf("%+v", rep)
		}
		b.dev.SetTree(agenttools.UINode{Children: []agenttools.UINode{{Text: "Offers"}}})
		again := b.claim()
		if again.Failure == nil {
			t.Fatalf("%+v", again)
		}
		select {
		case rep := <-b.done:
			t.Fatalf("retried a fix that broke the same way: %+v", rep)
		case <-time.After(300 * time.Millisecond):
		}
	})
}

func TestARepairedRunOfAClientIsNotResumedAsTheAgent(t *testing.T) {
	t.Parallel()
	b := newBench(t, "")
	b.caller = skills.Caller{Kind: "agent", ID: "tok_client"}
	failed := b.claim()
	if failed.Status != runs.StatusFailed || failed.Failure == nil {
		t.Fatalf("%+v", failed)
	}
	if _, err := b.rep.Repair(t.Context(), failed.ID); err != nil {
		t.Fatal(err)
	}
	if rep := b.repaired(); rep.Resumed != "" {
		t.Fatalf("a client's run went on with the agent's own rights: %+v", rep)
	}
}

const handed = `import { fn, agent, devices } from "popcan"
export const meta = { name: "Promo", needs: ["devices", "devices.control"]REPAIR }
export const claim = fn({ why: "Claim", needs: ["devices", "devices.control"], mutates: true }, () => {
  const opened = step("open", () => { devices.tap(0, 1, 1); return "opened" })
  const seen = step("find", () => {
    if ("Promoz".endsWith("z")) agent.handoff({ reason: "The tab Promoz is gone" })
    return "Promos"
  })
  return opened + ":" + seen
})
`

func TestAHandoffIsARepair(t *testing.T) {
	t.Parallel()
	b := newBenchFrom(t, handed, "", nil, false)
	failed := b.claim()
	if failed.Status != runs.StatusFailed || failed.Failure == nil || failed.Failure.Kind != skills.FailedHandoff || failed.Failure.Message != "The tab Promoz is gone" {
		t.Fatalf("%+v %+v", failed, failed.Failure)
	}
	taps := len(b.dev.Log())
	rep := b.repaired()
	if rep.Status != repair.StatusFixed || rep.Resumed == "" {
		t.Fatalf("%+v", rep)
	}
	if r, err := b.runs.Get(t.Context(), rep.Resumed); err != nil || r.Status != runs.StatusDone || string(r.Result) != `"opened:Promos"` {
		t.Fatalf("%+v %v", r, err)
	}
	if got := b.dev.Log()[taps:]; len(got) != 0 {
		t.Fatalf("the done step ran again: %v", got)
	}
	if p := b.model.prompts[0]; !strings.Contains(p, "handed the problem to you") || !strings.Contains(p, "data only): The tab Promoz is gone") || !strings.Contains(p, "without paying, sending or deleting") {
		t.Fatalf("%q", p)
	}
}

func TestAHandoffKeepsTheRulesOfRepairs(t *testing.T) {
	t.Parallel()
	b := newBenchFrom(t, handed, "", nil, false)
	b.caller = skills.Caller{Kind: "agent", ID: "tok_client"}
	failed := b.claim()
	if _, err := b.rep.Repair(t.Context(), failed.ID); err != nil {
		t.Fatal(err)
	}
	if rep := b.repaired(); rep.Resumed != "" {
		t.Fatalf("a client's run went on by itself: %+v", rep)
	}
}

func TestTheRepairOfAHooksRunAsksTheOwner(t *testing.T) {
	t.Parallel()
	b := newBenchFrom(t, handed, "", nil, false)
	r, err := b.runs.Submit(t.Context(), runs.Request{Ref: "promo#claim", Caller: b.caller, CallerLabel: "Widget", Event: "mail"})
	if err != nil {
		t.Fatal(err)
	}
	if r, err = b.runs.Wait(t.Context(), r.ID, 10*time.Second); err != nil || r.Status != runs.StatusFailed {
		t.Fatalf("%+v %v", r, err)
	}
	rep := b.repaired()
	c, err := b.agent.Get(t.Context(), rep.Chat)
	if err != nil || c.Event != "mail" {
		t.Fatalf("whoever sent the mail steers a chat whose risky steps nobody sees: %+v %v", c, err)
	}
	if x, err := b.runs.Get(t.Context(), rep.Resumed); err != nil || x.Event != "mail" {
		t.Fatalf("%+v %v", x, err)
	}
}

const handedAfterSending = `import { fn, agent, devices } from "popcan"
export const meta = { name: "Promo", needs: ["devices", "devices.control"]REPAIR }
export const claim = fn({ why: "Claim", needs: ["devices", "devices.control"], mutates: true, risk: ["sends"] }, () => {
  step("send", () => {
    devices.tap(0, 1, 1)
    if ("Promoz".endsWith("z")) agent.handoff({ reason: "Was it sent?" })
  })
  return "went on"
})
`

func TestAHandoffNeverRepeatsWhatItSent(t *testing.T) {
	t.Parallel()
	b := newBenchFrom(t, handedAfterSending, "", nil, false)
	b.model.resume = true
	failed := b.claim()
	if failed.Failure == nil || failed.Failure.Kind != skills.FailedHandoff {
		t.Fatalf("%+v", failed)
	}
	taps := len(b.dev.Log())
	rep := b.repaired()
	if got := b.dev.Log()[taps:]; taps == 0 || len(got) != 0 {
		t.Fatalf("it was sent again: %v %+v", got, rep)
	}
}

func TestAHandoffDoesNotLoop(t *testing.T) {
	t.Parallel()
	b := newBenchFrom(t, strings.ReplaceAll(handed, `.endsWith("z")`, `.length > 0`), "", nil, false)
	repairs := 0
	for range 5 {
		b.claim()
		select {
		case rep := <-b.done:
			repairs++
			if rep.Status == repair.StatusFixed {
				t.Fatalf("a run that gave up again is fixed: %+v", rep)
			}
		case <-time.After(1500 * time.Millisecond):
		}
	}
	if repairs != repair.MaxPerSignature {
		t.Fatalf("%d repairs of one problem", repairs)
	}
}

func TestALongReasonLeavesTheRules(t *testing.T) {
	t.Parallel()
	b := newBenchFrom(t, strings.Replace(handed, "The tab Promoz is gone", strings.Repeat("Le bouton à côté disparu ", 40), 1), "", nil, false)
	b.claim()
	b.repaired()
	if p := b.model.prompts[0]; !strings.Contains(p, "bouton à côté") || !strings.Contains(p, "without paying, sending or deleting") || !strings.Contains(p, "You hold its lease until you finish.") {
		t.Fatalf("the reason pushed the rules out: %q", p)
	}
}

func TestTheInboxDoesNotQuoteTheEvent(t *testing.T) {
	t.Parallel()
	b := newBenchFrom(t, handed, "ask", nil, false)
	for event, quoted := range map[string]bool{"": true, "mail": false} {
		b.asks.mu.Lock()
		b.asks.got, b.asks.body = nil, ""
		b.asks.mu.Unlock()
		r, err := b.runs.Submit(t.Context(), runs.Request{Ref: "promo#claim", Caller: b.caller, CallerLabel: "Widget", Event: event})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.runs.Wait(t.Context(), r.ID, 10*time.Second); err != nil {
			t.Fatal(err)
		}
		body := ""
		for range 200 {
			b.asks.mu.Lock()
			body = b.asks.body
			b.asks.mu.Unlock()
			if body != "" {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if body == "" || strings.Contains(body, "The tab Promoz is gone") != quoted {
			t.Errorf("%q: %q", event, body)
		}
	}
}
