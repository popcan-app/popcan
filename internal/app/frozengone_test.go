package app

import (
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

func TestWhichAppsAreOnThePhone(t *testing.T) {
	t.Parallel()
	there := onPhone([]deviceapi.Package{{Package: "com.a", Users: []int{0, 10}}, {Package: "com.b", Users: []int{10}}, {Package: "com.c"}})
	for _, tc := range []struct {
		pkg  string
		user int
		want bool
	}{{"com.a", 0, true}, {"com.a", 10, true}, {"com.a", 11, false}, {"com.b", 0, false}, {"com.b", 10, true}, {"com.c", 0, true}, {"com.c", 10, true}, {"com.d", 0, false}, {"com.d", 10, false}} {
		if got := there(tc.pkg, tc.user); got != tc.want {
			t.Errorf("%s@%d: %v", tc.pkg, tc.user, got)
		}
	}
	if !onPhone([]deviceapi.Package{{Package: "com.a"}})("com.b", 10) {
		t.Error("a phone that tells no copies loses one")
	}
}
