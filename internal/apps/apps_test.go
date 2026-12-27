package apps

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/apphistory"
	"github.com/popcan-app/popcan/internal/appinstall"
	"github.com/popcan-app/popcan/internal/apppolicy"
	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/work"
)

type finder struct{ all []appupdates.Update }

func (f *finder) Find(pkg string) (appupdates.Update, bool) {
	i := slices.IndexFunc(f.all, func(u appupdates.Update) bool { return u.Package == pkg })
	if i < 0 {
		return appupdates.Update{}, false
	}
	return f.all[i], true
}

func (f *finder) Open(context.Context, string) (appupdates.Update, io.ReadCloser, error) {
	return appupdates.Update{}, nil, appupdates.ErrFetch
}
func (f *finder) Updates() []appupdates.Update { return f.all }
func (f *finder) Done(string)                  {}

type env struct {
	*testing.T
	p     *fake.Provider
	m     *fleet.Manager
	st    *store.Store
	s     *Service
	jobs  *appinstall.Service
	up    *finder
	works []work.View
	slot  slots.Snapshot
	now   time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	e := &env{T: t, st: st, up: &finder{}, now: time.Unix(1_700_000_000, 0)}
	now := func() time.Time { return e.now }
	e.p = fake.New(time.Now)
	e.p.SetInitial(func() deviceapitest.State {
		s := deviceapitest.Default()
		s.Features = append(s.Features, deviceapi.FeatureProfiles, deviceapi.FeatureStorage)
		s.Storage = &deviceapi.Storage{DataBytes: 41 << 30, DataTotal: 128 << 30}
		s.Apps = []deviceapi.App{{Package: "com.example.zebra", Label: "Zebra"}, {Package: "com.example.ant", Label: "ant"}, {Package: "com.example.quiet", Label: "Quiet", Hidden: true}}
		s.Packages = []deviceapi.Package{
			{Package: "com.example.zebra", VersionCode: 2, VersionName: "2.0", Enabled: true},
			{Package: "com.example.ant", VersionCode: 1, Enabled: true},
			{Package: "com.example.off", VersionCode: 1},
			{Package: "com.example.quiet", Enabled: true},
			{Package: "com.example.core", System: true},
		}
		s.Tasks = []deviceapi.Task{{Package: "com.example.ant"}}
		return s
	})
	e.m = fleet.New(fleet.Options{Provider: e.p, Queries: st.Q})
	t.Cleanup(func() { _ = e.m.Close(); _ = e.p.Close(); _ = st.Close() })
	if _, err := e.m.EnsurePhone(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(e.m.Start(t.Context()), e.m.WaitReady(t.Context(), 20*time.Second)); err != nil {
		t.Fatal(err)
	}
	e.jobs = appinstall.New(appinstall.Options{
		Phone: e.m, Queries: st.Q, Updates: e.up, Now: now, Log: slog.New(slog.DiscardHandler),
		Source: func(context.Context, string) (catalogue.Source, bool) { return nil, false },
		Busy:   func(context.Context, string) string { return "" }, Backs: func(context.Context) bool { return false }, Auto: func(context.Context) bool { return false }, Quiet: func(context.Context) bool { return false },
	})
	e.s = New(Options{
		Phone: e.m, Queries: st.Q, Now: now, History: apphistory.New(st.Q, now), Jobs: e.jobs, Updates: e.up.Updates, Policy: apppolicy.New(st.Q, now),
		Works: func() []work.View { return e.works }, Slots: func() slots.Snapshot { return e.slot },
		Sources: func(context.Context) ([]appupdates.Source, error) {
			return []appupdates.Source{{ID: "src", Name: "Example repo", CheckedAt: 5}}, nil
		},
		News: func(_ context.Context, source, pkg string, code int64) []catalogue.Block {
			return []catalogue.Block{{Kind: "paragraph", Text: source + " " + pkg}}
		},
		Rules:     func(context.Context, string) ([]asks.AppRule, error) { return nil, nil },
		Approvals: "agent", Colour: func([]byte) string { return "#112233" }, Auto: func(context.Context) bool { return false },
	})
	if err := e.s.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) view() (AppOverview, map[string]AppRow) {
	e.Helper()
	o, err := e.s.Overview(e.Context(), true)
	if err != nil {
		e.Fatal(err)
	}
	out := map[string]AppRow{}
	for _, r := range o.Apps {
		out[r.App] = r
	}
	return o, out
}

func TestTheListHoldsWhatTheOwnerCanOpen(t *testing.T) {
	e := newEnv(t)
	o, rows := e.view()
	var order []string
	for _, r := range o.Apps {
		order = append(order, r.App)
	}
	if want := []string{"com.example.ant", "com.example.off", "com.example.zebra"}; !slices.Equal(order, want) {
		t.Fatal(order)
	}
	if rows["com.example.off"].State != StateOff || rows["com.example.zebra"].State != StateReady || rows["com.example.zebra"].Colour != "#112233" || o.Phone.AllBytes != 128<<30 {
		t.Fatalf("%+v %+v", rows, o.Phone)
	}
	e.p.Device(fleet.PhoneID).Update(func(s *deviceapitest.State) {
		s.Packages = slices.DeleteFunc(s.Packages, func(p deviceapi.Package) bool { return p.Package == "com.example.ant" })
		s.Packages[0].Enabled = false
		s.Apps = nil
	})
	if err := e.s.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	_, rows = e.view()
	if z := rows["com.example.zebra"]; len(rows) != 2 || z.State != StateOff || z.Label != "Zebra" {
		t.Fatalf("%+v", rows)
	}
	if err := e.m.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if o, rows = e.view(); len(rows) != 2 || o.Phone.State == "running" {
		t.Fatalf("%+v", o)
	}
}

func TestStatesByUrgency(t *testing.T) {
	e := newEnv(t)
	const z = "com.example.zebra"
	is := func(want string) AppRow {
		t.Helper()
		_, rows := e.view()
		if rows[z].State != want {
			t.Fatalf("%s instead of %s: %+v", rows[z].State, want, rows[z])
		}
		return rows[z]
	}
	e.works = []work.View{{ID: "w2", Kind: work.KindRun, Label: "Backup", Waiting: &work.WaitView{Position: 2, Since: 7, Need: []work.LeaseView{{Apps: []string{z}}}}}}
	if r := is(StateNext); r.Next.Position != 2 || r.Next.Since != 7 || r.Next.Kind != apphistory.KindSkill {
		t.Fatalf("%+v", r.Next)
	}
	e.up.all = []appupdates.Update{{Package: z, Source: "src", Version: appupdates.Version{VersionCode: 3, VersionName: "3.0", Size: 9}}}
	if _, err := e.jobs.Update(t.Context(), z, appinstall.By{Kind: apphistory.KindOwner}); err != nil {
		t.Fatal(err)
	}
	if r := is(StateInstalling); r.Update == nil || r.Job == nil || r.Next == nil {
		t.Fatalf("%+v", r)
	}
	e.works = append(e.works, work.View{ID: "w1", Kind: work.KindChat, Label: "Find a train", Leases: []work.LeaseView{{Display: 3, Apps: []string{z}, Paused: true}}})
	e.s.Seen(t.Context(), z, apphistory.Who{Kind: apphistory.KindAgent, Label: "Built-in agent", Work: "w1", Chat: "chat_a"}, true)
	if r := is(StateAgent); r.Use.Display != 3 || r.Use.Label != "Built-in agent" || r.Use.Title != "Find a train" || r.Use.Chat != "chat_a" || !r.Use.Paused {
		t.Fatalf("%+v", r.Use)
	}
	for _, q := range []string{
		`INSERT INTO inbox_items (id, kind, source, sender, sender_key, title, created_at) VALUES ('n1', 'notification', 'app', 'Zebra', 'app:com.example.zebra', 'Hello', 1)`,
		`INSERT INTO signin_requests (id, caller, app, label, fields, status, created_at, expires_at) VALUES ('s1', 'x', 'com.example.zebra', 'Zebra', '[]', 'pending', 1, 1800000000)`,
	} {
		if _, err := e.st.DB.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	if r := is(StateAsk); r.Unread != 1 || len(r.Asks) != 1 || r.Asks[0].Kind != "sign-in" {
		t.Fatalf("%+v", r)
	}
	o, err := e.s.Overview(t.Context(), false)
	if err != nil || o.Asks != 0 || o.Apps[2].Unread != 0 || o.Apps[2].State != StateAgent {
		t.Fatalf("%+v %v", o, err)
	}
}

func TestTheOwnersAppAndItsHistory(t *testing.T) {
	e := newEnv(t)
	if f := e.s.Front(t.Context()); f != "" {
		t.Fatal(f)
	}
	if e.s.Anyone() != "" {
		t.Fatal("somebody is there")
	}
	e.slot.OwnerPresent = true
	if e.s.Anyone() != appinstall.Owner {
		t.Fatal("the owner is not seen")
	}
	if _, rows := e.view(); rows["com.example.ant"].State != StateYou || e.s.Busy(t.Context(), "com.example.ant") != appinstall.Owner {
		t.Fatalf("%+v", rows)
	}
	if e.s.Busy(t.Context(), "com.example.zebra") != "" {
		t.Fatal("busy without a user")
	}
	e.works = []work.View{{Leases: []work.LeaseView{{Apps: []string{"com.example.zebra@10"}}}}}
	if e.s.Busy(t.Context(), "com.example.zebra") != appinstall.Agent {
		t.Fatal("a copy in use does not hold the package")
	}
}

func TestAStepThatWaitsInAChatIsShownAtItsApp(t *testing.T) {
	e := newEnv(t)
	const z, a = "com.example.zebra", "com.example.ant"
	e.works = []work.View{{ID: "w1", Kind: work.KindChat, Leases: []work.LeaseView{{Apps: []string{a, z}}}}}
	e.s.Seen(t.Context(), a, apphistory.Who{Kind: apphistory.KindAgent, Work: "w1", Chat: "chat_a"}, true)
	e.s.Seen(t.Context(), z, apphistory.Who{Kind: apphistory.KindAgent, Work: "w1", Chat: "chat_a"}, true)
	for i, v := range []string{"'agent', 'pending', 'chat_a', 1800000000", "'agent', 'pending', 'chat_b', 1800000000", "'mail', 'pending', 'chat_a', 1800000000", "'agent', 'allowed', 'chat_a', 1800000000", "'agent', 'pending', 'chat_a', 5"} {
		q := fmt.Sprintf(`INSERT INTO inbox_items (id, kind, source, sender, sender_key, title, created_at, asker, status, chat, expires_at) VALUES ('n%d', 'approval', 'agent', 'Agent', 'agent:x', 'Pay?', 1, %s)`, i, v)
		if _, err := e.st.DB.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	if o, rows := e.view(); o.Asks != 1 || rows[z].State != StateAsk || len(rows[z].Asks) != 1 || rows[z].Asks[0].Item != "n0" || rows[a].State != StateAgent {
		t.Fatalf("%+v %+v", rows[z], rows[a])
	}
	if o, err := e.s.Overview(t.Context(), false); err != nil || o.Asks != 0 {
		t.Fatal(o.Asks, err)
	}
}

func TestALaunchThatFailedMakesNoCopy(t *testing.T) {
	e := newEnv(t)
	who := apphistory.Who{Kind: apphistory.KindAgent, Work: "w1"}
	e.s.Seen(t.Context(), "com.example.ant@10", who, false)
	if _, rows := e.view(); len(rows) != 3 {
		t.Fatalf("%+v", rows)
	}
	e.s.Seen(t.Context(), "com.example.ant@10", who, true)
	if _, rows := e.view(); len(rows) != 4 {
		t.Fatalf("%+v", rows)
	}
}

func TestAnOwnerWhoseAppIsNotKnownIsNotDisturbed(t *testing.T) {
	e := newEnv(t)
	e.slot.OwnerPresent = true
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if by := e.s.Busy(ctx, "com.example.zebra"); by != appinstall.Owner {
		t.Fatalf("%q", by)
	}
	e.now = e.now.Add(frontFor)
	if by := e.s.Busy(t.Context(), "com.example.zebra"); by != "" {
		t.Fatal(by)
	}
}

func TestTheNumberOfUpdatesIsTheNumberOfTheList(t *testing.T) {
	e := newEnv(t)
	e.up.all = []appupdates.Update{{Package: "com.example.zebra", Version: appupdates.Version{VersionCode: 3}}, {Package: "com.example.service", Version: appupdates.Version{VersionCode: 2}}}
	l, err := e.s.UpdateList(t.Context())
	if o, _ := e.view(); err != nil || o.Updates != len(l.Items) || o.Updates != 2 {
		t.Fatal(o.Updates, len(l.Items), err)
	}
}

func TestAPhoneThatDoesNotAnswerIsNotAskedAtEveryLook(t *testing.T) {
	e := newEnv(t)
	e.now = e.now.Add(time.Hour)
	if !e.s.mayTry() || e.s.mayTry() {
		t.Fatal("asked twice at once")
	}
	e.now = e.now.Add(tryAgain)
	if !e.s.mayTry() {
		t.Fatal("never asked again")
	}
}

func TestAProfileThatIsGoneTakesItsCopies(t *testing.T) {
	e := newEnv(t)
	e.s.Copied(t.Context(), "com.example.ant", 10)
	e.s.Copied(t.Context(), "com.example.ant", 0)
	if _, rows := e.view(); rows["com.example.ant@10"].Label != "ant" || len(rows) != 4 {
		t.Fatalf("%+v", rows)
	}
	if err := e.s.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, rows := e.view(); len(rows) != 3 {
		t.Fatalf("%+v", rows)
	}
}

func TestAnAppOnlyAProfileHasIsListedThere(t *testing.T) {
	e := newEnv(t)
	e.p.Device(fleet.PhoneID).Update(func(s *deviceapitest.State) {
		s.Features = append(s.Features, deviceapi.FeaturePackageUsers)
		s.Profiles = []deviceapi.AndroidProfile{{User: 0, Type: "owner", Running: true}, {User: 10, Name: "Second", Running: true}}
		s.Packages = append(s.Packages, deviceapi.Package{Package: "com.example.shop", VersionCode: 3, Enabled: true, Users: []int{10}})
		s.Packages[1].Users = []int{0, 10}
	})
	if err := e.m.Restart(t.Context()); err != nil {
		t.Fatal(err)
	}
	for range 200 {
		if d, err := e.m.Get(t.Context()); err == nil && d.Ready && slices.Contains(d.Features, deviceapi.FeaturePackageUsers) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := e.s.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.s.Named(t.Context(), "com.example.shop", "Shop")
	_, rows := e.view()
	if _, main := rows["com.example.shop"]; main || rows["com.example.shop@10"].Label != "Shop" || rows["com.example.ant@10"].Label != "ant" || rows["com.example.ant"].User != 0 {
		t.Fatalf("%+v", rows)
	}
}

func TestTheUpdateListSaysWhatIsNew(t *testing.T) {
	e := newEnv(t)
	e.up.all = []appupdates.Update{
		{Package: "com.example.zebra", Source: "src", Version: appupdates.Version{VersionCode: 3}},
		{Package: "com.example.ant", Source: "src", Version: appupdates.Version{VersionCode: 1}},
	}
	if _, err := e.jobs.Update(t.Context(), "com.example.zebra", appinstall.By{Kind: apphistory.KindOwner}); err != nil {
		t.Fatal(err)
	}
	l, err := e.s.UpdateList(t.Context())
	if err != nil || len(l.Items) != 1 || l.Items[0].SourceName != "Example repo" || l.Items[0].WhatsNew[0].Text != "src com.example.zebra" || l.Items[0].Job == nil || l.CheckedAt != 5 || l.Auto {
		t.Fatalf("%+v %v", l, err)
	}
	e.jobs.Pass(t.Context())
	if l, err = e.s.UpdateList(t.Context()); err != nil || l.Items[0].Job != nil || l.Items[0].Failed == nil || l.Items[0].Failed.Reason != "unreachable" {
		t.Fatalf("%+v %v", l.Items, err)
	}
}

func TestAppsFromAFileAreNamedUntilASourceHasANewerOne(t *testing.T) {
	e := newEnv(t)
	brought := func(id, app, kind string, code, at int64) {
		t.Helper()
		if _, err := e.st.Q.AppJobAdd(t.Context(), db.AppJobAddParams{ID: id, App: app, Kind: kind, VersionCode: code, Permissions: "{}", Signers: "[]", CreatedAt: at, UpdatedAt: at}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.st.Q.AppJobFinish(t.Context(), db.AppJobFinishParams{ID: id, Status: appinstall.Done, Now: at}); err != nil {
			t.Fatal(err)
		}
	}
	brought("job_1", "com.example.zebra", "file", 2, 10)
	brought("job_2", "com.example.ant", "file", 1, 10)
	brought("job_3", "com.example.ant", "update", 1, 20)
	brought("job_4", "com.example.gone", "file", 1, 10)
	l, err := e.s.UpdateList(t.Context())
	if err != nil || len(l.Files) != 1 || l.Files[0].Package != "com.example.zebra" || l.Files[0].VersionName != "2.0" {
		t.Fatalf("%+v %v", l.Files, err)
	}
	e.up.all = []appupdates.Update{{Package: "com.example.zebra", Source: "src", Version: appupdates.Version{VersionCode: 3}}}
	if l, err = e.s.UpdateList(t.Context()); err != nil || len(l.Files) != 0 || len(l.Items) != 1 {
		t.Fatalf("%+v %v", l, err)
	}
}

func TestPanelsHearOfChangesOnly(t *testing.T) {
	e := newEnv(t)
	if got := e.s.look(t.Context(), [32]byte{}); got != [32]byte{} {
		t.Fatal("looked without a listener")
	}
	srv := httptest.NewServer(http.HandlerFunc(e.s.stream))
	defer srv.Close()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	buf := make([]byte, 64)
	if n, _ := res.Body.Read(buf); !strings.HasPrefix(string(buf[:n]), "retry") {
		t.Fatal(string(buf[:n]))
	}
	first := e.s.look(t.Context(), [32]byte{})
	if n, _ := res.Body.Read(buf); !strings.Contains(string(buf[:n]), "event: changed") || strings.Contains(string(buf[:n]), "example") {
		t.Fatal(string(buf[:n]))
	}
	e.now = e.now.Add(time.Minute)
	if e.s.look(t.Context(), first) != first {
		t.Fatal("time alone is a change")
	}
	e.s.Copied(t.Context(), "com.example.ant", 11)
	if e.s.look(t.Context(), first) == first {
		t.Fatal("a change was missed")
	}
	e.s.CloseStreams()
	if _, err := io.ReadAll(res.Body); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := e.s.bell.Listen(""); ok {
		t.Fatal("a stream opened on a server that stops")
	}
}

// TestALookFromBeforeAChangeDoesNotUndoIt has an app copied and another one removed while the phone is read.
func TestALookFromBeforeAChangeDoesNotUndoIt(t *testing.T) {
	e := newEnv(t)
	e.view()
	came := e.s.came
	packages := []deviceapi.Package{{Package: "com.example.zebra", VersionCode: 2, Enabled: true, Users: []int{0}}, {Package: "com.example.ant", VersionCode: 1, Enabled: true, Users: []int{0}}}
	list := []deviceapi.App{{Package: "com.example.zebra", Label: "Zebra"}, {Package: "com.example.ant", Label: "ant"}}
	keep := func(came int) bool {
		t.Helper()
		stale, err := e.s.keep(t.Context(), came, list, packages, map[int64]bool{0: true, 10: true}, true, true)
		if err != nil {
			t.Fatal(err)
		}
		return stale
	}
	if keep(came) {
		t.Fatal("nothing changed")
	}
	e.s.Copied(t.Context(), "com.example.ant", 10)
	e.s.Removed(t.Context(), "com.example.zebra")
	if !keep(came) {
		t.Error("what the phone said before is taken for what it has now")
	}
	rows, err := e.st.Q.AppFaceList(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	have := []string{}
	for _, r := range rows {
		have = append(have, r.App)
	}
	slices.Sort(have)
	if !slices.Contains(have, "com.example.ant@10") || slices.Contains(have, "com.example.zebra") {
		t.Error(have)
	}
}
