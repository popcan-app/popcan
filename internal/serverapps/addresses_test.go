package serverapps_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	firstAddress = "http://192.0.2.1:8101"
	otherAddress = "http://192.0.2.9:8101"
)

func (r *rig) opensAt(address string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.address = address
}

func (r *rig) rowOf(name string) db.ServerApp {
	r.t.Helper()
	return did[db.ServerApp](r.t)(r.st.Q.ServerAppGet(r.t.Context(), name))
}

// holds installs an app whose containers hold its address.
func (r *rig) holds(name string) {
	r.t.Helper()
	did[serverapps.ServerAppCheck](r.t)(r.m.PutDraft(r.t.Context(), name, serverapps.ServerAppFiles{Compose: named(name)}, owner))
	row := did[db.ServerAppPlan](r.t)(r.st.Q.ServerAppPlanNewest(r.t.Context(), name))
	p := did[spec.Plan](r.t)(spec.Decode([]byte(row.Plan)))
	p.Services[0].Env = append(p.Services[0].Env, spec.Var{Name: "URL", Value: spec.Text{{Address: spec.AddressWhole}}})
	b, hash := did[[]byte](r.t)(spec.Encode(p)), did[string](r.t)(spec.Hash(p))
	if err := r.st.Q.ServerAppPlanPut(r.t.Context(), db.ServerAppPlanPutParams{App: name, Hash: hash, Plan: string(b), Tree: row.Tree, CreatedAt: row.CreatedAt + 1}); err != nil {
		r.t.Fatal(err)
	}
	r.done(*did[serverapps.ServerAppApplied](r.t)(r.m.Apply(r.t.Context(), name, serverapps.ServerAppApply{Plan: hash, Yes: true}, owner)).Job, nil)
}

func (r *rig) moved() []serverapps.Notice {
	return slices.DeleteFunc(r.notices(), func(n serverapps.Notice) bool { return n.Kind != serverapps.NoticeMoved })
}

func (r *rig) restartsOf(name string) int {
	r.t.Helper()
	n := 0
	if err := r.st.DB.QueryRowContext(r.t.Context(), "SELECT count(*) FROM server_jobs WHERE thing = ? AND kind = 'restart'", "app:"+name).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

func TestEveryAppWithAPageGetsAPortOfItsOwn(t *testing.T) {
	t.Parallel()
	r := started(t)
	jobs := make(chan string, 6)
	for i := range 6 {
		name := fmt.Sprintf("app%d", i)
		c := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), name, serverapps.ServerAppFiles{Compose: named(name)}, owner))
		go func() {
			a, err := r.m.Apply(context.Background(), name, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner)
			if err != nil {
				t.Error(err)
				jobs <- ""
				return
			}
			jobs <- a.Job.ID
		}()
	}
	for range 6 {
		if id := <-jobs; id != "" {
			r.ended(id)
		}
	}
	ports := map[int64]bool{}
	for i := range 6 {
		ports[r.rowOf(fmt.Sprintf("app%d", i)).Port] = true
	}
	for p := int64(8100); p < 8106; p++ {
		if !ports[p] {
			t.Fatal(ports)
		}
	}
	was := r.rowOf("app3").Port
	r.done(r.m.Remove(t.Context(), "app3", false, owner))
	r.install("later")
	if got := r.rowOf("later").Port; got != 8106 || r.rowOf("app3").Port != was {
		t.Error("a removed app with data lost its port", got)
	}
	r.done(r.m.Remove(t.Context(), "app3", true, owner))
	r.install("last")
	if got := r.rowOf("last").Port; got != was {
		t.Error("the smallest free port was not taken", got, was)
	}
}

func TestAppsThatHoldTheirAddressAreRestartedWithANewOne(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.address = firstAddress
	r.server()
	r.serve()
	r.holds("a")
	r.holds("b")
	r.holds("off")
	r.install("plain")
	r.done(r.m.Stop(t.Context(), "off", owner))
	if got := r.rowOf("a").Address; got != firstAddress {
		t.Fatal(got)
	}
	r.advance(time.Minute)
	r.opensAt(otherAddress)
	r.m.FollowAddresses(t.Context())
	if r.restartsOf("a") != 0 {
		t.Fatal("an address that may pass restarted an app")
	}
	r.m.FollowAddresses(t.Context())
	r.until("the notice", func() bool { return len(r.moved()) > 0 })
	if n := r.moved(); len(n) != 1 || !slices.Equal(n[0].Apps, []string{"a", "b"}) || n[0].App != "" {
		t.Fatalf("%+v", n)
	}
	for name, want := range map[string]int{"a": 1, "b": 1, "off": 0, "plain": 0} {
		if got := r.restartsOf(name); got != want {
			t.Errorf("%s was restarted %d times", name, got)
		}
	}
	if r.rowOf("a").Address != otherAddress || r.rowOf("b").Address != otherAddress || r.rowOf("off").State != string(serverapps.Stopped) {
		t.Errorf("%+v %+v", r.rowOf("a"), r.rowOf("b"))
	}
	r.done(r.m.Start(t.Context(), "off", owner))
	if r.rowOf("off").Address != otherAddress {
		t.Error("an app that starts later keeps the old address")
	}
	r.opensAt("")
	for range 3 {
		r.m.FollowAddresses(t.Context())
	}
	if r.restartsOf("a") != 1 || len(r.moved()) != 1 {
		t.Error("an address that is gone restarted an app")
	}
}

