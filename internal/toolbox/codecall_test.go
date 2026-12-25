package toolbox_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/calls"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/signals"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/vault"
	"github.com/popcan-app/popcan/internal/work"
)

type waitingCalls struct {
	toolbox.Calls
	in  []calls.WaitInput
	who []calls.ForTask
}

func (w *waitingCalls) WaitForTask(_ context.Context, in calls.WaitInput, who calls.ForTask) (calls.CallWait, string, error) {
	w.in, w.who = append(w.in, in), append(w.who, who)
	number := "+15550100"
	if in.Line == "tl_office" {
		number = ""
	}
	return calls.CallWait{ID: "cw_1", Until: time.Now().Add(time.Minute).UnixMilli()}, number, nil
}

func TestAWaitForACallNeedsTheOwnersSignIn(t *testing.T) {
	t.Parallel()
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	log := store.NopLogger()
	mask := signin.NewMask(time.Now)
	svc := signin.New(signin.Deps{
		Q: st.Q, Stash: vault.New(st, vault.NewKeyring(vault.KeyPath(t.TempDir())), time.Now, func(string) string { return "" }), Inbox: inbox.New(st.Q, time.Now, log),
		Phone: &signInPhone{}, Mask: mask, Now: time.Now, Log: log,
	})
	ws := work.New(work.Options{Slots: slots.NewManager(nil, time.Now)})
	lines := &waitingCalls{}
	box, err := toolbox.Default(toolbox.Deps{
		Works: ws, SignIn: svc, Mask: mask, Calls: lines, Signals: signals.New(signals.Options{Store: st, Works: ws}),
		CodeAccess: func(_ context.Context, c toolbox.Caller) signals.Access {
			return signals.Access{Mail: c.ID != "nocodes"}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	can := scopes("codes.read", "devices.control")
	chat := toolbox.Caller{Kind: "agent", ID: "agent", Can: can}
	ask := func(c toolbox.Caller) string {
		return signInCall(t, box, c, "credentials_request", `{"site":"shop.example","fields":["login","password"],"reason":"To order"}`)["id"].(string)
	}
	approve := func(id string) {
		tk, err := svc.Get(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Answer(t.Context(), id, svc.Code(t.Context(), tk), signin.Answer{Values: map[string]string{"login": "kim@example.com", "password": "correct horse"}, Save: true}); err != nil {
			t.Fatal(err)
		}
	}
	id := ask(chat)
	args := `{"signIn":"` + id + `","mode":"number"}`
	if _, err := call(t, box, chat, "codes_call", args); !errors.Is(err, toolbox.ErrCallWait) {
		t.Fatalf("before the owner answered: %v", err)
	}
	approve(id)
	got, err := call(t, box, chat, "codes_call", args)
	if err != nil || got["number"] != "+15550100" || got["id"] != "cw_1" {
		t.Fatalf("%v %v", got, err)
	}
	got, err = call(t, box, chat, "codes_call", `{"signIn":"`+id+`","mode":"voice","line":"tl_office"}`)
	if _, has := got["number"]; err != nil || has || strings.Contains(got["next"].(string), "Give the site this number") {
		t.Fatalf("a line without an outside number: %v %v", got, err)
	}
	if lines.who[0].Work == "" || lines.who[0].Site != "shop.example" || lines.in[0].Mode != "number" {
		t.Fatalf("%+v %+v", lines.who, lines.in)
	}
	for name, c := range map[string]toolbox.Caller{
		"a token":            {Kind: "token", ID: "tok_1", Can: can},
		"a client":           {Kind: "owner", ID: "owner", Client: "Desktop", Can: can},
		"no right to codes":  {Kind: "agent", ID: "nocodes", Can: can},
		"another agent's id": {Kind: "agent", ID: "other", Can: can},
	} {
		_, err := call(t, box, c, "codes_call", args)
		if !errors.Is(err, signals.ErrDenied) && !errors.Is(err, toolbox.ErrCallWait) {
			t.Errorf("%s: %v", name, err)
		}
	}
	tok := toolbox.Caller{Kind: "token", ID: "tok_2", Can: can}
	own := ask(tok)
	approve(own)
	if _, err := call(t, box, tok, "codes_call", `{"signIn":"`+own+`","mode":"number"}`); !errors.Is(err, signals.ErrDenied) {
		t.Errorf("a token with an answered request: %v", err)
	}
	if len(lines.in) != 2 {
		t.Fatalf("%+v", lines.in)
	}
}
