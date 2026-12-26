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

func TestOnlyTheOwnerMovesThePhone(t *testing.T) {
	e, m := apitest.New(t), machinetest.NewMover()
	on, recent := false, error(nil)
	machines.RegisterMoves(e.API, m, func(context.Context) bool { return on }, func(context.Context) error { return recent })
	e.Start()
	owner := e.Owner()
	_, token, err := e.Auth.CreateAPIToken(t.Context(), "Claude", []string{"server.*"})
	if err != nil {
		t.Fatal(err)
	}
	do := func(as, method, path, body string, want int, says string) {
		t.Helper()
		e.Token = as
		if code, b := e.Do(method, "/api/v1/device/move"+path, body); code != want || !strings.Contains(b, says) {
			t.Errorf("%s %s: %d %s, want %d %s", method, path, code, b, want, says)
		}
	}
	const to = `{"machine":"m_attic"}`
	do(owner, http.MethodGet, "", "", http.StatusConflict, `"code":"off"`)
	do(owner, http.MethodPost, "", to, http.StatusConflict, `"code":"off"`)
	on = true
	for _, x := range [][2]string{{http.MethodGet, ""}, {http.MethodPost, ""}, {http.MethodPost, "/stop"}, {http.MethodPost, "/back"}} {
		body := ""
		if x[0] == http.MethodPost && x[1] == "" {
			body = to
		}
		do(token, x[0], x[1], body, http.StatusForbidden, "")
	}
	do(owner, http.MethodPost, "/back", "", http.StatusConflict, `"code":"way"`)
	do(owner, http.MethodPost, "", to, http.StatusOK, `"to":"m_attic"`)
	do(owner, http.MethodGet, "", "", http.StatusOK, `"status":"running"`)
	m.End("done", "")
	do(owner, http.MethodGet, "", "", http.StatusOK, `"back":{"machine":"`+machinetest.MainID)
	do(owner, http.MethodPost, "/back", "", http.StatusOK, `"to":"`+machinetest.MainID)
	do(owner, http.MethodPost, "/stop", "", http.StatusOK, `"stopping":true`)
	recent = huma.NewError(http.StatusPreconditionRequired, "sign in again")
	do(owner, http.MethodPost, "", to, http.StatusPreconditionRequired, "")
	do(owner, http.MethodPost, "/back", "", http.StatusPreconditionRequired, "")
	recent = nil
	do(owner, http.MethodPost, "/off", "", http.StatusConflict, `"code":"way"`)
	m.Ask()
	do(token, http.MethodPost, "/off", "", http.StatusForbidden, "")
	do(owner, http.MethodPost, "/off", "", http.StatusOK, `"status":"running"`)
	do(owner, http.MethodGet, "/m_attic/apps", "", http.StatusOK, `"fate":"off"`)
	do(token, http.MethodGet, "/m_attic/apps", "", http.StatusForbidden, "")
	do(token, http.MethodDelete, "/m_attic/phone", "", http.StatusForbidden, "")
	m.Lie(machines.PhoneOther{Machine: "m_attic", State: "stopped"})
	do(owner, http.MethodGet, "", "", http.StatusOK, `"others":[{"machine":"m_attic","known":false`)
	do(owner, http.MethodDelete, "/m_attic/phone", "", http.StatusNoContent, "")
	do(owner, http.MethodDelete, "/m_attic/phone", "", http.StatusNotFound, "")
	do(owner, http.MethodPut, "/m_attic/apps/org.example.game", "PK", http.StatusNoContent, "")
	do(owner, http.MethodPut, "/m_attic/apps/org.example.notes", "PK", http.StatusUnprocessableEntity, `"code":"file"`)
	do(token, http.MethodPut, "/m_attic/apps/org.example.game", "PK", http.StatusForbidden, "")
	on = false
	do(owner, http.MethodPut, "/m_attic/apps/org.example.game", "PK", http.StatusConflict, `"code":"off"`)
}