func TestAnAppThatRefusesItsNewNameComesFirst(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.address = firstAddress
	var mu sync.Mutex
	knows, slow := map[string]string{"y": "192.0.2.1:8101", "z": "192.0.2.1:8101"}, make(chan struct{})
	pages := map[string]*httptest.Server{}
	for _, name := range []string{"a", "b", "y", "z"} {
		pages[name] = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			if host := knows[name]; host != "" && q.Host != host {
				w.WriteHeader(http.StatusBadRequest)
			}
		}))
		defer pages[name].Close()
	}
	r.dial = func(ctx context.Context, app, _ string, _ int) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", pages[app].Listener.Addr().String())
	}
	r.server()
	r.serve()
	for _, name := range []string{"a", "b", "y", "z"} {
		r.holds(name)
	}
	r.advance(time.Minute)
	r.box.mu.Lock()
	r.box.during = func(call string) {
		if call == "start" {
			<-slow
		}
	}
	r.box.mu.Unlock()
	r.opensAt(otherAddress)
	r.m.FollowAddresses(t.Context())
	for name, want := range map[string]int{"a": 0, "b": 0, "y": 1, "z": 1} {
		if got := r.restartsOf(name); got != want {
			t.Errorf("%s was restarted %d times", name, got)
		}
		state := serverapps.State(r.rowOf(name).State)
		if want := map[int]serverapps.State{0: serverapps.Running, 1: serverapps.Starting}[want]; state != want {
			t.Errorf("%s is %s", name, state)
		}
	}
	r.m.FollowAddresses(t.Context())
	if r.restartsOf("a") != 0 {
		t.Error("an app that opens did not wait for those that refuse")
	}
	mu.Lock()
	clear(knows)
	mu.Unlock()
	close(slow)
	r.until("the notice", func() bool { return len(r.moved()) > 0 })
	if n := r.moved(); len(n) != 1 || !slices.Equal(n[0].Apps, []string{"a", "b", "y", "z"}) {
		t.Errorf("%+v", n)
	}
	for _, name := range []string{"a", "b", "y", "z"} {
		if x := r.rowOf(name); x.State != string(serverapps.Running) || x.Address != otherAddress {
			t.Errorf("%+v", x)
		}
	}
}

func TestARestartThatFailsIsNotTriedForTheSameAddressAgain(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.address = firstAddress
	r.server()
	r.serve()
	r.holds(app)
	r.box.fail("start", errors.New("no"))
	r.opensAt(otherAddress)
	for range 2 {
		r.m.FollowAddresses(t.Context())
	}
	r.ended(r.job().ID)
	for range 3 {
		r.m.FollowAddresses(t.Context())
	}
	if n := r.restartsOf(app); n != 1 || len(r.moved()) != 0 {
		t.Error(n, r.moved())
	}
}

func TestTheRestartsAfterANewAddressOutliveTheServer(t *testing.T) {
	t.Parallel()
	for _, step := range serverapps.Steps[serverapps.Restart] {
		for _, when := range moments {
			t.Run(when+" "+string(step), func(t *testing.T) {
				t.Parallel()
				r := newRig(t)
				r.address = firstAddress
				r.server()
				r.serve()
				r.holds("a")
				r.holds("b")
				r.advance(time.Minute)
				r.opensAt(otherAddress)
				r.cut(step, when, func(r *rig) serverapps.ServerJob {
					for range 2 {
						r.m.FollowAddresses(context.Background())
					}
					row := did[db.ServerJob](t)(r.st.Q.ServerJobLast(context.Background(), "app:a"))
					return did[serverapps.ServerJob](t)(r.m.Job(context.Background(), row.ID))
				})
				r.until("the other app", func() bool {
					r.m.FollowAddresses(t.Context())
					return len(did[[]db.ServerJob](t)(r.st.Q.ServerJobsRunning(t.Context()))) == 0 && r.restartsOf("b") == 1
				})
				r.until("a notice", func() bool { return len(r.moved()) > 0 })
				for _, name := range []string{"a", "b"} {
					if x := r.rowOf(name); x.Address != otherAddress || x.State != string(serverapps.Running) || r.restartsOf(name) != 1 {
						t.Errorf("%+v", x)
					}
				}
				if n := r.moved(); len(n) != 1 || !slices.Equal(n[0].Apps, []string{"a", "b"}) {
					t.Errorf("%+v", n)
				}
			})
		}
	}
}

