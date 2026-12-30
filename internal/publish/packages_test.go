package publish_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/store/db"
)

func TestThePackagesOfThePublishedVersionAreKept(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	put := func(version, packages string) {
		t.Helper()
		if err := e.q.PutPublicPage(t.Context(), db.PutPublicPageParams{
			Name: "poll", Version: version, Title: "Poll", Functions: "[]", Bookings: "{}", Hosts: "[]", Shared: "[]", Browser: "script", BuiltAt: 1, Packages: packages,
		}); err != nil {
			t.Fatal(err)
		}
	}
	put("v1", `["a@1.0.0"]`)
	e.publish("poll", "v1", nil)
	put("v2", `["a@1.0.1"]`)
	rows, err := e.q.PagePackages(t.Context())
	if err != nil || len(rows) != 1 || rows[0].Packages != `["a@1.0.1"]` || rows[0].Published != `["a@1.0.0"]` || rows[0].Online != 1 {
		t.Fatalf("%+v %v", rows, err)
	}
}
