package app

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/people"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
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

func TestAnAppWithOneWayBackIsOpenedAtItsKnownAddress(t *testing.T) {
	t.Parallel()
	d := withApp(t, withAppPorts(ports("0.0.0.0:8080", "0.0.0.0:8081")), "192.168.1.20:8080")
	d.turn(t, "true")
	d.setUp(homePanel, nil)
	ctx, q := t.Context(), d.a.Store.Q
	b, err := spec.Encode(spec.Plan{App: "notes", Title: "Notes", Web: &spec.Web{Service: "web", Port: 80, Path: "/", SignIn: spec.SignInPopcan}, OneSignIn: &spec.OneSignIn{Way: spec.WayOIDC, Back: []string{"/back"}, Form: "/signin", Fixed: true}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.a.Store.DB.ExecContext(ctx, "UPDATE server_app_plans SET plan = ? WHERE app = 'notes'", string(b)); err != nil {
		t.Fatal(err)
	}
	if _, err := d.a.Store.DB.ExecContext(ctx, "UPDATE server_apps SET port = ? WHERE id = 'notes'", config.FirstAppPort); err != nil {
		t.Fatal(err)
	}
	port := ":" + strconv.Itoa(config.FirstAppPort)
	leads := func(host string) string {
		r := httptest.NewRequest(http.MethodGet, "http://"+host+port+"/list?a=b", nil)
		r.Header.Set("Accept", "text/html")
		r.RemoteAddr = "192.168.1.7:50000"
		w := httptest.NewRecorder()
		d.a.theDoor().AtPort(config.FirstAppPort).ServeHTTP(w, r)
		return w.Result().Header.Get("Location")
	}
	if err := q.ServerAppSignInShut(ctx, db.ServerAppSignInShutParams{App: "notes", Now: 1, Form: "/signin"}); err != nil {
		t.Fatal(err)
	}
	if at := leads("popcan.local"); !strings.HasPrefix(at, "http://popcan.local:8080/open/notes?n=") {
		t.Error("moved while nobody is signed in by Popcan", at)
	}
	if _, err := q.ServerAppSignInOpen(ctx, db.ServerAppSignInOpenParams{App: "notes", Address: "http://192.168.1.20" + port, Now: 2}); err != nil {
		t.Fatal(err)
	}
	if at := leads("popcan.local"); at != "http://192.168.1.20"+port+"/list?a=b" {
		t.Error(at)
	}
	if at := leads("192.168.1.20"); !strings.HasPrefix(at, homePanel+"/open/notes?n=") {
		t.Error("a circle", at)
	}
}
