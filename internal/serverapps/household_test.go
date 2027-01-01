package serverapps_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestAnAppThatAsksPopcanGivesAccountsWhileThatWorks(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn)
	gives := func(want bool) {
		t.Helper()
		how := did[serverapps.AccountsOf](t)(a.m.AccountsIn(t.Context(), "demo"))
		list := did[[]serverapps.ServerApp](t)(a.m.List(t.Context()))
		if how != (serverapps.AccountsOf{Way: spec.WayOIDC, On: want}) || len(list) != 1 || list[0].OwnAccounts != want || list[0].AllShared {
			t.Errorf("%+v %+v", how, list)
		}
	}
	gives(false)
	a.arrange(true)
	gives(true)
	if err := a.st.Q.ServerAppSignInShut(t.Context(), db.ServerAppSignInShutParams{App: "demo", Now: 1}); err != nil {
		t.Fatal(err)
	}
	gives(false)
}

func TestAnAppPopcanMakesAccountsIn(t *testing.T) {
	t.Parallel()
	a := arranges(t, oneSignIn)
	ctx, q := t.Context(), a.st.Q
	put := func(app string, p spec.Plan) {
		t.Helper()
		p.App = app
		text := did[[]byte](t)(spec.Encode(p))
		for _, err := range []error{
			q.ServerAppCreate(ctx, db.ServerAppCreateParams{ID: app, Title: app, Placement: 1, State: "running", Now: 1}),
			q.ServerAppPlanPut(ctx, db.ServerAppPlanPutParams{App: app, Hash: "h", Plan: string(text), CreatedAt: 1}),
		} {
			if err != nil {
				t.Fatal(err)
			}
		}
		did[int64](t)(q.ServerAppPlanApprove(ctx, db.ServerAppPlanApproveParams{ApprovedAt: 1, ApprovedBy: "owner", App: app, Hash: "h"}))
		did[int64](t)(q.ServerAppPlanSwitch(ctx, db.ServerAppPlanSwitchParams{ID: app, Plan: "h", Title: app}))
	}
	put("plain", spec.Plan{})
	put("files", spec.Plan{OneSignIn: &spec.OneSignIn{Way: spec.WayAccounts}, Folders: []spec.Folder{{Kind: spec.Shared, Name: "."}}})
	if how := did[serverapps.AccountsOf](t)(a.m.AccountsIn(ctx, "plain")); how != (serverapps.AccountsOf{}) {
		t.Errorf("%+v", how)
	}
	for _, state := range []serverapps.OneSignInState{serverapps.OneSignInWaits, serverapps.OneSignInOn} {
		if err := q.ServerAppSignInState(ctx, db.ServerAppSignInStateParams{App: "files", State: string(state), Now: 1}); err != nil {
			t.Fatal(err)
		}
		if how := did[serverapps.AccountsOf](t)(a.m.AccountsIn(ctx, "files")); how != (serverapps.AccountsOf{Way: spec.WayAccounts, On: state == serverapps.OneSignInOn}) {
			t.Errorf("%s: %+v", state, how)
		}
	}
	for _, x := range did[[]serverapps.ServerApp](t)(a.m.List(ctx)) {
		if (x.ID == "files") != x.AllShared {
			t.Errorf("%s shows all: %v", x.ID, x.AllShared)
		}
	}
}
