package toolbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/work"
)

type gated struct {
	agenttools.Devices
	w *work.Service
}

func (g gated) Tap(ctx context.Context, display, x, y int) error {
	if err := g.w.Use(ctx, display, nil, nil, 20*time.Millisecond); err != nil {
		return err
	}
	return g.Devices.Tap(ctx, display, x, y)
}

func (g gated) LaunchApp(ctx context.Context, display int, pkg string, profile int) error {
	if err := g.w.Use(ctx, display, []string{pkg}, nil, 20*time.Millisecond); err != nil {
		return err
	}
	return g.Devices.LaunchApp(ctx, display, pkg, profile)
}

func leaseBox(t *testing.T) (*toolbox.Box, *work.Service, *fake.Devices) {
	t.Helper()
	m := slots.NewManager(nil, time.Now)
	m.DisplaysPresent([]int{0})
	ws := work.New(work.Options{Slots: m})
	dev := fake.New()
	box, err := toolbox.Default(toolbox.Deps{Devices: gated{dev, ws}, Works: ws})
	if err != nil {
		t.Fatal(err)
	}
	return box, ws, dev
}

func call(t *testing.T, box *toolbox.Box, c toolbox.Caller, tool, args string) (map[string]any, error) {
	t.Helper()
	res, err := box.Call(t.Context(), c, tool, json.RawMessage(args))
	if err != nil {
		return nil, err
	}
	var out map[string]any
	_ = json.Unmarshal([]byte(res.Text), &out)
	return out, nil
}

func TestCallWithoutWorkTakesALeaseForItself(t *testing.T) {
	t.Parallel()
	box, ws, dev := leaseBox(t)
	if _, err := call(t, box, owner, "device_tap", `{"x":1,"y":1}`); err != nil {
		t.Fatal(err)
	}
	if len(dev.Log()) != 1 || len(ws.List()) != 0 {
		t.Fatalf("the per-call lease outlived the call: %v %+v", dev.Log(), ws.List())
	}
}

func TestExplicitLeaseAcrossMCPCalls(t *testing.T) {
	t.Parallel()
	box, ws, dev := leaseBox(t)
	a := toolbox.Caller{Kind: "token", ID: "tok_a", Label: "A", Can: scopes("devices.read", "devices.control")}
	b := toolbox.Caller{Kind: "token", ID: "tok_b", Label: "B", Can: scopes("devices.read", "devices.control")}
	got, err := call(t, box, a, "lease_request", `{"apps":["com.greenleaf.example"],"resources":["keyboard","line:1"],"waitMs":1000}`)
	if err != nil {
		t.Fatal(err)
	}
	wa, _ := got["work"].(string)
	if got["id"] != nil {
		t.Fatalf("two names for the work: %+v", got)
	}
	if !strings.HasPrefix(wa, "wk_") || len(got["named"].([]any)) != 1 {
		t.Fatalf("%+v", got)
	}
	q, err := call(t, box, b, "lease_request", `{"apps":["com.greenleaf.example"],"waitMs":10}`)
	if err != nil || q["queued"] != true || q["position"].(float64) != 1 || q["heldBy"].(map[string]any)["name"] != "A" {
		t.Fatalf("queued answer: %v %+v", err, q)
	}
	wb := q["work"].(string)
	if _, err := call(t, box, b, "device_launch_app", `{"package":"com.greenleaf.example","work":"`+wa+`"}`); !errors.Is(err, work.ErrNotFound) {
		t.Fatalf("B used A's work: %v", err)
	}
	if _, err := call(t, box, a, "device_launch_app", `{"package":"com.greenleaf.example","work":"`+wa+`"}`); err != nil {
		t.Fatal(err)
	}
	st, err := call(t, box, b, "lease_status", `{"work":"`+wb+`"}`)
	if err != nil || st["waiting"] == nil {
		t.Fatalf("status: %v %+v", err, st)
	}
	if _, err := call(t, box, a, "lease_release", `{"work":"`+wa+`"}`); err != nil {
		t.Fatal(err)
	}
	got, err = call(t, box, b, "lease_request", `{"work":"`+wb+`","apps":["com.greenleaf.example"],"waitMs":1000}`)
	if err != nil || got["work"] != wb || len(got["leases"].([]any)) != 1 {
		t.Fatalf("B after A released: %v %+v", err, got)
	}
	if len(dev.Log()) != 1 || len(ws.List()) != 1 {
		t.Fatalf("%v %d", dev.Log(), len(ws.List()))
	}
	if _, err := call(t, box, a, "lease_request", `{}`); !errors.Is(err, toolbox.ErrArgs) {
		t.Fatal("empty lease request accepted", err)
	}
}

func TestLeaseMessages(t *testing.T) {
	t.Parallel()
	for _, err := range []error{work.ErrNoLease, slots.ErrRevoked, errors.Join(agenttools.ErrLease, slots.ErrPreempted)} {
		if m := toolbox.Message(err); m == "the tool failed" || strings.Contains(m, "\n") {
			t.Fatalf("%v: %q", err, m)
		}
	}
}

