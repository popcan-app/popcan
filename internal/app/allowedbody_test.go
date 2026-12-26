package app

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/contacts"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/serverapps"
)

func TestTheBodyTheOwnerSawIsTheOneThatRuns(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	e.asksFirst()
	e.set("agents.read", "all")
	e.set("contacts.access.token", contacts.LevelAll)
	id := map[string]string{}
	for _, name := range []string{"Anna", "Annie", "Ben"} {
		c, err := e.a.Surfaces.Contacts.Create(ctx, contacts.ContactInput{Name: name})
		if err != nil {
			t.Fatal(err)
		}
		id[name] = c.ID
	}
	_, token, _ := e.a.Auth.CreateAPIToken(ctx, "Claude", []string{"*"})
	_, other, _ := e.a.Auth.CreateAPIToken(ctx, "Another", []string{"*"})
	merge := func(who, body string) (int, string) {
		t.Helper()
		return e.do(who, http.MethodPost, "/api/v1/contacts-merge", body)
	}
	asked := func(who, body string) {
		t.Helper()
		before := len(e.waiting())
		if c, b := merge(who, body); c != http.StatusForbidden || !strings.Contains(b, "Inbox") || len(e.waiting()) != before+1 {
			t.Errorf("%s passes: %d %s", body, c, b)
		}
	}
	body := `{"keep":"` + id["Anna"] + `","drop":"` + id["Annie"] + `"}`
	asked(token, body)
	if it := e.answer(inbox.AllowOnce); !strings.Contains(it.Details, body) {
		t.Fatalf("the owner did not see the body: %q", it.Details)
	}
	asked(token, `{"keep":"`+id["Anna"]+`","drop":"`+id["Ben"]+`"}`)
	asked(token, body+" ")
	asked(other, body)
	if c, b := merge(token, body+strings.Repeat(" ", 8<<10)); c != http.StatusForbidden {
		t.Errorf("a body too long to be shown: %d %s", c, b)
	}
	if c, b := merge(token, body); c != http.StatusOK {
		t.Fatalf("the owner allowed it: %d %s", c, b)
	}
	if _, err := e.a.Surfaces.Contacts.Get(ctx, id["Annie"]); err == nil {
		t.Error("nothing was merged")
	}
	if _, err := e.a.Surfaces.Contacts.Get(ctx, id["Ben"]); err != nil {
		t.Error("the wrong one went", err)
	}
	if c, b := merge(token, body); c != http.StatusForbidden {
		t.Errorf("one yes counts twice: %d %s", c, b)
	}
}

func TestEveryStepWithABodyGetsIt(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.alone()
	e.set("agents.read", "all")
	e.set(serverapps.Setting, "true")
	_, token, _ := e.a.Auth.CreateAPIToken(t.Context(), "Claude", []string{"*"})
	param := regexp.MustCompile(`\{[^}]*\}`)
	found := 0
	for path, item := range e.a.API.API.OpenAPI().Paths {
		for method, op := range map[string]*huma.Operation{http.MethodPost: item.Post, http.MethodPut: item.Put, http.MethodPatch: item.Patch, http.MethodDelete: item.Delete} {
			if op == nil || op.RequestBody == nil {
				continue
			}
			if act, ok := agentpolicy.OfStep(op.OperationID); !ok || act == agentpolicy.Work || act == agentpolicy.OwnerOnly {
				continue
			}
			found++
			t.Log(op.OperationID)
			if c, b := e.do(token, method, param.ReplaceAllString(path, "x"), `{"unknown":1}`); c != http.StatusUnprocessableEntity || !strings.Contains(b, "unexpected property") {
				t.Errorf("%s: %d %s", op.OperationID, c, b)
			}
		}
	}
	if found < 2 {
		t.Errorf("only %d steps with a body", found)
	}
}
