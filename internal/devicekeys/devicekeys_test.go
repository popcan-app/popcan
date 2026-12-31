package devicekeys_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/devicekeys"
	"github.com/popcan-app/popcan/internal/mcpservices"
	"github.com/popcan-app/popcan/internal/store/db"
)

type apps struct{}

func (apps) ForKeys(_ context.Context, app string) (devicekeys.AppFacts, error) {
	if app == "worker" {
		return devicekeys.AppFacts{}, devicekeys.ErrNotFound
	}
	return devicekeys.AppFacts{Address: "https://" + app + ".apps.example", Phones: "Use a key."}, nil
}

type rig struct {
	*devicekeys.Keys
	t     *testing.T
	e     *apitest.Env
	at    time.Time
	ended int
}

const session = auth.MemberPrefix + "session-of-anna"

// newRig has the apps photos, notes and worker. anna may open photos and is signed in, ben may open photos.
func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, e: apitest.New(t), at: time.Unix(1_800_000_000, 0)}
	ctx, q := t.Context(), r.e.Store.Q
	for _, app := range []string{"photos", "notes", "worker"} {
		r.must(q.ServerAppCreate(ctx, db.ServerAppCreateParams{ID: app, Title: app, State: "running"}))
	}
	for _, who := range []string{"anna", "ben"} {
		r.must(q.PersonCreate(ctx, db.PersonCreateParams{ID: who, Name: strings.ToUpper(who), WebauthnID: []byte(who), CreatedAt: 1}))
		r.must(q.PersonAppPut(ctx, db.PersonAppPutParams{Person: who, App: "photos"}))
		r.must(q.PersonSessionCreate(ctx, db.PersonSessionCreateParams{TokenHash: auth.HashToken(sessionOf(who)), Person: who, Now: r.at.Unix(), ExpiresAt: r.at.Add(time.Hour).Unix()}))
	}
	r.Keys = devicekeys.New(devicekeys.Deps{Store: r.e.Store, Apps: apps{}, Now: func() time.Time { return r.at }, Ended: func(context.Context) { r.ended++ }})
	return r
}

func sessionOf(who string) string { return auth.MemberPrefix + "session-of-" + who }

func (r *rig) must(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) wants(err, want error) {
	r.t.Helper()
	if !errors.Is(err, want) {
		r.t.Errorf("%v, want %v", err, want)
	}
}

func (r *rig) make(person, app, name string) devicekeys.NewDeviceKey {
	r.t.Helper()
	k, err := r.Create(r.t.Context(), person, sessionOf(person), app, name)
	r.must(err)
	return k
}

func (r *rig) names(person, app string) string {
	r.t.Helper()
	l, err := r.List(r.t.Context(), person, app)
	r.must(err)
	out := []string{}
	for _, k := range l.Keys {
		out = append(out, k.Name+"/"+k.Person)
	}
	return strings.Join(out, " ")
}

func TestAKeyIsShownOnceAndKeptAsAHash(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	ctx := t.Context()
	k := r.make("", "photos", "  Alex's\n phone ")
	if k.Key.Name != "Alex's phone" || !strings.HasPrefix(k.Value, devicekeys.Prefix) || len(k.Value) < 40 {
		t.Fatalf("%+v", k.Key)
	}
	var kept int
	r.must(r.e.Store.DB.QueryRowContext(ctx, "SELECT count(*) FROM device_keys WHERE hash = ? AND instr(id || name || hash, ?) = 0", auth.HashToken(k.Value), k.Value[4:20]).Scan(&kept))
	if kept != 1 {
		t.Error("the key itself is in the database")
	}
	who, err := r.OpenApp(ctx, "photos", k.Value)
	if r.must(err); who.ID != k.Key.ID || who.Person != "" {
		t.Error(who)
	}
	l, err := r.List(ctx, "", "photos")
	if r.must(err); len(l.Keys) != 1 || l.Keys[0].Used != r.at.Unix() || l.Address != "https://photos.apps.example" || l.Header != "X-Popcan-Key" || l.Phones == "" {
		t.Errorf("%+v", l)
	}
	for _, app := range []string{"notes", "worker", ""} {
		_, err := r.OpenApp(ctx, app, k.Value)
		r.wants(err, devicekeys.ErrWrong)
	}
	for _, value := range []string{"", devicekeys.Prefix, k.Value + "x", strings.ToUpper(k.Value), auth.HashToken(k.Value), k.Key.ID} {
		_, err := r.OpenApp(ctx, "photos", value)
		r.wants(err, devicekeys.ErrWrong)
	}
	if _, err := r.e.Auth.Authenticate(ctx, k.Value); err == nil {
		t.Error("the key is somebody in the panel")
	}
	r.must(r.End(ctx, "", "photos", k.Key.ID))
	_, err = r.OpenApp(ctx, "photos", k.Value)
	r.wants(err, devicekeys.ErrWrong)
	r.wants(r.End(ctx, "", "photos", k.Key.ID), devicekeys.ErrNotFound)
	if r.ended != 1 {
		t.Error("open connections were not looked at", r.ended)
	}
}

