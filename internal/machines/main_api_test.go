package machines_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
)

func TestOnlyTheOwnerMovesPopcan(t *testing.T) {
	e, m, k := apitest.New(t), machinetest.NewMainMover(), machinetest.NewMainTaker()
	on, recent := false, error(nil)
	machines.RegisterMain(e.API, m, k, func(context.Context) bool { return on }, func(context.Context) error { return recent })
	e.Start()
	owner := e.Owner()
	_, token, err := e.Auth.CreateAPIToken(t.Context(), "Claude", []string{"server.*"})
	if err != nil {
		t.Fatal(err)
	}
	do := func(as, method, path, body string, want int, says string) {
		t.Helper()
		e.Token = as
		if code, b := e.Do(method, "/api/v1/main-server"+path, body); code != want || !strings.Contains(b, says) {
			t.Errorf("%s %s: %d %s, want %d %s", method, path, code, b, want, says)
		}
	}
	all := []struct {
		method, path, body string
		recent             bool
	}{
		{http.MethodGet, "/move", "", false},
		{http.MethodPost, "/move", `{"machine":"m_attic","keep":true}`, true},
		{http.MethodPost, "/move/stop", "", false},
		{http.MethodPost, "/move/back", "", true},
		{http.MethodPost, "/move/clear", "", true},
		{http.MethodGet, "/taking", "", false},
		{http.MethodPost, "/taking", `{"off":true}`, true},
		{http.MethodPost, "/taking/leave", "", true},
		{http.MethodPost, "/taking/things", `{"machine":"m_attic","kind":"app","id":"notes","take":true}`, true},
		{http.MethodGet, "/taking/apps/m_attic/notes", "", false},
	}
	for _, x := range all {
		do(owner, x.method, x.path, x.body, http.StatusConflict, `"code":"off"`)
	}
	do("", http.MethodGet, "/aside", "", http.StatusConflict, `"code":"off"`)
	on = true
	for _, x := range all {
		do(token, x.method, x.path, x.body, http.StatusForbidden, "")
	}
	recent = huma.NewError(http.StatusPreconditionRequired, "sign in again")
	for _, x := range all {
		if x.recent {
			do(owner, x.method, x.path, x.body, http.StatusPreconditionRequired, "")
		}
	}
	recent = nil
	do("", http.MethodGet, "/aside", "", http.StatusOK, `"state":"main"`)

	do(owner, http.MethodPost, "/move/stop", "", http.StatusConflict, `"code":"way"`)
	do(owner, http.MethodPost, "/move/clear", "", http.StatusConflict, `"code":"way"`)
	do(owner, http.MethodPost, "/move", `{"machine":"m_attic","keep":true}`, http.StatusOK, `"step":"check"`)
	do(owner, http.MethodPost, "/move", `{"machine":"m_attic","keep":true}`, http.StatusConflict, `"code":"main-moves"`)
	m.Reach(machines.MainSwitches)
	do(owner, http.MethodPost, "/move/stop", "", http.StatusConflict, `"code":"way"`)
	m.End("done", "")
	do(owner, http.MethodGet, "/move", "", http.StatusOK, `"before":{"machine":"`+machinetest.MainID)
	do(owner, http.MethodPost, "/move/clear", "", http.StatusNoContent, "")
	do(owner, http.MethodPost, "/move/back", "", http.StatusConflict, `"code":"way"`)

	do(owner, http.MethodGet, "/taking", "", http.StatusOK, `"state":"none"`)
	k.Find(machines.MainFound{Machine: "m_attic", State: "here"}, machines.MainFinding{Machine: "m_attic", Kind: "app", ID: "notes", Fate: "unknown"})
	do(owner, http.MethodPost, "/taking", `{"off":false}`, http.StatusUnprocessableEntity, `"code":"word"`)
	do(owner, http.MethodPost, "/taking/things", all[8].body, http.StatusConflict, `"code":"taking"`)
	do(owner, http.MethodGet, "/taking/apps/m_attic/notes", "", http.StatusOK, `"wishes":[`)
	do(owner, http.MethodGet, "/taking/apps/m_attic/none", "", http.StatusNotFound, "")
	k.Find(machines.MainFound{Machine: "m_shed", State: "refuses", Code: "term"})
	do(owner, http.MethodPost, "/taking", `{"off":true}`, http.StatusConflict, `"code":"later"`)
	do(owner, http.MethodPost, "/taking", `{"off":true,"again":true}`, http.StatusOK, `"state":"take`)
	do(owner, http.MethodPost, "/taking/things", all[8].body, http.StatusOK, `"answer":"take"`)
	do(owner, http.MethodPost, "/taking/things", `{"machine":"m_attic","kind":"app","id":"none","take":true}`, http.StatusNotFound, "")
}