func TestATurnKeepsWorkingAfterItsWorkEnded(t *testing.T) {
	t.Parallel()
	box, ws, dev := leaseBox(t)
	agent := toolbox.Caller{Kind: "agent", ID: "builtin", Label: "Chat", Can: scopes("devices.read", "devices.control")}
	w, err := ws.Begin(work.KindChat, "agent:builtin", "Chat", 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx := work.WithTurn(t.Context(), w)
	if _, err := box.Call(ctx, agent, "device_tap", json.RawMessage(`{"x":1,"y":1}`)); err != nil {
		t.Fatal(err)
	}
	ws.End(w)
	if _, err := box.Call(ctx, agent, "device_tap", json.RawMessage(`{"x":2,"y":2}`)); err != nil {
		t.Fatalf("the turn's next call failed: %v", err)
	}
	cur, ok := work.From(ctx)
	if !ok || cur == w || cur.Ended() {
		t.Fatal("no fresh work for the turn")
	}
	res, err := box.Call(ctx, agent, "lease_status", nil)
	if err != nil || !strings.Contains(res.Text, cur.ID) {
		t.Fatalf("status: %v %s", err, res.Text)
	}
	if len(dev.Log()) != 2 {
		t.Fatal(dev.Log())
	}
	ws.End(cur)
	run, err := ws.Begin(work.KindRun, "agent:builtin", "run", 0)
	if err != nil {
		t.Fatal(err)
	}
	ws.End(run)
	if _, err := box.Call(work.With(t.Context(), run), agent, "device_tap", json.RawMessage(`{"x":1,"y":1}`)); !errors.Is(err, work.ErrEnded) {
		t.Fatalf("an ended run went on: %v", err)
	}
}

type runLeases struct{ w *work.Service }

func (l runLeases) Hold(ctx context.Context, req runs.Request, label string) (context.Context, string, func(), error) {
	wk, acquire := req.Work, l.w.Extend
	release, ok := func() {}, false
	if wk != nil {
		release, ok = l.w.Borrow(wk)
	}
	if !ok {
		var err error
		if wk, err = l.w.Begin(work.KindRun, "run", label, 0); err != nil {
			return nil, "", nil, err
		}
		acquire, release = l.w.Acquire, func() { l.w.End(wk) }
	}
	if err := acquire(ctx, wk, work.Need{Display: req.Display, DisplaySet: true}, 50*time.Millisecond); err != nil {
		release()
		if q, ok := errors.AsType[*work.Queued](err); ok {
			return nil, "", nil, runs.QueueTimeout(req.Display, q)
		}
		return nil, "", nil, err
	}
	return work.With(ctx, wk), wk.ID, release, nil
}

func TestSkillsCallRunsInsideTheCallersWork(t *testing.T) {
	t.Parallel()
	a := toolbox.Caller{Kind: "token", ID: "tok_a", Label: "A", Can: scopes("devices.control", "skills.run")}
	b := toolbox.Caller{Kind: "token", ID: "tok_b", Label: "B", Can: scopes("devices.control", "skills.run")}
	ag := toolbox.Caller{Kind: "agent", ID: "builtin", Label: "Agent", Can: scopes("devices.control", "skills.run")}
	for _, tc := range []struct {
		name   string
		caller toolbox.Caller
		chat   bool
		on     int
		args   string
		status string
		inside bool
		err    error
		says   []string
	}{
		{"mcp lease without work", a, false, 0, ``, runs.StatusDone, true, nil, nil},
		{"mcp lease named as work", a, false, 0, `,"work":"$W"`, runs.StatusDone, true, nil, nil},
		{"chat work holding the display", ag, true, 0, ``, runs.StatusDone, true, nil, nil},
		{"another display", a, false, 0, `,"display":1`, runs.StatusDone, false, nil, nil},
		{"mcp lease on display 1 without display", a, false, 1, ``, runs.StatusDone, true, nil, nil},
		{"named work on display 1 without display", a, false, 1, `,"work":"$W"`, runs.StatusDone, true, nil, nil},
		{"named work on another display", a, false, 0, `,"display":1,"work":"$W"`, "", false, agenttools.ErrInvalid, nil},
		{"another caller queues", b, false, 0, ``, runs.StatusTimedOut, false, nil, []string{"$W", "lease_release"}},
		{"another caller's work", b, false, 0, `,"work":"$W"`, "", false, work.ErrNotFound, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			st, err := store.Open(ctx, ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = st.Close() })
			m := slots.NewManager(nil, time.Now)
			m.DisplaysPresent([]int{0, 1})
			ws := work.New(work.Options{Slots: m})
			sk := skills.New(skills.MemoryRepo(time.Now), st.Q, runnertest.New(t), skills.Deps{}, time.Now)
			if _, err := sk.Save(ctx, "iki", scripthost.Files{"index.ts": `import { fn } from "popcan"
export const refresh = fn({ why: "refresh" }, () => 1)`}, "x", "Owner"); err != nil {
				t.Fatal(err)
			}
			rv, err := sk.Review(ctx, "iki")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := sk.Approve(ctx, "iki", []string{"refresh"}, rv.Shown); err != nil {
				t.Fatal(err)
			}
			rs := runs.New(st.Q, sk, time.Now, runs.Config{Leases: runLeases{ws}})
			rs.Start(ctx)
			t.Cleanup(func() { _ = rs.Close() })
			box, err := toolbox.Default(toolbox.Deps{Skills: sk, Runs: rs, Works: ws, Devices: fake.New(), Wait: 5 * time.Second})
			if err != nil {
				t.Fatal(err)
			}
			var held *work.Work
			if tc.chat {
				if held, err = ws.Begin(work.KindChat, "agent:builtin", "Chat", 0); err != nil {
					t.Fatal(err)
				}
				ctx = work.WithTurn(ctx, held)
				if err := ws.Acquire(ctx, held, work.Need{DisplaySet: true}, time.Second); err != nil {
					t.Fatal(err)
				}
			} else {
				got, err := call(t, box, a, "lease_request", fmt.Sprintf(`{"display":%d,"waitMs":1000}`, tc.on))
				if err != nil {
					t.Fatal(err)
				}
				if held, err = ws.Get(got["work"].(string), "token:tok_a"); err != nil {
					t.Fatal(err)
				}
			}
			args := strings.ReplaceAll(`{"ref":"iki#refresh"`+tc.args+`}`, "$W", held.ID)
			res, err := box.Call(ctx, tc.caller, "skills_call", json.RawMessage(args))
			if tc.err != nil {
				if !errors.Is(err, tc.err) {
					t.Fatal(err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var out struct{ Status, Work, Error string }
			_ = json.Unmarshal([]byte(res.Text), &out)
			if out.Status != tc.status || (out.Work == held.ID) != tc.inside || held.Ended() {
				t.Fatalf("%s: %+v", res.Text, held.ID)
			}
			if n, ok := ws.DisplayOf(held); tc.inside && (!ok || n != tc.on) {
				t.Fatalf("the run moved the caller's lease to display %d (held %v)", n, ok)
			}
			for _, s := range tc.says {
				if s = strings.ReplaceAll(s, "$W", held.ID); !strings.Contains(out.Error, s) {
					t.Fatalf("%q lacks %q", out.Error, s)
				}
			}
		})
	}
}

func TestDeviceArgumentOfOlderClients(t *testing.T) {
	t.Parallel()
	box, ws, dev := leaseBox(t)
	for _, tool := range box.List(owner, toolbox.GroupSkill) {
		sch, err := scripthost.ParseSchema(tool.Schema)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := sch.Properties["device"]; ok {
			t.Errorf("%s asks for a device", tool.Name)
		}
	}
	for _, args := range []string{`{"x":1,"y":1}`, `{"device":"pixel-1","x":1,"y":1}`, `{"device":null,"x":1,"y":1}`} {
		if _, err := call(t, box, owner, "device_tap", args); err != nil {
			t.Errorf("%s: %v", args, err)
		}
	}
	if len(dev.Log()) != 3 {
		t.Fatalf("%v", dev.Log())
	}
	for _, args := range []string{`{"device":7,"x":1,"y":1}`, `{"device":{"id":"phone"},"x":1,"y":1}`, `{"devices":"phone","x":1,"y":1}`} {
		if _, err := call(t, box, owner, "device_tap", args); !errors.Is(err, toolbox.ErrArgs) {
			t.Errorf("%s: %v", args, err)
		}
	}
	reader := toolbox.Caller{Kind: "token", ID: "tok_r", Can: scopes("devices.read")}
	if _, err := call(t, box, reader, "device_tap", `{"device":"pixel-1","x":1,"y":1}`); !errors.Is(err, toolbox.ErrDenied) {
		t.Fatalf("a device id went around the scope: %v", err)
	}
	a := toolbox.Caller{Kind: "token", ID: "tok_a", Can: scopes("devices.read", "devices.control")}
	got, err := call(t, box, a, "lease_request", `{"device":"pixel-1","waitMs":100}`)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := got["work"].(string)
	w, err := ws.Get(id, "token:tok_a")
	if err != nil {
		t.Fatal(err, got)
	}
	if n, ok := ws.DisplayOf(w); !ok || n != 0 {
		t.Fatalf("no lease on the main display: %+v", got)
	}
	for _, args := range []string{`{}`, `{"device":""}`, `{"device":null}`} {
		if _, err := call(t, box, a, "lease_request", args); !errors.Is(err, toolbox.ErrArgs) {
			t.Errorf("lease_request %s: %v", args, err)
		}
	}
}
