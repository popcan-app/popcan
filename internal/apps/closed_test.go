package apps

import (
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/fleet"
)

func TestTheEndOfAnAppIsForgottenWhenItRunsOrIsInstalledAgain(t *testing.T) {
	e := newEnv(t)
	const ant = "com.example.ant"
	end := func() {
		t.Helper()
		e.s.Closed(t.Context(), deviceapi.AppEnded{Package: ant, Kind: deviceapi.ClosedMissing})
		if _, rows := e.view(); rows[ant].Closed == nil {
			t.Fatal("the end is not shown")
		}
	}
	installed := func(at time.Time) {
		t.Helper()
		e.p.Device(fleet.PhoneID).Update(func(s *deviceapitest.State) {
			for i := range s.Packages {
				s.Packages[i].LastUpdate = at.UnixMilli()
			}
		})
		if err := e.s.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	installed(e.now.Add(-time.Minute))
	end()
	installed(e.now.Add(5 * time.Second))
	if _, rows := e.view(); rows[ant].Closed != nil {
		t.Fatal("the same version installed again keeps the notice")
	}
	if d, err := e.s.Get(t.Context(), ant, false); err != nil || d.Closed != nil {
		t.Fatalf("its page keeps the notice: %+v %v", d.Closed, err)
	}

	e.now = e.now.Add(time.Minute)
	end()
	e.slot.OwnerPresent = true
	e.now = e.now.Add(10 * time.Second)
	e.s.seeOwner(t.Context())
	if _, rows := e.view(); rows[ant].Closed == nil {
		t.Fatal("forgotten while its dead window may still be in front")
	}
	e.now = e.now.Add(staysAfter)
	e.s.seeOwner(t.Context())
	if _, rows := e.view(); rows[ant].Closed != nil {
		t.Fatal("an app the owner uses keeps the notice")
	}
}
