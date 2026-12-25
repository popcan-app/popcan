package machines_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

func TestTheRightsOfMachines(t *testing.T) {
	t.Parallel()
	e, f := apitest.New(t), machinetest.NewService()
	on, recent := false, error(nil)
	machines.Register(e.API, f, func(context.Context) bool { return on }, func(context.Context) error { return recent })
	e.Start()
	owner := e.Owner()
	_, token, err := e.Auth.CreateAPIToken(t.Context(), "Claude", []string{"server.*"})
	if err != nil {
		t.Fatal(err)
	}
	do := func(as, method, path, body string, want int, says string) string {
		t.Helper()
		e.Token = as
		code, b := e.Do(method, path, body)
		if code != want || !strings.Contains(b, says) {
			t.Errorf("%s %s: %d %s, want %d %s", method, path, code, b, want, says)
		}
		return b
	}
	const all, codes, place, logins = "/api/v1/machines", "/api/v1/machine-codes", "/api/v1/device/place", "/api/v1/device/logins"
	for _, who := range []string{owner, token} {
		do(who, http.MethodGet, all, "", http.StatusConflict, `"code":"off"`)
	}
	do("", http.MethodGet, all, "", http.StatusUnauthorized, "")
	do("", http.MethodGet, wire.HelloPath, "", http.StatusConflict, `"code":"off"`)
	on = true

	do("", http.MethodGet, wire.HelloPath, "", http.StatusNotFound, "")
	var c machines.NewCode
	if err := json.Unmarshal([]byte(do(owner, http.MethodPost, codes, "", http.StatusOK, "popcan-join")), &c); err != nil {
		t.Fatal(err)
	}
	var h wire.Hello
	if err := wire.Decode(strings.NewReader(do("", http.MethodGet, wire.HelloPath, "", http.StatusOK, "")), wire.MaxMessage, &h); err != nil {
		t.Errorf("a machine that joins cannot read this: %v", err)
	}
	do(owner, http.MethodGet, codes+"/"+c.ID, "", http.StatusOK, `"state":"open"`)
	id := f.Joins(c.ID, "Attic")
	do(owner, http.MethodGet, codes+"/"+c.ID, "", http.StatusOK, `"state":"used"`)
	do(owner, http.MethodDelete, codes+"/"+c.ID, "", http.StatusNotFound, "")

	const from = "203.0.113.40"
	at := all + "/" + id
	do(owner, http.MethodGet, all, "", http.StatusOK, from)
	do(owner, http.MethodGet, at, "", http.StatusOK, "binder is there")
	for _, path := range []string{all, at} {
		if b := do(token, http.MethodGet, path, "", http.StatusOK, "Attic"); strings.Contains(b, from) || strings.Contains(b, "binder is there") {
			t.Errorf("a token reads %s", b)
		}
	}
	for _, x := range [][3]string{
		{http.MethodGet, at + "/uses"},
		{http.MethodPatch, at, `{"name":"Cellar"}`},
		{http.MethodPut, at + "/exit", `{"on":true}`},
		{http.MethodPost, at + "/check"},
		{http.MethodPost, at + "/update"},
		{http.MethodDelete, at},
		{http.MethodPost, codes},
		{http.MethodGet, codes + "/" + c.ID},
		{http.MethodDelete, codes + "/" + c.ID},
		{http.MethodGet, place},
		{http.MethodPut, place, `{"machine":"` + id + `"}`},
		{http.MethodGet, logins},
		{http.MethodPut, logins, `{"on":true}`},
	} {
		do(token, x[0], x[1], x[2], http.StatusForbidden, "")
	}
	recent = errors.New("sign in again")
	for _, x := range [][3]string{
		{http.MethodPut, at + "/exit", `{"on":true}`},
		{http.MethodDelete, at},
		{http.MethodPost, codes},
		{http.MethodPut, place, `{"machine":"` + id + `"}`},
		{http.MethodPut, logins, `{"on":true}`},
	} {
		do(owner, x[0], x[1], x[2], http.StatusInternalServerError, "")
	}
	do(owner, http.MethodPatch, at, `{"name":"Cellar"}`, http.StatusOK, `"name":"Cellar"`)
	recent = nil

	do(owner, http.MethodPut, at+"/exit", `{"on":true}`, http.StatusOK, `"exit":true`)
	do(owner, http.MethodPut, place, `{"machine":"`+id+`"}`, http.StatusConflict, `"code":"phone"`)
	f.SetMade(false)
	do(owner, http.MethodPut, place, `{"machine":"`+id+`"}`, http.StatusOK, `"machine":"`+id+`"`)
	f.SetUses(id, machines.Use{Kind: machines.UsePhone, ID: "phone"})
	do(owner, http.MethodGet, at+"/uses", "", http.StatusOK, `"kind":"phone"`)
	do(owner, http.MethodDelete, at, "", http.StatusConflict, `"code":"used"`)
	do(owner, http.MethodDelete, all+"/"+machinetest.MainID+"?lost=true", "", http.StatusConflict, `"code":"main"`)
	f.Set(id, func(d *machines.ServerDetail) { d.State, d.Since = machines.Away, 1 })
	do(owner, http.MethodPost, at+"/check", "", http.StatusServiceUnavailable, `"code":"away"`)
	do(owner, http.MethodDelete, at+"?lost=true", "", http.StatusOK, `"state":"leaving"`)
	do(owner, http.MethodGet, at, "", http.StatusNotFound, "")
}

func TestThePartIsOffWithoutAService(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	machines.Register(e.API, nil, func(context.Context) bool { return true }, func(context.Context) error { return nil })
	e.Start()
	e.Token = e.Owner()
	if code, b := e.Do(http.MethodGet, "/api/v1/machines", ""); code != http.StatusConflict || !strings.Contains(b, `"code":"off"`) {
		t.Fatal(code, b)
	}
}

func TestTheFakeOfTheLines(t *testing.T) {
	t.Parallel()
	ctx, l := t.Context(), machinetest.NewLines()
	if s, err := l.Site(ctx); err != nil || s.Machine != "" {
		t.Fatal(s, err)
	}
	changed := l.Changed()
	l.SetSite(machines.Site{Machine: "m_1"}, false)
	<-changed
	if s, err := l.Site(ctx); !errors.Is(err, machines.ErrNetworks) || s.Machine != "m_1" {
		t.Fatal(s, err)
	}
	l.SetExits(machines.Exit{Machine: "m_2"}, machines.Exit{Machine: "m_3", Away: true})
	l.Public = func(context.Context, string, netip.AddrPort) (net.Conn, error) {
		c, _ := net.Pipe()
		return c, nil
	}
	to := netip.MustParseAddrPort("198.51.100.1:443")
	if c, err := l.DialExit(ctx, "m_2", to); err != nil || c.Close() != nil {
		t.Fatal(err)
	}
	if _, err := l.DialExit(ctx, "m_3", to); !errors.Is(err, wire.ErrAway) {
		t.Fatal(err)
	}
	if _, err := l.DialExit(ctx, "m_4", to); !errors.Is(err, machines.ErrNotFound) {
		t.Fatal(err)
	}
	ln, err := l.Egress(ctx)
	if err != nil {
		t.Fatal(err)
	}
	came := make(chan error, 1)
	go func() {
		c, err := ln.Accept()
		if err == nil {
			_, err = c.Write([]byte("x"))
		}
		came <- err
	}()
	c, err := l.Sidecar(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(<-came, ln.Close()); err != nil {
		t.Fatal(err)
	}
	if _, err := ln.Accept(); !errors.Is(err, net.ErrClosed) {
		t.Fatal(err)
	}
}
