package toolbox_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/vault"
)

type signInPhone struct {
	typed  []string
	refuse string
}

func (*signInPhone) App(context.Context, string) (string, []string, error) {
	return "Shop", []string{"ab"}, nil
}

func (p *signInPhone) Type(_ context.Context, t signin.Typing) (bool, error) {
	if p.refuse != "" {
		return false, signin.Refuse("%s", p.refuse)
	}
	v, err := t.Value()
	p.typed = append(p.typed, v)
	return true, err
}

func signInBox(t testing.TB) (*toolbox.Box, *signin.Service, *signInPhone) {
	t.Helper()
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	log := store.NopLogger()
	ph := &signInPhone{}
	mask := signin.NewMask(time.Now)
	svc := signin.New(signin.Deps{
		Q: st.Q, Stash: vault.New(st, vault.NewKeyring(vault.KeyPath(t.TempDir())), time.Now, func(string) string { return "" }), Inbox: inbox.New(st.Q, time.Now, log),
		Phone: ph, Mask: mask, Now: time.Now, Log: log,
	})
	box, err := toolbox.Default(toolbox.Deps{SignIn: svc, Mask: mask})
	if err != nil {
		t.Fatal(err)
	}
	return box, svc, ph
}

func tokenCaller(id string) toolbox.Caller {
	return toolbox.Caller{Kind: "token", ID: id, Label: "Claude", Can: scopes("devices.control")}
}

func signInCall(t *testing.T, box *toolbox.Box, c toolbox.Caller, tool, args string) map[string]any {
	t.Helper()
	res, err := box.Call(toolbox.WithOrigin(t.Context(), "https://phone.example"), c, tool, json.RawMessage(args))
	if err != nil {
		return map[string]any{"error": toolbox.Message(err)}
	}
	out := map[string]any{}
	if err := json.Unmarshal([]byte(res.Text), &out); err != nil {
		t.Fatalf("%s: %s", tool, res.Text)
	}
	return out
}

func TestSignInWithoutCards(t *testing.T) {
	t.Parallel()
	box, svc, ph := signInBox(t)
	a, b := tokenCaller("a"), tokenCaller("b")
	for _, tl := range box.List(a) {
		if tl.Name == "credentials_answer" {
			t.Fatal("models see the card's tool")
		}
	}
	got := signInCall(t, box, a, "credentials_request", `{"app":"com.example.shop","fields":["login","password"],"reason":"To read your orders"}`)
	id, _ := got["id"].(string)
	if got["status"] != "pending" || got["link"] != "https://phone.example/sign-in/"+id || got["reference"] != nil || !strings.Contains(got["next"].(string), "link") || !strings.Contains(got["next"].(string), "credentials_wait") {
		t.Fatalf("%+v", got)
	}
	if got := signInCall(t, box, a, "credentials_wait", `{"id":"`+id+`","waitMs":0}`); got["status"] != "pending" {
		t.Fatalf("%+v", got)
	}
	if got := signInCall(t, box, b, "credentials_wait", `{"id":"`+id+`","waitMs":0}`); got["error"] == nil {
		t.Fatalf("another client waits for it: %+v", got)
	}
	tk, err := svc.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	code := svc.Code(t.Context(), tk)
	if got := signInCall(t, box, b, "credentials_answer", `{"id":"`+id+`","code":"`+code+`","deny":true}`); got["error"] == nil {
		t.Fatalf("another client answered it: %+v", got)
	}
	if _, err := svc.Answer(t.Context(), id, code, signin.Answer{Values: map[string]string{"login": "kim@example.com", "password": "correct-horse"}, Save: true}); err != nil {
		t.Fatal(err)
	}
	got = signInCall(t, box, a, "credentials_wait", `{"id":"`+id+`"}`)
	ref, _ := got["reference"].(string)
	if got["status"] != "answered" || !strings.HasPrefix(ref, "stash:") {
		t.Fatalf("%+v", got)
	}
	fill := `{"reference":"` + ref + `","field":"password"}`
	if got := signInCall(t, box, a, "device_fill_secret", fill); got["ok"] != true || got["note"] == nil || len(ph.typed) != 1 {
		t.Fatalf("%+v", got)
	}
	if got := signInCall(t, box, b, "device_fill_secret", fill); got["error"] == nil || len(ph.typed) != 1 {
		t.Fatalf("another client typed it: %+v", got)
	}
	ph.refuse = "com.example.evil covers the field"
	if got := signInCall(t, box, a, "device_fill_secret", fill); got["error"] != "nothing was typed: com.example.evil covers the field" {
		t.Fatalf("%+v", got)
	}

	b.Unattended = true
	got = signInCall(t, box, b, "credentials_request", `{"site":"shop.example","fields":["password"],"reason":"To read"}`)
	start := time.Now()
	if got["status"] != toolbox.WaitingOwner || signInCall(t, box, b, "credentials_wait", `{"id":"`+got["id"].(string)+`","waitMs":170000}`)["status"] != toolbox.WaitingOwner || time.Since(start) > 10*time.Second {
		t.Fatalf("%+v", got)
	}
}