func TestAStartWithANewAddressStopsWhatRunsWithTheOldOne(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.address = firstAddress
	r.server()
	r.serve()
	r.holds(app)
	r.advance(time.Minute)
	r.box.ill(r.row().Plan, run.ServiceState{State: run.Failing})
	r.is(app, serverapps.Failing, serverapps.CodeUnhealthy)
	r.box.well(r.row().Plan)
	r.opensAt(otherAddress)
	r.box.mu.Lock()
	r.box.calls = nil
	r.box.mu.Unlock()
	r.done(r.m.Start(t.Context(), app, owner))
	r.box.mu.Lock()
	calls := slices.Clone(r.box.calls)
	r.box.mu.Unlock()
	if !slices.Equal(calls, []string{"prepare", "stop", "start"}) || r.row().Address != otherAddress {
		t.Error(calls, r.row().Address)
	}
}

func TestAnAppThatWaitsForMemoryGoesOnWaitingWithANewAddress(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.address = firstAddress
	r.server()
	r.serve()
	r.holds(app)
	r.advance(time.Minute)
	hash := r.row().Plan
	r.box.mu.Lock()
	r.box.why = run.WhyRoom
	r.box.mu.Unlock()
	r.box.ill(hash, run.ServiceState{State: run.Failing})
	r.is(app, serverapps.Failing, serverapps.CodeMemory)
	r.opensAt(otherAddress)
	for range 3 {
		r.m.FollowAddresses(t.Context())
	}
	if n := r.restartsOf(app); n != 0 {
		t.Fatal("restarts:", n)
	}
	r.box.well(hash)
	r.is(app, serverapps.Running, "")
	for range 2 {
		r.m.FollowAddresses(t.Context())
	}
	r.until("the restart", func() bool { return r.row().Address == otherAddress })
	r.ended(r.job().ID)
	r.sound()
}

func TestTheInnerHostOfAnAppIsKept(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	host := "localhost:80"
	r.box.says = func(s *run.AppState) { s.Host = host }
	r.server()
	r.serve()
	r.installed(version("1"))
	if got := r.row().InnerHost; got != "localhost:80" {
		t.Fatal(got)
	}
	r.box.mu.Lock()
	host = ""
	r.box.mu.Unlock()
	r.ended(order((*serverapps.Manager).Restart)(r).ID)
	if got := r.row().InnerHost; got != "localhost:80" {
		t.Error("a machine that has not looked yet made it forgotten", got)
	}
	r.installed(version("2"))
	if got := r.row().InnerHost; got != "" {
		t.Error("another version keeps it", got)
	}
	r.box.mu.Lock()
	host = "localhost"
	r.box.mu.Unlock()
	r.advance(time.Minute)
	r.m.Look(t.Context())
	if got := r.row().InnerHost; got != "localhost" {
		t.Error(got)
	}
}

func TestAnEngineThatRefusesIsToldAndRestartedOnce(t *testing.T) {
	t.Parallel()
	r := started(t)
	hashes := []string{r.install("a"), r.install("b")}
	r.advance(time.Minute)
	refuse := func(others run.State) {
		r.box.mu.Lock()
		r.box.why = run.WhyEngine
		r.box.mu.Unlock()
		r.box.ill(hashes[0], run.ServiceState{State: run.Failing})
		r.box.ill(hashes[1], run.ServiceState{State: others})
	}
	refuse(run.Starting)
	r.m.Look(t.Context())
	r.mu.Lock()
	early := len(r.restarts)
	r.mu.Unlock()
	if early != 0 {
		t.Fatal("the engine was restarted under an app that runs")
	}
	refuse(run.Failing)
	for range 4 {
		r.advance(11 * time.Minute)
		r.m.Look(t.Context())
	}
	r.is("a", serverapps.Failing, serverapps.CodeEngine)
	told := r.notices()
	if len(told) != 1 || told[0].Kind != serverapps.NoticeEngine || told[0].App != "" {
		t.Errorf("%+v", told)
	}
	r.mu.Lock()
	n := len(r.restarts)
	r.mu.Unlock()
	if n != 1 {
		t.Error("restarts:", n)
	}
	for _, h := range hashes {
		r.box.ill(h, run.ServiceState{State: run.Starting})
	}
	r.is("a", serverapps.Starting, "")
}

func TestAMoveOfPopcanIsNoTroubleOfANewAddress(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	var log bytes.Buffer
	r.address, r.log = firstAddress, &log
	r.server()
	r.serve()
	r.holds("a")
	r.stop()
	if err := r.st.Q.PutSetting(t.Context(), db.PutSettingParams{Key: machines.Setting, Value: "true"}); err != nil {
		t.Fatal(err)
	}
	if err := r.st.Q.ServerJobCreate(t.Context(), db.ServerJobCreateParams{ID: "sjob_aaaaaaaaaaaaaaaa", Thing: machines.MainJobs, Kind: "main-move", Step: "warm", Data: "{}", Actor: "owner", StartedAt: 1}); err != nil {
		t.Fatal(err)
	}
	r.advance(time.Minute)
	r.opensAt(otherAddress)
	for range 3 {
		r.m.FollowAddresses(t.Context())
	}
	if r.restartsOf("a") != 0 || strings.Contains(log.String(), "was not restarted") {
		t.Error(log.String())
	}
}
