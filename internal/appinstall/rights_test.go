package appinstall

import (
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/apphistory"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestAFileFromAClientComesHeld(t *testing.T) {
	e := newEnv(t)
	bot := By{Kind: apphistory.KindClient, Actor: "token:tok_a"}
	f := e.look("maps 1", "")
	j, err := e.s.InstallFile(t.Context(), f.ID, bot, map[string]string{"camera": "allow"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.s.o.Queries.AppJobGet(t.Context(), j.ID)
	if err != nil || r.Held != 1 || r.Permissions != "{}" {
		t.Fatalf("held %d with %s: %v", r.Held, r.Permissions, err)
	}
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Status != Done {
		t.Fatalf("%+v", j)
	}
	if n, err := e.s.o.Queries.AppHeldCount(t.Context(), "com.example.maps"); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	f = e.look("notes 3", notes)
	if j, err = e.s.InstallFile(t.Context(), f.ID, owner, map[string]string{"camera": "allow"}); err != nil {
		t.Fatal(err)
	}
	if r, err = e.s.o.Queries.AppJobGet(t.Context(), j.ID); err != nil || r.Held != 0 || r.Permissions != `{"camera":"allow"}` {
		t.Fatalf("the owner's: held %d with %s: %v", r.Held, r.Permissions, err)
	}
}

func TestFilesCountTowardsTheDailyLimit(t *testing.T) {
	e := newEnv(t)
	bot := By{Kind: apphistory.KindClient, Actor: "token:tok_a"}
	for i := range NewADay {
		id := "job_" + string(rune('a'+i))
		if _, err := e.s.o.Queries.AppJobAdd(t.Context(), db.AppJobAddParams{ID: id, App: "com.example." + id, Kind: Install, Permissions: "{}", Signers: "[]", Users: "[]", Held: 1, KindBy: bot.Kind, CreatedAt: e.now.Add(-time.Hour).Unix()}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.s.o.Queries.AppJobCancel(t.Context(), db.AppJobCancelParams{ID: id}); err != nil {
			t.Fatal(err)
		}
	}
	f := e.look("maps 1", "")
	if _, err := e.s.InstallFile(t.Context(), f.ID, bot, nil); !errors.Is(err, ErrDaily) {
		t.Fatal(err)
	}
	f2 := e.look("notes 3", notes)
	if _, err := e.s.InstallFile(t.Context(), f2.ID, bot, nil); err != nil {
		t.Fatalf("an update is not a new app: %v", err)
	}
	if _, err := e.s.InstallFile(t.Context(), f.ID, owner, nil); err != nil {
		t.Fatalf("the limit holds the owner: %v", err)
	}
}
