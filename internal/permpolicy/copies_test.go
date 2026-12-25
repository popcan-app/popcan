package permpolicy_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/permpolicy"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestAChoiceForACopyIsItsOwn(t *testing.T) {
	t.Parallel()
	choices := []db.AppPermissionChoicesRow{
		{Package: "com.example.a", Grp: "camera", Level: "deny"},
		{Package: "com.example.a@10", Grp: "mic", Level: "allow"},
		{Package: "com.example.a@0", Grp: "sms", Level: "allow"},
	}
	access := []db.AppAccessChoicesRow{{Package: "com.example.a@11", Name: "battery", Value: "restricted"}, {Package: "com.example.a@12", Name: "links", Value: "true"}}
	srv := permpolicy.Server{GrantAll: true}
	p := permpolicy.Desired(srv, "default", choices, access, true)
	if !p.Valid() || len(p.Apps) != 1 || len(p.Apps["com.example.a"]) != 1 || p.Apps["com.example.a"]["camera"] != "deny" || len(p.Access) != 0 {
		t.Fatalf("the main app: %+v", p)
	}
	if len(p.Users) != 2 || len(p.Users["10"].Apps["com.example.a"]) != 1 || p.Users["10"].Apps["com.example.a"]["mic"] != "allow" || p.Users["11"].Access["com.example.a"].Battery != "restricted" {
		t.Fatalf("the copies: %+v", p.Users)
	}
	none, _ := json.Marshal(permpolicy.Desired(srv, "default", choices[:1], nil, true))
	if !strings.Contains(string(none), `"users":{}`) {
		t.Fatalf("without users the phone holds the main app's choices to its copies: %s", none)
	}
	old := permpolicy.Desired(srv, "default", choices, access, false)
	b, _ := json.Marshal(old)
	if strings.Contains(string(b), "users") || len(old.Apps) != 1 || old.Version != permpolicy.Desired(srv, "default", choices[:1], nil, false).Version {
		t.Fatalf("a phone without users: %s", b)
	}
}

func TestARemovedProfileTakesItsChoicesAlong(t *testing.T) {
	t.Parallel()
	e := newEnv(t, true)
	ctx := t.Context()
	e.p.SetInitial(func() deviceapitest.State {
		s := deviceapitest.Default()
		s.Features = append(s.Features, deviceapi.FeaturePermissionPolicy, deviceapi.FeatureAppUsers)
		return s
	})
	e.start()
	off := false
	for _, app := range []string{"com.example.a", "com.example.a@10", "com.example.a@110"} {
		if err := e.a.Choose(ctx, app, "camera", "deny", nil); err != nil {
			t.Fatal(err)
		}
		if err := e.a.ChooseAccess(ctx, app, deviceapi.AppAccessSet{Hibernation: &off}, nil); err != nil {
			t.Fatal(err)
		}
	}
	e.a.Scan(ctx)
	if u := e.dev().State().Policy.Users; len(u) != 2 || u["10"].Access["com.example.a"].Hibernation == nil {
		t.Fatalf("%+v", u)
	}
	if err := e.a.Forget(ctx, 10); err != nil {
		t.Fatal(err)
	}
	e.a.Scan(ctx)
	p := e.dev().State().Policy
	if len(p.Users) != 1 || p.Users["110"].Apps["com.example.a"]["camera"] != "deny" || p.Apps["com.example.a"]["camera"] != "deny" || len(p.Access) != 1 {
		t.Fatalf("%+v", p)
	}
}
