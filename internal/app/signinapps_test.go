package app

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/people"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestWhatAnAppHearsOfAPerson(t *testing.T) {
	t.Parallel()
	d := withApp(t, ports("0.0.0.0:8080", "0.0.0.0:8081"), "192.168.1.20:8080")
	d.turn(t, "true")
	owner := d.setUp(homePanel, nil).Cookies()[0]
	ctx, q, by := t.Context(), d.a.Store.Q, appSignIn{d.a}
	if _, err := by.SignInOf(ctx, "notes"); !errors.Is(err, oidc.ErrOff) {
		t.Error("an app that signs nobody in", err)
	}
	in, err := d.a.serverSide.people.Invite(ctx, people.PersonInput{Name: "María Example", Email: "maria@example.org"}, []string{"notes"})
	if err != nil {
		t.Fatal(err)
	}
	maria := oidc.Who{Person: in.Person.ID, Session: auth.HashToken("hers")}
	c, err := by.Claims(ctx, "notes", maria, false)
	if err != nil || c.Name != "María Example" || c.Login != "maria" || c.Mail == "maria@example.org" || c.UID == c.Login || c.Sub == "" {
		t.Errorf("%+v %v", c, err)
	}
	o, err := by.Claims(ctx, "notes", oidc.Who{Session: auth.HashToken(owner.Value)}, false)
	if err != nil || o.Name != ownersName || o.Login != "owner" || o.Sub == c.Sub {
		t.Errorf("%+v %v", o, err)
	}
	if err := by.May(ctx, "notes", maria); !errors.Is(err, oidc.ErrClosed) {
		t.Error("a session that is none", err)
	}
	now := time.Now().Unix()
	if err := q.PersonSessionCreate(ctx, db.PersonSessionCreateParams{TokenHash: maria.Session, Person: maria.Person, Now: now, ExpiresAt: now + 60}); err != nil {
		t.Fatal(err)
	}
	for name, w := range map[string]oidc.Who{"maria": maria, "the owner": {Session: auth.HashToken(owner.Value)}, "the arrangement": {}, "the arrangement for maria": {Person: maria.Person}} {
		if err := by.May(ctx, "notes", w); err != nil {
			t.Error(name, err)
		}
	}
	if err := q.PersonAppsClear(ctx, maria.Person); err != nil {
		t.Fatal(err)
	}
	if err := by.May(ctx, "notes", maria); !errors.Is(err, oidc.ErrClosed) {
		t.Error("without the right", err)
	}
	if err := by.May(ctx, "notes", oidc.Who{Person: "nobody"}); !errors.Is(err, oidc.ErrClosed) {
		t.Error("nobody", err)
	}
	if _, err := by.Claims(ctx, "notes", oidc.Who{Person: "nobody"}, true); !errors.Is(err, oidc.ErrClosed) {
		t.Error("nobody", err)
	}
	if res := d.ask(http.MethodGet, homePanel+"/api/v1/server-apps", "", map[string]string{"Authorization": "Bearer " + c.Sub}); res.StatusCode != http.StatusUnauthorized {
		t.Error("what an app knows opens the panel", res.StatusCode)
	}
}
