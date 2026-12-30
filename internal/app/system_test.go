package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/osupdates"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/upkeep"
)

const waits = "package musl 1.2.5-r1 1.2.5-r2 musl\npackage linux-lts 6.12.1-r0 6.12.2-r0 linux-lts\n"

type rootEnv struct {
	*signInEnv
	report, wish string
}

func newRootEnv(t *testing.T) rootEnv {
	t.Helper()
	report := filepath.Join(t.TempDir(), "system")
	e := newSignInEnv(t, withUpkeepPoll(time.Millisecond), func(a *App) { a.systemFile = report })
	r := rootEnv{e, report, filepath.Join(wishesDir(e.a.Config), "system")}
	if err := os.MkdirAll(filepath.Dir(r.wish), 0o700); err != nil {
		t.Fatal(err)
	}
	r.says(waits)
	e.until("the phone is ready", e.a.Fleet.Ready)
	return r
}

func (e rootEnv) says(more string) {
	e.t.Helper()
	next := e.report + ".next"
	if err := os.WriteFile(next, []byte("alpine 3.25.1\nkernel 6.12.1-0-lts\nchecked 1\n"+more), 0o600); err != nil {
		e.t.Fatal(err)
	}
	if err := os.Rename(next, e.report); err != nil {
		e.t.Fatal(err)
	}
}

func (e rootEnv) wished() (do string, number string) {
	b, _ := os.ReadFile(e.wish)
	do, number, _ = strings.Cut(strings.TrimSpace(string(b)), " ")
	return do, number
}

func (e rootEnv) state() osupdates.SystemMachine {
	e.t.Helper()
	var s osupdates.SystemUpdates
	if err := json.Unmarshal([]byte(e.get(e.owner, "/api/v1/system/updates")), &s); err != nil || len(s.Machines) != 1 {
		e.t.Fatalf("%+v %v", s, err)
	}
	return s.Machines[0]
}

func TestThePanelTellsRootToUpdateAndToRestart(t *testing.T) {
	t.Parallel()
	e := newRootEnv(t)
	if m := e.state(); m.State != "works" || m.Restart != "kernel" || len(m.Updates) != 2 || !m.Updates[1].Kernel {
		t.Fatalf("%+v", m)
	}
	if code, body := e.ask(e.owner, http.MethodPost, "/api/v1/system/updates/install", `{}`); code != http.StatusNoContent {
		t.Fatal(code, body)
	}
	do, number := e.wished()
	if do != "update" || e.state().Doing != "update" {
		t.Fatal(do, e.state())
	}
	if code, body := e.ask(e.owner, http.MethodPost, "/api/v1/system/updates/restart", `{"when":"now"}`); code != http.StatusConflict || !strings.Contains(body, "doing") {
		t.Fatal(code, body)
	}
	e.says(fmt.Sprintf("wish update %s\nended ok 5\n%s", number, waits))
	stop := e.a.Fleet.Watch()
	if busy := e.state().Busy; !slices.Contains(busy, osupdates.UsedPhone) {
		t.Fatal(busy)
	}
	if code, body := e.ask(e.owner, http.MethodPost, "/api/v1/system/updates/restart", `{"when":"now"}`); code != http.StatusConflict || !strings.Contains(body, "used") {
		t.Fatal(code, body)
	}
	if code, body := e.ask(e.owner, http.MethodPost, "/api/v1/system/updates/restart", `{"when":"quiet","machine":""}`); code != http.StatusNoContent || !e.state().Quiet {
		t.Fatal(code, body, e.state())
	}
	if code, body := e.ask(e.owner, http.MethodPost, "/api/v1/system/updates/restart", `{"when":"not"}`); code != http.StatusNoContent || e.state().Quiet {
		t.Fatal(code, body, e.state())
	}
	e.until("nothing waits for the restart", func() bool { return !e.a.Upkeep.Holding() })
	if code, body := e.ask(e.owner, http.MethodPost, "/api/v1/system/updates/restart", `{"when":"now","anyway":true}`); code != http.StatusNoContent {
		t.Fatal(code, body)
	}
	stop()
	if do, _ := e.wished(); do != "restart" {
		t.Fatal(do)
	}
}

func TestAMachineRestartsAtNightOnlyWhenTheOwnerAllowedIt(t *testing.T) {
	t.Parallel()
	e := newRootEnv(t)
	ctx := t.Context()
	if out, err := e.a.upkeepMachines(ctx); err != nil || out.Status != upkeep.Nothing {
		t.Fatalf("%+v %v", out, err)
	}
	if err := e.a.Settings.Set(ctx, "upkeep.machines", "true"); err != nil {
		t.Fatal(err)
	}
	type end struct {
		out upkeep.Outcome
		err error
	}
	e.a.browserAsks.Add(1)
	ended := make(chan end, 1)
	go func() {
		out, err := e.a.upkeepMachines(ctx)
		ended <- end{out, err}
	}()
	e.until("automations wait", e.a.Upkeep.Holding)
	if do, _ := e.wished(); do != "" {
		t.Fatal("a restart while an agent asks the phone")
	}
	e.a.browserAsks.Add(-1)
	e.until("root was asked", func() bool { do, _ := e.wished(); return do == "restart" })
	_, number := e.wished()
	e.says(fmt.Sprintf("wish restart %s\nended no-kernel 5\n%s", number, waits))
	if got := <-ended; got.err != nil || got.out.Status != upkeep.Failed || got.out.Code != "no-kernel" {
		t.Fatalf("%+v", got)
	}
	if e.a.Upkeep.Holding() {
		t.Fatal("automations still wait")
	}
	e.says("back 6.12.2-r0 9\n" + waits)
	if due, err := e.a.System.Due(ctx, true); err != nil || len(due) != 0 {
		t.Fatalf("a kernel that failed is tried again by itself: %+v %v", due, err)
	}
}

func TestWorkOnAnAppElsewhereKeepsNoOtherMachineFromItsUpdates(t *testing.T) {
	t.Parallel()
	e := newRootEnv(t)
	ctx := t.Context()
	far := osupdates.Machine{ID: "m_aaaaaaaaaaaaaaaa"}
	main := osupdates.Machine{ID: "m_bbbbbbbbbbbbbbbb", Main: true, Phone: true}
	if err := e.a.Store.Q.ServerJobCreate(ctx, db.ServerJobCreateParams{ID: "sjob_aaaaaaaaaaaaaaaa", Thing: "app:notes", Kind: string(serverapps.PutAway), Step: string(serverapps.StepRemove), Data: `{"machine":"m_aaaaaaaaaaaaaaaa"}`, Actor: "owner", StartedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if !e.a.appsWork(ctx, far) || e.a.appsWork(ctx, main) {
		t.Fatal(e.a.appsWork(ctx, far), e.a.appsWork(ctx, main))
	}
}
