package app

import (
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestANewAddressAfterAMoveIsNotTheWorkOfTheRouter(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	a := serverIn(t, t.TempDir(), "").a
	if a.movedHere(ctx) {
		t.Fatal("a Popcan that never moved")
	}
	for _, x := range []struct {
		ago  time.Duration
		here bool
	}{{time.Minute, true}, {48 * time.Hour, false}} {
		if err := a.Store.Q.MachineMainPut(ctx, db.MachineMainPutParams{Way: "move", Was: "m_old", Name: "Attic", Since: time.Now().Add(-x.ago).Unix(), Addresses: "[]"}); err != nil {
			t.Fatal(err)
		}
		if a.movedHere(ctx) != x.here {
			t.Errorf("%s after the move", x.ago)
		}
	}
	title, body := movedNotice(serverapps.Notice{Apps: []string{"Notes"}}, "http://192.0.2.7:8080")
	if title != "Popcan is on another server now" || !strings.Contains(body, "http://192.0.2.7:8080") || !strings.Contains(body, "“Notes”") || strings.Contains(body, "Your router gave") {
		t.Errorf("%q %q", title, body)
	}
}
