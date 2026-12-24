package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/applive"
	"github.com/popcan-app/popcan/internal/apppolicy"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/work"
)

func TestAppDataLiveForAgentsAndSkills(t *testing.T) {
	t.Parallel()
	m, srv := fleetDevice(t)
	db, err := deviceapitest.SQLite(
		"CREATE TABLE session (user_id TEXT, token TEXT)",
		"INSERT INTO session VALUES ('u-1', 'tok-SECRET')",
	)
	if err != nil {
		t.Fatal(err)
	}
	srv.PutAppData("com.example.notes", "data/databases/auth.db", db)
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	pol := apppolicy.New(st.Q, time.Now)
	sm := slots.NewManager(nil, time.Now)
	ws := work.New(work.Options{Slots: sm})
	dev := agentDevices{m: m, slots: sm, works: ws, policy: pol, wait: 10 * time.Second}
	live := applive.New(liveData{dev: dev}, applive.Options{})
	on := true
	agents := newAppData(live, true, func(context.Context) bool { return on })
	skill := newAppData(live, false, nil)

	if _, err := agents.Query(ctx, "com.example.notes", 0, "auth.db", "select user_id from session", nil, 0); !errors.Is(err, agenttools.ErrLease) || !errors.Is(err, work.ErrNoLease) {
		t.Fatalf("without a work: %v", err)
	}
	w, _ := ws.Begin(work.KindChat, "agent:builtin", "chat", 0)
	wctx := work.With(ctx, w)
	r, err := agents.Query(wctx, "com.example.notes", 0, "auth.db", "select * from session", nil, 0)
	if err != nil || len(r.Rows) != 1 || r.Rows[0][1] != applive.Masked || !strings.Contains(r.Summary, "token TEXT ⚠") {
		t.Fatalf("%+v %v", r, err)
	}
	if !ws.Holds(w, "com.example.notes") {
		t.Fatal("the query did not lease the app")
	}
	if r, err := agents.Query(wctx, "com.example.notes", 0, "auth.db", "select user_id from session", nil, 0); err != nil || r.Summary != "" {
		t.Fatalf("summary twice: %+v %v", r, err)
	}
	if _, err := agents.Query(wctx, "com.example.notes", 0, "auth.db", "select token from session", nil, 0); !errors.Is(err, agenttools.ErrInvalid) || !errors.Is(err, applive.ErrCredential) {
		t.Fatalf("credential: %v", err)
	}
	if r, err := skill.Query(wctx, "com.example.notes", 0, "auth.db", "select token from session", nil, 0); err != nil || r.Rows[0][0] != "tok-SECRET" {
		t.Fatalf("skill read: %+v %v", r, err)
	}
	on = false
	if _, err := agents.Query(wctx, "com.example.notes", 0, "auth.db", "select user_id from session", nil, 0); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("switched off: %v", err)
	}
	on = true
	if err := pol.SetAgentsAllowed(ctx, "com.example.notes", false); err != nil {
		t.Fatal(err)
	}
	if _, err := agents.Summary(wctx, "com.example.notes", 0); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("blocked app: %v", err)
	}
}

func TestRunLeasesTakeAppDataApps(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	clock := func() time.Time { return time.Unix(1000, 0) }
	sk := skills.New(skills.MemoryRepo(clock), st.Q, runnertest.New(t), skills.Deps{}, clock)
	src := `import { fn, appdata, devices } from "popcan"
export const meta = { name: "Orders", app: "com.greenleaf.example", apps: ["com.authenticator.example"] }
export const orders = fn({ why: "Orders", needs: ["appdata:com.example.notes", "apps:com.greenleaf.example"] }, () => appdata.query("com.example.notes", "notes.db", "select 1"))
export const code = fn({ why: "Code", mutates: true }, () => devices.paste(0, "1"))
`
	if _, err := sk.Save(ctx, "com-greenleaf-example", scripthost.Files{"index.ts": src}, "first", "Owner"); err != nil {
		t.Fatal(err)
	}
	got := runLeases{skills: sk}.need(ctx, runs.Request{Ref: "com-greenleaf-example#orders", Display: 2})
	if got.Display != 2 || !got.DisplaySet || !slices.Equal(got.Apps, []string{"com.authenticator.example", "com.example.notes", "com.greenleaf.example"}) || !slices.Equal(got.Resources, []slots.Resource{slots.Clipboard}) {
		t.Fatalf("%+v", got)
	}
}