func TestAMemberReachesOnlyTheirOwnKeys(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	ctx := t.Context()
	mine, hers, his := r.make("", "photos", "a"), r.make("anna", "photos", "b"), r.make("ben", "photos", "c")
	if got := r.names("anna", "photos"); got != "b/ANNA" {
		t.Error(got)
	}
	if got := r.names("", "photos"); len(strings.Fields(got)) != 3 {
		t.Error(got)
	}
	r.wants(r.End(ctx, "anna", "photos", his.Key.ID), devicekeys.ErrNotFound)
	r.wants(r.End(ctx, "anna", "photos", mine.Key.ID), devicekeys.ErrNotFound)
	r.wants(r.End(ctx, "anna", "notes", hers.Key.ID), devicekeys.ErrNotFound)
	for _, app := range []string{"notes", "none"} {
		_, err := r.Create(ctx, "anna", sessionOf("anna"), app, "x")
		r.wants(err, devicekeys.ErrNotFound)
		_, err = r.List(ctx, "anna", app)
		r.wants(err, devicekeys.ErrNotFound)
	}
	_, err := r.Create(ctx, "anna", sessionOf("ben"), "photos", "x")
	r.wants(err, auth.ErrUnauthorized)
	_, err = r.e.Store.Q.PersonSessionsDelete(ctx, "anna")
	r.must(err)
	_, err = r.Create(ctx, "anna", sessionOf("anna"), "photos", "x")
	r.wants(err, auth.ErrUnauthorized)
	r.must(r.End(ctx, "", "photos", his.Key.ID))
	_, err = r.e.Store.Q.PersonDelete(ctx, "anna")
	r.must(err)
	if got := r.names("", "photos"); got != "a/" {
		t.Error(got)
	}
}

func TestKeysHaveALimitAndAName(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	for range devicekeys.MaxKeys {
		r.make("anna", "photos", "x")
	}
	_, err := r.Create(t.Context(), "anna", sessionOf("anna"), "photos", "x")
	r.wants(err, devicekeys.ErrLimit)
	r.make("ben", "photos", "x")
	r.make("", "photos", "x")
	_, err = r.Create(t.Context(), "", "", "photos", " \n ")
	r.wants(err, devicekeys.ErrInvalid)
	_, err = r.Create(t.Context(), "", "", "worker", "x")
	r.wants(err, devicekeys.ErrNotFound)
}

func TestARemovedAppGetsNoKeyAnyMore(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	_, err := r.e.Store.Q.ServerAppStateSet(t.Context(), db.ServerAppStateSetParams{State: "removed", ID: "photos"})
	r.must(err)
	_, err = r.Create(t.Context(), "", "", "photos", "x")
	r.wants(err, devicekeys.ErrNotFound)
}

func TestNoOtherKindOfKeyBeginsLikeThis(t *testing.T) {
	t.Parallel()
	for _, other := range []string{"pc_", auth.SessionPrefix, auth.MemberPrefix, auth.WidgetPrefix, mcpservices.KeyPrefix} {
		if devicekeys.Prefix == other {
			t.Error(other)
		}
	}
}

type members struct{}

func (members) Member(_ context.Context, token string) (auth.Principal, error) {
	if token != session {
		return auth.Principal{}, auth.ErrUnauthorized
	}
	return auth.Principal{Kind: auth.KindMember, Person: "anna"}, nil
}

func TestWhoMakesKeysOverTheAPI(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	old := false
	devicekeys.Register(r.e.API, r.Keys, func(context.Context) bool { return true }, devicekeys.Recent{
		Owner: func(context.Context) error {
			if old {
				return huma.NewError(http.StatusPreconditionRequired, "sign in again")
			}
			return nil
		},
		Member: func(context.Context, string, string) error {
			if old {
				return devicekeys.ErrOld
			}
			return nil
		},
	})
	r.e.API.SetMembers(members{})
	owner := r.e.Owner()
	ask := func(cookie, token, method, path string) *httptest.ResponseRecorder {
		q := httptest.NewRequest(method, "http://localhost/api/v1"+path, strings.NewReader(`{"name":"Phone"}`))
		q.Header.Set("Content-Type", "application/json")
		q.Header.Set(api.CSRFHeader, "1")
		q.AddCookie(&http.Cookie{Name: cookie, Value: token})
		w := httptest.NewRecorder()
		r.e.API.Mux.ServeHTTP(w, q)
		return w
	}
	for _, c := range []struct {
		cookie, token, path string
		want                int
	}{
		{api.SessionCookie, owner, "/server-apps/photos/keys", http.StatusOK},
		{api.SessionCookie, owner, "/server-apps/none/keys", http.StatusNotFound},
		{api.SessionCookie, owner, "/me/apps/photos/keys", http.StatusForbidden},
		{api.MemberCookie, session, "/me/apps/photos/keys", http.StatusOK},
		{api.MemberCookie, session, "/me/apps/notes/keys", http.StatusNotFound},
		{api.MemberCookie, session, "/server-apps/photos/keys", http.StatusUnauthorized},
	} {
		for _, method := range []string{http.MethodPost, http.MethodGet} {
			w := ask(c.cookie, c.token, method, c.path)
			if w.Code != c.want {
				t.Errorf("%s %s: %d %s", method, c.path, w.Code, w.Body)
			}
			if shown := strings.Contains(w.Body.String(), devicekeys.Prefix); shown != (method == http.MethodPost && c.want == http.StatusOK) {
				t.Errorf("%s %s shows a key: %v", method, c.path, shown)
			}
		}
	}
	old = true
	if w := ask(api.SessionCookie, owner, http.MethodPost, "/server-apps/photos/keys"); w.Code != http.StatusPreconditionRequired {
		t.Error(w.Code)
	}
	if w := ask(api.MemberCookie, session, http.MethodPost, "/me/apps/photos/keys"); w.Code != http.StatusPreconditionRequired {
		t.Error(w.Code)
	}
	l, err := r.List(t.Context(), "anna", "photos")
	if r.must(err); len(l.Keys) != 1 {
		t.Fatal(l)
	}
	if w := ask(api.MemberCookie, session, http.MethodDelete, "/me/apps/photos/keys/"+l.Keys[0].ID); w.Code != http.StatusNoContent {
		t.Error(w.Code, w.Body)
	}
}
