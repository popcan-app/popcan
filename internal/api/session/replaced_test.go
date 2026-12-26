package session_test

import (
	"database/sql"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/api/session"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestASignOutClosesAppsOfEverySignInOfTheBrowser(t *testing.T) {
	t.Parallel()
	for name, apps := range map[string]bool{"with server apps": true, "without": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := apitest.New(t)
			session.Register(e.API, e.Auth, nil, nil, nil)
			e.Start()
			e.Owner()
			ctx, q, first, now := t.Context(), e.Store.Q, e.Token, time.Now().Unix()
			if err := e.Auth.ChangePassword(ctx, "", first, "correct horse battery", "another horse battery"); err != nil {
				t.Fatal(err)
			}
			other, err := e.Auth.Login(ctx, "elsewhere", "another horse battery", "")
			if err != nil {
				t.Fatal(err)
			}
			opened := func(hash, token string) {
				if err := q.DoorSessionCreate(ctx, db.DoorSessionCreateParams{Hash: hash, App: "notes", OwnerSession: sql.NullString{String: auth.HashToken(token), Valid: true}, Now: now}); err != nil {
					t.Fatal(err)
				}
			}
			if apps {
				if err := q.ServerAppCreate(ctx, db.ServerAppCreateParams{ID: "notes", Title: "Notes", State: "running", Now: 1}); err != nil {
					t.Fatal(err)
				}
				opened("mine", first)
				opened("other", other)
			}
			jar, _ := cookiejar.New(nil)
			c := &http.Client{Jar: jar}
			do := func(method, path, body string, cookies ...*http.Cookie) {
				r, _ := http.NewRequestWithContext(ctx, method, e.Server.URL+path, strings.NewReader(body))
				r.Header.Set(api.CSRFHeader, "1")
				r.Header.Set("Content-Type", "application/json")
				for _, k := range cookies {
					r.AddCookie(k)
				}
				res, err := c.Do(r)
				if err != nil {
					t.Fatal(err)
				}
				_ = res.Body.Close()
				if res.StatusCode >= 300 {
					t.Fatal(method, path, res.StatusCode)
				}
			}
			do(http.MethodPost, "/api/v1/session/password", `{"password":"another horse battery"}`, &http.Cookie{Name: api.SessionCookie, Value: first})
			if _, err := e.Auth.Authenticate(ctx, first); (err == nil) == apps {
				t.Error("the sign-in that was replaced:", err)
			}
			has := func(hash string) bool {
				_, err := q.DoorSessionGet(ctx, db.DoorSessionGetParams{Hash: hash, App: "notes"})
				return err == nil
			}
			if apps && (!has("mine") || !has("other")) {
				t.Error("a new sign-in closed an app")
			}
			do(http.MethodDelete, "/api/v1/session", "")
			if has("mine") || apps && !has("other") {
				t.Error("after the sign-out:", has("mine"), has("other"))
			}
		})
	}
}
