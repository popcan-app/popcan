package netapply_test

import (
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/netapply"
)

func TestOtherProfilesAreToldOnce(t *testing.T) {
	e := newEnv(t, storedFeatures, []deviceapi.NetUID{tvApp, notesApp, tvCopy, mediaCopy}, kernel)
	told := 0
	e.o.Profiles = func() { told++ }
	e.a = netapply.New(e.o)
	is := func(when string, want int) {
		t.Helper()
		if told != want {
			t.Fatalf("%s: told %d times, want %d", when, told, want)
		}
	}
	e.apply(t)
	is("the first look", 1)
	uidsEvent(t, e, []deviceapi.NetUID{chatApp}, tvCopy.UID)
	is("an app less in the profile", 1)
	uidsEvent(t, e, nil, mediaCopy.UID)
	is("the profile is gone", 2)
	uidsEvent(t, e, []deviceapi.NetUID{{UID: 1110100, Packages: slices.Clone(tvApp.Packages)}})
	is("a new profile", 3)
	e.a.Connected()
	e.apply(t)
	is("a phone that came back", 4)
}
