package toolbox_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/signals"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/work"
)

func codesBox(t *testing.T) (*toolbox.Box, *signals.Service) {
	t.Helper()
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	m := slots.NewManager(nil, time.Now)
	ws := work.New(work.Options{Slots: m})
	sig := signals.New(signals.Options{Store: st, Works: ws})
	box, err := toolbox.Default(toolbox.Deps{Works: ws, Signals: sig, CodeAccess: func(_ context.Context, c toolbox.Caller) signals.Access {
		if c.Kind == "owner" || c.Can("numbers.read") {
			return signals.Access{SMS: true}
		}
		return signals.Access{}
	}})
	if err != nil {
		t.Fatal(err)
	}
	return box, sig
}

func TestCodesWaitClaimsForTheLeasedLine(t *testing.T) {
	t.Parallel()
	box, sig := codesBox(t)
	a := toolbox.Caller{Kind: "token", ID: "tok_a", Can: scopes("codes.read", "numbers.read", "devices.control", "devices.read")}
	b := toolbox.Caller{Kind: "token", ID: "tok_b", Can: scopes("codes.read", "numbers.read", "devices.control", "devices.read")}
	got, err := call(t, box, a, "lease_request", `{"resources":["line:+15550100"]}`)
	if err != nil {
		t.Fatal(err)
	}
	wa := got["work"].(string)
	got, err = call(t, box, b, "lease_request", `{"resources":["line:+15550199"]}`)
	if err != nil {
		t.Fatal(err)
	}
	wb := got["work"].(string)
	sig.FromSMS(context.Background(), signals.SMS{ID: "ts_1", Line: "tl_1", Number: "+15550100", From: "Greenleaf", Text: "code 482913", Code: "482913"})
	if got, err := call(t, box, b, "codes_wait", `{"work":"`+wb+`","timeoutMs":0}`); err != nil || got["timeout"] != true {
		t.Fatalf("other work: %v %v", got, err)
	}
	if _, err := call(t, box, b, "codes_wait", `{"work":"`+wa+`","timeoutMs":0}`); !errors.Is(err, work.ErrNotFound) {
		t.Fatalf("named another caller's work: %v", err)
	}
	got, err = call(t, box, a, "codes_wait", `{"work":"`+wa+`","channel":"sms","timeoutMs":0}`)
	if err != nil || got["code"] != "482913" || got["claimed"] != true {
		t.Fatalf("%v %v", got, err)
	}
	got, err = call(t, box, a, "codes_list", `{"work":"`+wa+`"}`)
	if err != nil || len(got["items"].([]any)) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := call(t, box, toolbox.Caller{Kind: "token", ID: "tok_c", Can: scopes("codes.read")}, "codes_wait", `{"timeoutMs":0}`); !errors.Is(err, signals.ErrDenied) {
		t.Fatalf("caller without access: %v", err)
	}
	if _, err := call(t, box, toolbox.Caller{Kind: "token", ID: "tok_d", Can: scopes("numbers.read")}, "codes_wait", `{"timeoutMs":0}`); !errors.Is(err, toolbox.ErrDenied) {
		t.Fatalf("caller without the scope: %v", err)
	}
}

func TestSkillWorkToolsAreListedOnlyInTheirGroup(t *testing.T) {
	t.Parallel()
	box, _ := codesBox(t)
	names := func(c toolbox.Caller, groups ...string) []string {
		var out []string
		for _, tl := range box.List(c, groups...) {
			out = append(out, tl.Name)
		}
		return out
	}
	base := names(owner)
	if !slices.Contains(base, "codes_wait") || slices.Contains(base, "codes_list") {
		t.Fatalf("base %v", base)
	}
	if !slices.Contains(names(owner, toolbox.GroupSkill), "codes_list") {
		t.Fatal("group not listed")
	}
}

func TestCodesWaitSaysThatTheOwnerStoppedTheCall(t *testing.T) {
	t.Parallel()
	box, sig := codesBox(t)
	a := toolbox.Caller{Kind: "token", ID: "tok_a", Can: scopes("codes.read", "numbers.read", "devices.control", "devices.read")}
	got, err := call(t, box, a, "lease_request", `{"resources":["line:+15550100"]}`)
	if err != nil {
		t.Fatal(err)
	}
	id := got["work"].(string)
	sig.CallStopped(id, true)
	got, err = call(t, box, a, "codes_wait", `{"work":"`+id+`"}`)
	if err != nil || got["stopped"] != true || got["timeout"] != nil || got["next"] == "" {
		t.Fatalf("%v %v", got, err)
	}
}
