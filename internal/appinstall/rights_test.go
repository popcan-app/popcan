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

func TestTenFilesAreADay(t *testing.T) {
	e := newEnv(t)
	bot := By{Kind: apphistory.KindClient, Actor: "token:tok_a"}
	put := func(i int, begun string) {
		t.Helper()
		id := "job_" + begun + string(rune('a'+i))
		if _, err := e.s.add(t.Context(), db.AppJobAddParams{App: "com.example." + id, Kind: File}, bot, How{Held: true, New: begun != begunOver}); err != nil {
			t.Fatal(err)
		}
		rows, err := e.s.o.Queries.AppJobActive(t.Context())
		if err != nil || len(rows) != 1 {
			t.Fatal(len(rows), err)
		}
		if _, err := e.s.o.Queries.AppJobBegin(t.Context(), db.AppJobBeginParams{ID: rows[0].ID, Status: Installing, Begun: begun, Now: e.now.Unix()}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.s.o.Queries.AppJobFinish(t.Context(), db.AppJobFinishParams{ID: rows[0].ID, Status: Done, Now: e.now.Unix()}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range NewADay {
		put(i, begunOver)
	}
	for i := range NewADay {
		put(i, begunNew)
	}
	f := e.look("maps 1", "")
	if _, err := e.s.InstallFile(t.Context(), f.ID, bot, nil); !errors.Is(err, ErrDaily) {
		t.Fatalf("one more file: %v", err)
	}
}
