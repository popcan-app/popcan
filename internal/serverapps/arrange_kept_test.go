package serverapps_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestALoginTypedInTheMiddleOfARenewalSwitchesNothingOff(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn)
	a.arrange(true)
	password := a.l.accounts[0].password
	a.address = "https://demo.example.com"
	a.p.fail = context.DeadlineExceeded
	if _, err := a.m.ArrangeFrom(t.Context(), "demo", serverapps.StepAccount, false); err == nil {
		t.Fatal("it went well")
	}
	a.l.change(func() { a.l.set["openid"] = false })
	a.p.fail = nil
	did[serverapps.ServerAppSignIn](t)(a.m.ChangeSignIn(t.Context(), "demo", "s", serverapps.ServerAppSignInChange{Login: "owner", Password: password}))
	a.arrange(false)
	a.is(serverapps.OneSignInOn, "")
	a.isOpen(true)
}

func TestACopyFromBeforeTheSwitchIsAskedAgain(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn)
	a.arrange(true)
	a.advance(time.Hour)
	copied := a.clock().Unix()
	a.advance(time.Hour)
	a.l.change(func() { a.l.set["openid"] = false })
	a.arrange(false)
	a.is(serverapps.OneSignInOwn, "")
	for _, x := range []struct {
		copied int64
		on     bool
		want   serverapps.OneSignInState
	}{
		{a.clock().Unix(), false, serverapps.OneSignInOwn},
		{copied, true, serverapps.OneSignInOn},
	} {
		if err := a.m.ArrangementRestored(t.Context(), "demo", x.copied); err != nil {
			t.Fatal(err)
		}
		a.l.change(func() { a.l.set["openid"] = x.on })
		a.arrange(false)
		a.is(x.want, "")
		a.isOpen(x.on)
	}
}

func TestWhatTheOwnerChoseComesBackWithTheApp(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.unfollowed = true
	r.server()
	r.serve()
	awayScenes[0].set(r)
	ctx, q, now := t.Context(), r.st.Q, int64(1)
	if err := q.ServerAppSignInShut(ctx, db.ServerAppSignInShutParams{App: app, Now: now, Form: "/login"}); err != nil {
		t.Fatal(err)
	}
	did[int64](t)(q.ServerAppSignInOpen(ctx, db.ServerAppSignInOpenParams{App: app, Address: demoAt, Now: now}))
	if err := q.ServerAppSignInState(ctx, db.ServerAppSignInStateParams{App: app, State: string(serverapps.OneSignInOwn), Now: now}); err != nil {
		t.Fatal(err)
	}
	if err := q.ServerAppSettingPut(ctx, db.ServerAppSettingPutParams{App: app, Name: "books", State: string(serverapps.SettingDone), Now: now}); err != nil {
		t.Fatal(err)
	}
	if err := q.PersonCreate(ctx, db.PersonCreateParams{ID: "p1", Name: "Ann", WebauthnID: []byte("w")}); err != nil {
		t.Fatal(err)
	}
	login := did[string](t)(r.stash.Put(ctx, "", secrets.Secret{Kind: secrets.KindPassword, Name: "Ann", Value: "hers", Private: true}))
	if err := q.PersonLoginPut(ctx, db.PersonLoginPutParams{Person: "p1", App: app, Login: "ann", Secret: login}); err != nil {
		t.Fatal(err)
	}
	did[int64](t)(q.PersonLoginJoined(ctx, db.PersonLoginJoinedParams{Person: "p1", App: app, Login: "ann", Now: now}))
	r.advance(time.Minute)
	if j := r.ended(putAway(r).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	r.isGone()
	if j := r.ended(bringAway(r).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	row, sets := r.signInRow(app), did[[]db.ServerAppSetting](t)(q.ServerAppSettingsOf(ctx, app))
	p := did[db.PeopleLogin](t)(q.PersonLoginGet(ctx, db.PersonLoginGetParams{Person: "p1", App: app}))
	if row.State != string(serverapps.OneSignInOwn) || row.OnAt != now || row.Open != 0 || row.Form != "/login" || len(sets) != 1 || sets[0].State != string(serverapps.SettingDone) || p.GoodAt != now {
		t.Errorf("%+v %+v %+v", row, sets, p)
	}
}

func TestASettingWithoutALookBeforeIsNotMadeTwice(t *testing.T) {
	t.Parallel()
	blind := strings.ReplaceAll(firstSettings, "      there: {method: GET, path: /libs, heads: {Authorization: \"Bearer {token}\"}, status: 200, has: ['lib:']}\n", "")
	a := arranges(t, blind)
	a.l.change(func() { a.l.libs = []string{"podcasts"} })
	a.arrange(true)
	if a.l.has() != "podcasts books" || a.l.times("POST /libs") != 1 {
		t.Error(a.l.has())
	}
}

func TestASettingThatWaitsForTheAddressIsMadeOnceThereIsOne(t *testing.T) {
	t.Parallel()
	a := arrangesWith(t, "\n  settings:"+linked, func(r *rig) { r.address = "" })
	row := func() db.ServerAppSignIn {
		got, _ := a.st.Q.ServerAppSignInGet(t.Context(), "demo")
		return got
	}
	a.until("the first arrangement", func() bool { return row().Done != "" && !a.m.Works() })
	a.is("", "", wanted)
	if err := a.m.Seen(t.Context(), "demo", demoAt); err != nil {
		t.Fatal(err)
	}
	a.m.FollowArrangements(t.Context())
	a.until("the setting", func() bool { return a.l.times("PUT /link") == 1 && !a.m.Works() })
	a.is("", "", done)
}