func TestSignInNeedsDeviceControl(t *testing.T) {
	t.Parallel()
	box, _, _ := signInBox(t)
	c := toolbox.Caller{Kind: "token", ID: "r", Can: scopes("devices.read")}
	for tool, args := range map[string]string{
		"credentials_request": `{"site":"shop.example","fields":["password"],"reason":"x"}`, "credentials_wait": `{"id":"x"}`,
		"credentials_answer": `{"id":"x","code":"y"}`, "device_fill_secret": `{"reference":"stash:x","field":"password"}`,
	} {
		if _, err := box.Call(t.Context(), c, tool, json.RawMessage(args)); err == nil {
			t.Errorf("%s works without devices.control", tool)
		}
	}
}

func FuzzCardAnswer(f *testing.F) {
	box, svc, _ := signInBox(f)
	c := tokenCaller("a")
	res, err := box.Call(context.Background(), c, "credentials_request", json.RawMessage(`{"site":"shop.example","fields":["password"],"reason":"To read"}`))
	if err != nil {
		f.Fatal(err)
	}
	var asked struct{ ID string }
	_ = json.Unmarshal([]byte(res.Text), &asked)
	tk, err := svc.Get(context.Background(), asked.ID)
	if err != nil {
		f.Fatal(err)
	}
	code := svc.Code(context.Background(), tk)
	f.Add("BAAA", "AAAA", "", true)
	f.Add("", "", "hunter2-plain", true)
	f.Add("hunter2-plain", "hunter2-plain", "", false)
	f.Fuzz(func(t *testing.T, enc, ct, plain string, known bool) {
		args := map[string]any{"id": asked.ID, "code": code, "enc": enc, "ciphertext": ct}
		if !known {
			args["code"] = "wrong"
		}
		if plain != "" {
			args["values"] = map[string]string{"password": plain}
		}
		b, _ := json.Marshal(args)
		_, err := box.Call(context.Background(), c, "credentials_answer", b)
		if err == nil {
			t.Fatal("an answer that is not sealed for this request was taken")
		}
		for _, v := range []string{enc, ct, plain} {
			if len(v) > 12 && strings.Contains(toolbox.Message(err), v) {
				t.Fatalf("the error repeats what was sent: %s", toolbox.Message(err))
			}
		}
		if got, err := svc.Get(context.Background(), asked.ID); err != nil || got.Status != signin.StatusPending {
			t.Fatalf("%+v %v", got, err)
		}
	})
}

func TestFillingAfterTheOwnerSignedInOnThePhoneSaysSo(t *testing.T) {
	t.Parallel()
	box, svc, ph := signInBox(t)
	a := tokenCaller("a")
	id, _ := signInCall(t, box, a, "credentials_request", `{"app":"com.example.shop","fields":["login","password"],"reason":"To read your orders"}`)["id"].(string)
	tk, err := svc.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if tk, err = svc.Answer(t.Context(), id, svc.Code(t.Context(), tk), signin.Answer{SignedIn: true}); err != nil {
		t.Fatal(err)
	}
	got := signInCall(t, box, a, "device_fill_secret", `{"reference":"`+tk.Reference+`","field":"password"}`)
	if got["ok"] != true || got["byOwner"] != true || got["typed"] != false || !strings.Contains(got["note"].(string), "nothing to type") || len(ph.typed) != 0 {
		t.Fatalf("%+v", got)
	}
}
