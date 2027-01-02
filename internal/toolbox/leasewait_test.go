package toolbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/work"
)

type front struct{ pkg string }

func (front) EnsureClone(context.Context, string, string) (int, error) { return 0, nil }
func (front) FreezeApp(context.Context, string, int, bool) error       { return nil }
func (front) Open(context.Context) (map[string][]int, error)           { return nil, nil }
func (front) Watched() []int                                           { return nil }
func (front) CloseApp(context.Context, string, int, []int) (string, error) {
	return "", slots.ErrCannot
}
func (f front) Shown(context.Context, int) (string, int, bool) { return f.pkg, 0, f.pkg != "" }

func ownerBox(t *testing.T, shown string) (*toolbox.Box, *slots.Manager, *work.Service) {
	t.Helper()
	m := slots.NewManager(made{}, time.Now)
	m.SetBudget(slots.DefaultProfile(0, 0))
	m.SetProfileOps(front{shown})
	m.DisplaysPresent([]int{0})
	ws := work.New(work.Options{Slots: m})
	box, err := toolbox.Default(toolbox.Deps{Works: ws})
	if err != nil {
		t.Fatal(err)
	}
	return box, m, ws
}

func leaser(id string) toolbox.Caller {
	return toolbox.Caller{Kind: "token", ID: id, Can: scopes("devices.read", "devices.control")}
}

func TestAWaitForTheOwnerSaysWhyAndADisplayOfItsOwnWorks(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, shown  string
		pin          bool
		reason, next string
	}{
		{"touched", "com.example.other", false, "The owner is using the main screen.", "own: true"},
		{"taken over", "", true, "The owner took over the main screen", "own: true"},
		{"the same app is open there", "com.example.app", false, "The owner is using the main screen.", "com.example.app is open on the main screen"},
	} {
		box, m, _ := ownerBox(t, c.shown)
		m.OwnerActivity()
		m.PinOwner(c.pin)
		q, err := call(t, box, leaser("tok_a"), "lease_request", `{"apps":["com.example.app"],"waitMs":10}`)
		if err != nil || q["queued"] != true {
			t.Fatalf("%s: %+v %v", c.name, q, err)
		}
		reason, _ := q["reason"].(string)
		next, _ := q["next"].(string)
		if !strings.HasPrefix(reason, c.reason) || !strings.Contains(next, c.next) {
			t.Errorf("%s: %q %q", c.name, reason, next)
		}
		if free, bounded := q["freeInMs"].(float64); bounded == c.pin || free > 120_000 {
			t.Errorf("%s: free in %v", c.name, free)
		}
		got, err := call(t, box, leaser("tok_a"), "lease_request", `{"work":"`+q["work"].(string)+`","own":true,"apps":["com.example.app"],"waitMs":1000}`)
		if err != nil || got["leases"] == nil {
			t.Fatalf("%s: own is not granted: %+v %v", c.name, got, err)
		}
		if l := got["leases"].([]any)[0].(map[string]any); l["display"].(float64) != 4 {
			t.Errorf("%s: %+v", c.name, l)
		}
	}
}

func TestOwnIsNotOfferedWhileAnotherWorkHoldsTheApp(t *testing.T) {
	t.Parallel()
	box, _, _ := ownerBox(t, "")
	if _, err := call(t, box, leaser("tok_a"), "lease_request", `{"apps":["com.example.app"],"waitMs":1000}`); err != nil {
		t.Fatal(err)
	}
	for i, c := range []struct {
		args string
		own  bool
	}{{`{"apps":["com.example.app"],"waitMs":10}`, false}, {`{"display":0,"waitMs":10}`, true}, {`{"own":true,"apps":["com.example.app"],"waitMs":10}`, false}} {
		q, err := call(t, box, leaser("tok_b"+string(rune('0'+i))), "lease_request", c.args)
		if err != nil || q["queued"] != true || q["reason"] == nil {
			t.Fatalf("%s: %+v %v", c.args, q, err)
		}
		if s, _ := q["next"].(string); strings.Contains(s, "own: true") != c.own {
			t.Errorf("%s: %q", c.args, s)
		}
	}
}

func TestReleasingAnEndedWorkSaysThatNothingHappened(t *testing.T) {
	t.Parallel()
	box, _, ws := ownerBox(t, "")
	got, err := call(t, box, leaser("tok_a"), "lease_request", `{"display":0,"waitMs":1000}`)
	if err != nil {
		t.Fatal(err)
	}
	id := `{"work":"` + got["work"].(string) + `"}`
	for _, want := range []bool{true, false} {
		if out, err := call(t, box, leaser("tok_a"), "lease_release", id); err != nil || out["released"] != want || (out["note"] == nil) != want {
			t.Fatalf("%+v %v", out, err)
		}
	}

	agent := toolbox.Caller{Kind: "agent", ID: "builtin", Can: scopes("devices.read", "devices.control")}
	old, _ := ws.Begin(work.KindChat, "agent:builtin", "Chat", 0)
	ws.End(old)
	w, _ := ws.Begin(work.KindChat, "agent:builtin", "Chat", 0)
	ctx := work.WithTurn(t.Context(), w)
	if err := ws.Acquire(ctx, w, work.Need{DisplaySet: true}, time.Second); err != nil {
		t.Fatal(err)
	}
	res, err := box.Call(ctx, agent, "lease_release", json.RawMessage(`{"work":"`+old.ID+`"}`))
	if _, held := ws.DisplayOf(w); err != nil || !held || !strings.Contains(res.Text, `"released":false`) || !strings.Contains(res.Text, w.ID) {
		t.Fatalf("%s %v", res.Text, err)
	}
	res, err = box.Call(ctx, agent, "lease_release", nil)
	if _, held := ws.DisplayOf(w); err != nil || held || !strings.Contains(res.Text, `"released":true`) {
		t.Fatalf("%s %v", res.Text, err)
	}
}

func TestACallWithoutAWorkPromisesNoPlace(t *testing.T) {
	t.Parallel()
	var q *work.Queued
	m := slots.NewManager(made{}, time.Now)
	m.SetBudget(slots.DefaultProfile(0, 0))
	m.DisplaysPresent([]int{0})
	m.OwnerActivity()
	ws := work.New(work.Options{Slots: m})
	w, err := ws.Begin(work.KindMCP, "token:tok_a", "A", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.Acquire(t.Context(), w, work.Need{DisplaySet: true}, 0); !errors.As(err, &q) || q.Work != w.ID {
		t.Fatal(err)
	}
	q.Once()
	if q.Work != "" || !strings.Contains(q.Next, "no place") || !strings.Contains(q.Next, "own: true") {
		t.Fatalf("%+v", q)
	}
}
