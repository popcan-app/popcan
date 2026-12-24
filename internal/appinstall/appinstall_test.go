package appinstall

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/apphistory"
	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store"
)

const notes = "com.example.journal"

var (
	signer = strings.Repeat("a", 64)
	other  = strings.Repeat("b", 64)
	owner  = By{Kind: apphistory.KindOwner, Actor: "owner"}
)

func sum(b string) string {
	h := sha256.Sum256([]byte(b))
	return hex.EncodeToString(h[:])
}

type updates struct {
	mu   sync.Mutex
	all  map[string]appupdates.Update
	body map[string]string
	err  error
}

func (u *updates) Find(p string) (appupdates.Update, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	x, ok := u.all[p]
	return x, ok
}

func (u *updates) Open(_ context.Context, p string) (appupdates.Update, io.ReadCloser, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	x, ok := u.all[p]
	if u.err != nil {
		return x, nil, u.err
	}
	if !ok {
		return x, nil, appupdates.ErrNotFound
	}
	return x, io.NopCloser(strings.NewReader(u.body[p])), nil
}

func (u *updates) Updates() []appupdates.Update {
	u.mu.Lock()
	defer u.mu.Unlock()
	out := []appupdates.Update{}
	for _, x := range u.all {
		out = append(out, x)
	}
	return out
}

func (u *updates) Done(p string) {
	u.mu.Lock()
	delete(u.all, p)
	u.mu.Unlock()
}

type shop struct {
	catalogue.Source
	body string
	v    catalogue.Version
	sha  string
	pkg  string
	err  error
}

func (s *shop) Open(context.Context, string, int64) (catalogue.Download, error) {
	if s.err != nil {
		return catalogue.Download{}, s.err
	}
	return catalogue.Download{Package: s.pkg, Version: s.v, SHA256: s.sha, Size: int64(len(s.body)), Body: io.NopCloser(strings.NewReader(s.body))}, nil
}

type env struct {
	*testing.T
	p       *fake.Provider
	m       *fleet.Manager
	st      *store.Store
	u       *updates
	s       *Service
	now     time.Time
	busy    string
	user    atomic.Pointer[string]
	anyone  string
	auto    bool
	quiet   bool
	held    atomic.Bool
	sources map[string]catalogue.Source
	log     []string
	backup  error
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	e := &env{T: t, st: st, now: time.Unix(1_700_000_000, 0), u: &updates{all: map[string]appupdates.Update{}, body: map[string]string{}}, sources: map[string]catalogue.Source{}}
	e.p = fake.New(time.Now)
	e.p.SetInitial(func() deviceapitest.State {
		s := deviceapitest.Default()
		s.Features = append(s.Features, deviceapi.FeaturePackageSigners)
		s.System.APKs = map[string]deviceapi.Package{
			sum("notes 2"):     {Package: notes, VersionCode: 2, VersionName: "2.0", Signers: []string{signer}},
			sum("notes 3"):     {Package: notes, VersionCode: 3, VersionName: "3.0", Signers: []string{signer}},
			sum("notes 1"):     {Package: notes, VersionCode: 1, VersionName: "1.0", Signers: []string{signer}},
			sum("notes other"): {Package: notes, VersionCode: 4, VersionName: "4.0", Signers: []string{other}},
			sum("maps 1"):      {Package: "com.example.maps", VersionCode: 1, VersionName: "1.0", Signers: []string{signer}},
		}
		s.Packages = append(s.Packages, deviceapi.Package{Package: notes, VersionCode: 2, VersionName: "2.0", Signers: []string{signer}, Enabled: true})
		return s
	})
	e.m = fleet.New(fleet.Options{Provider: e.p, Queries: st.Q})
	t.Cleanup(func() { _ = e.m.Close(); _ = e.p.Close(); _ = st.Close() })
	if _, err := e.m.EnsurePhone(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.start()
	e.s = e.service()
	return e
}

func (e *env) start() {
	e.Helper()
	if err := errors.Join(e.m.Start(e.Context()), e.m.WaitReady(e.Context(), 20*time.Second)); err != nil {
		e.Fatal(err)
	}
}

func (e *env) service() *Service {
	return New(Options{
		Phone: e.m, Queries: e.st.Q, Updates: e.u, Now: func() time.Time { return e.now }, Log: slog.New(slog.DiscardHandler), Arch: "x86_64", Look: 20 * time.Millisecond,
		Source: func(_ context.Context, id string) (catalogue.Source, bool) { s, ok := e.sources[id]; return s, ok },
		Busy: func(context.Context, string) string {
			if u := e.user.Load(); u != nil {
				return *u
			}
			return e.busy
		},
		Auto:   func(context.Context) bool { return e.auto },
		Quiet:  func(context.Context) bool { return e.quiet },
		Held:   e.held.Load,
		Backs:  func(context.Context) bool { return true },
		Anyone: func() string { return e.anyone },
		BeforeUpdate: func(_ context.Context, what string) error {
			e.log = append(e.log, "backup "+what)
			return e.backup
		},
		Permit: func(_ context.Context, pkg, group, level string) error {
			e.log = append(e.log, "permit "+pkg+" "+group+" "+level)
			return nil
		},
		Audit: func(_ context.Context, actor, action, target string, _ int) {
			e.log = append(e.log, "audit "+actor+" "+action+" "+target)
		},
		History: func(_ context.Context, app, action string, who apphistory.Who, code string) {
			e.log = append(e.log, "history "+who.Kind+" "+action+" "+app+" "+code)
		},
	})
}

func (e *env) offer(body string, code int64) {
	e.u.all[notes] = appupdates.Update{Package: notes, InstalledCode: 2, Source: "src", Version: appupdates.Version{Package: notes, VersionCode: code, VersionName: "3.0", SHA256: sum(body), Size: int64(len(body)), Signers: []string{signer}}}
	e.u.body[notes] = body
}

func (e *env) job(id string) AppJob {
	e.Helper()
	r, err := e.st.Q.AppJobGet(e.Context(), id)
	if err != nil {
		e.Fatal(err)
	}
	return view(r)
}

func (e *env) installed(pkg string) int64 {
	for _, p := range e.p.Device(fleet.PhoneID).State().Packages {
		if p.Package == pkg {
			return p.VersionCode
		}
	}
	return 0
}

func (e *env) uploads() int {
	e.Helper()
	n := 0
	if err := e.m.Do(e.Context(), func(c *deviceapi.Client) error {
		us, err := c.Uploads(e.Context())
		n = len(us)
		return err
	}); err != nil {
		e.Fatal(err)
	}
	return n
}

func TestAnUpdateWaitsForWhoeverUsesTheApp(t *testing.T) {
	e := newEnv(t)
	e.offer("notes 3", 3)
	e.busy = Agent
	j, err := e.s.Update(t.Context(), notes, owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Update(t.Context(), notes, owner); !errors.Is(err, ErrActive) {
		t.Fatal(err)
	}
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Status != Waiting || j.Reason != Agent || e.installed(notes) != 2 {
		t.Fatalf("%+v", j)
	}
	e.busy = ""
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Status != Done || e.installed(notes) != 3 {
		t.Fatalf("%+v", j)
	}
	want := []string{"backup app:" + notes, "audit owner app-updated " + notes, "history owner updated " + notes + " 3.0"}
	if !slices.Equal(e.log, want) {
		t.Fatal(e.log)
	}
	if _, ok := e.u.Find(notes); ok || e.uploads() != 0 {
		t.Fatal("the update is still offered or its file is left")
	}
}

func TestTheBackupWaitsForEveryoneAndServesABatch(t *testing.T) {
	e := newEnv(t)
	e.offer("notes 3", 3)
	e.anyone = Agent
	if _, err := e.s.Update(t.Context(), notes, owner); err != nil {
		t.Fatal(err)
	}
	e.s.Pass(t.Context())
	if len(e.log) != 0 || e.installed(notes) != 2 {
		t.Fatal("the phone was stopped under another agent", e.log)
	}
	e.anyone = ""
	e.s.Pass(t.Context())
	e.u.all = map[string]appupdates.Update{}
	e.offer("notes other", 4)
	if _, err := e.s.Update(t.Context(), notes, owner); err != nil {
		t.Fatal(err)
	}
	e.s.Pass(t.Context())
	n := 0
	for _, l := range e.log {
		if strings.HasPrefix(l, "backup") {
			n++
		}
	}
	if n != 1 {
		t.Fatal(e.log)
	}
}

func TestAnInstallSurvivesARestart(t *testing.T) {
	e := newEnv(t)
	e.offer("notes 3", 3)
	j, err := e.s.Update(t.Context(), notes, owner)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.m.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Reason != PhoneOff {
		t.Fatalf("%+v", j)
	}
	for _, status := range []string{Downloading, Installing} {
		if _, err := e.st.DB.ExecContext(t.Context(), "UPDATE app_jobs SET status = ? WHERE id = ?", status, j.ID); err != nil {
			t.Fatal(err)
		}
		if err := e.st.Q.AppJobResume(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := e.job(j.ID); got.Status != Queued {
			t.Fatalf("%+v", got)
		}
	}
	e.start()
	e.s = e.service()
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Status != Done || e.installed(notes) != 3 {
		t.Fatalf("%+v", j)
	}
}

func TestAnInstallThatEndedDuringTheRestartIsDone(t *testing.T) {
	e := newEnv(t)
	e.offer("notes 2", 2)
	j, err := e.s.Update(t.Context(), notes, owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.DB.ExecContext(t.Context(), "UPDATE app_jobs SET status = 'installing', begun = 'over'"); err != nil {
		t.Fatal(err)
	}
	if err := e.st.Q.AppJobResume(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Status != Done || len(e.log) != 2 {
		t.Fatalf("%+v %v", j, e.log)
	}
}

func TestAFileThatIsNotWhatTheSourceSaidNeverGoesOn(t *testing.T) {
	for name, c := range map[string]struct {
		body, sha string
		code      int64
		reason    string
	}{
		"other bytes":   {"notes 3", sum("something"), 3, "checksum"},
		"other signer":  {"notes other", "", 4, string(OtherSigner)},
		"other app":     {"maps 1", "", 3, string(OtherApp)},
		"older":         {"notes 1", "", 3, string(Older)},
		"other version": {"notes 3", "", 5, "other-version"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.offer(c.body, c.code)
			if c.sha != "" {
				u := e.u.all[notes]
				u.Version.SHA256 = c.sha
				e.u.all[notes] = u
			}
			j, err := e.s.Update(t.Context(), notes, owner)
			if err != nil {
				t.Fatal(err)
			}
			e.s.Pass(t.Context())
			if j = e.job(j.ID); j.Status != Failed || j.Reason != c.reason || e.installed(notes) != 2 || e.uploads() != 0 {
				t.Fatalf("%+v", j)
			}
			if !slices.Contains(e.log, "history owner install-failed "+notes+" "+c.reason) {
				t.Fatal(e.log)
			}
		})
	}
}

func TestUpdatesInstallByThemselvesOnlyAtNight(t *testing.T) {
	e := newEnv(t)
	e.offer("notes 3", 3)
	e.quiet = true
	e.s.Pass(t.Context())
	e.auto, e.quiet = true, false
	e.s.Pass(t.Context())
	if a, l, err := e.s.Jobs(t.Context()); err != nil || len(a)+len(l) != 0 {
		t.Fatal(a, l, err)
	}
	e.quiet, e.backup = true, errors.New("no room")
	e.s.Pass(t.Context())
	e.s.Pass(t.Context())
	_, l, err := e.s.Jobs(t.Context())
	if err != nil || len(l) != 1 || l[0].Reason != "backup" || !l[0].Auto || l[0].By != "popcan" {
		t.Fatalf("%+v %v", l, err)
	}
	e.backup = nil
	e.now = e.now.Add(25 * time.Hour)
	e.s.Pass(t.Context())
	if e.installed(notes) != 3 {
		t.Fatal("not updated the next night")
	}
}

func TestNothingStartsWhileHeld(t *testing.T) {
	e := newEnv(t)
	e.offer("notes 3", 3)
	e.auto, e.quiet = true, true
	e.held.Store(true)
	e.s.Plan(t.Context())
	if a, _, _ := e.s.Jobs(t.Context()); len(a) != 0 {
		t.Fatal("planned while held", a)
	}
	if _, err := e.s.Update(t.Context(), notes, By{Kind: apphistory.KindOwner}); err != nil {
		t.Fatal(err)
	}
	e.s.Pass(t.Context())
	if e.installed(notes) != 2 || e.s.Working() || !e.s.Pending(t.Context()) {
		t.Fatal("a job started while held, or the queued one is not pending")
	}
	e.held.Store(false)
	e.s.Pass(t.Context())
	if e.installed(notes) != 3 || e.s.Pending(t.Context()) {
		t.Fatal("the job did not run after the hold")
	}
	e.offer("notes 3", 4)
	e.s.Plan(t.Context())
	if a, _, _ := e.s.Jobs(t.Context()); len(a) != 1 || !a[0].Auto {
		t.Fatal("plan did not start the automatic update", a)
	}
}

func TestAnAutomaticUpdateDoesNotRunIntoTheDay(t *testing.T) {
	e := newEnv(t)
	e.offer("notes 3", 3)
	e.auto, e.quiet, e.busy = true, true, Owner
	e.s.Pass(t.Context())
	e.quiet, e.busy = false, ""
	e.s.Pass(t.Context())
	a, l, err := e.s.Jobs(t.Context())
	if err != nil || len(a) != 0 || len(l) != 1 || l[0].Status != Cancelled || e.installed(notes) != 2 {
		t.Fatalf("%+v %+v %v", a, l, err)
	}
	e.quiet = true
	e.s.Pass(t.Context())
	if e.installed(notes) != 3 {
		t.Fatal("the next night did not try again")
	}
}

func TestInstallFromACatalogue(t *testing.T) {
	e := newEnv(t)
	e.sources["shop"] = &shop{body: "maps 1", sha: sum("maps 1"), pkg: "com.example.maps", v: catalogue.Version{Code: 1, Name: "1.0", Signers: []string{signer}}}
	if _, err := e.s.Install(t.Context(), "none", "x", "com.example.maps", "", catalogue.Version{}, owner, How{}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := e.s.Install(t.Context(), "shop", "x", "com.example.maps", "", catalogue.Version{}, owner, How{Permissions: map[string]string{"camera": "root"}}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	j, err := e.s.Install(t.Context(), "shop", "x", "com.example.maps", "Maps", catalogue.Version{}, owner, How{Permissions: map[string]string{"camera": "deny"}})
	if err != nil {
		t.Fatal(err)
	}
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Status != Done || j.VersionCode != 1 || e.installed("com.example.maps") != 1 {
		t.Fatalf("%+v", j)
	}
	want := []string{"permit com.example.maps camera deny", "audit owner app-installed com.example.maps", "history owner installed com.example.maps 1.0"}
	if !slices.Equal(e.log, want) {
		t.Fatal(e.log)
	}
	for _, c := range []struct {
		s      *shop
		reason string
		status string
	}{
		{&shop{err: catalogue.Unavailable(catalogue.ReasonUnreachable)}, "unreachable", Failed},
		{&shop{err: catalogue.Unavailable(catalogue.ReasonLoading)}, "source", Waiting},
		{&shop{err: catalogue.ErrNotFound}, "gone", Failed},
		{&shop{body: "notes 3", sha: sum("notes 3"), pkg: "com.example.maps"}, "other-app", Failed},
	} {
		e.sources["shop"] = c.s
		j, err := e.s.Install(t.Context(), "shop", "x", notes, "", catalogue.Version{Code: 3}, owner, How{})
		if err != nil {
			t.Fatal(err)
		}
		e.s.Pass(t.Context())
		if j = e.job(j.ID); j.Status != c.status || j.Reason != c.reason {
			t.Fatalf("%+v", j)
		}
		if c.status == Waiting {
			if err := e.s.Cancel(t.Context(), j.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	if j, err = e.s.Install(t.Context(), "shop", "x", notes, "", catalogue.Version{Code: 1}, owner, How{}); err != nil {
		t.Fatal(err)
	}
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Reason != "older" || e.installed(notes) != 2 {
		t.Fatalf("%+v", j)
	}
}

func (e *env) look(body, expected string) AppFile {
	e.Helper()
	f, err := e.s.Inspect(e.Context(), "../app.apk", int64(len(body)), expected, strings.NewReader(body))
	if err != nil {
		e.Fatal(err)
	}
	return f
}

func TestAFileIsComparedWithTheInstalledApp(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct {
		body, expected string
		want           Verdict
	}{
		{"maps 1", "", Fresh},
		{"notes 3", notes, Newer},
		{"notes 2", notes, Same},
		{"notes 1", notes, Older},
		{"notes other", "", OtherSigner},
		{"maps 1", notes, OtherApp},
	} {
		f := e.look(c.body, c.expected)
		if f.Verdict != c.want || f.Installable != c.want.Installs() || f.SHA256 != sum(c.body) || strings.Contains(f.Name, "/") {
			t.Fatalf("%+v", f)
		}
		if _, err := e.s.InstallFile(t.Context(), f.ID, owner, nil); !f.Installable && !errors.Is(err, ErrVerdict) {
			t.Fatal(f.Verdict, err)
		}
	}
	if e.uploads() > maxFiles {
		t.Fatal("too many files on the phone")
	}
}

func TestAFileInstallsOnceAndByItsID(t *testing.T) {
	e := newEnv(t)
	f := e.look("notes 3", notes)
	j, err := e.s.InstallFile(t.Context(), f.ID, owner, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.InstallFile(t.Context(), f.ID, owner, nil); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Status != Done || e.installed(notes) != 3 {
		t.Fatalf("%+v", j)
	}
}

func TestAFileExpires(t *testing.T) {
	e := newEnv(t)
	f := e.look("notes 3", notes)
	e.now = e.now.Add(FileTTL)
	if _, err := e.s.InstallFile(t.Context(), f.ID, owner, nil); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	e.s.Pass(t.Context())
	if e.uploads() != 0 {
		t.Fatal("the file is still on the phone")
	}
	for range maxFiles + 2 {
		f = e.look("notes 3", notes)
		e.now = e.now.Add(time.Second)
	}
	if e.uploads() != maxFiles {
		t.Fatal(e.uploads())
	}
	if err := e.s.DropFile(t.Context(), f.ID); err != nil || e.uploads() != maxFiles-1 {
		t.Fatal(err, e.uploads())
	}
	f = e.look("notes 3", notes)
	j, err := e.s.InstallFile(t.Context(), f.ID, owner, nil)
	if err != nil {
		t.Fatal(err)
	}
	e.s.discard(t.Context(), f.upload)
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Reason != "expired" {
		t.Fatalf("%+v", j)
	}
}

func TestSwappedBytesAreRefused(t *testing.T) {
	e := newEnv(t)
	f := e.look("notes 3", notes)
	if _, err := e.m.Upload(t.Context(), deviceapi.UploadHeader{ID: f.upload, Name: "x.apk", Size: 11}, strings.NewReader("notes other")); err != nil {
		t.Fatal(err)
	}
	j, err := e.s.InstallFile(t.Context(), f.ID, owner, nil)
	if err != nil {
		t.Fatal(err)
	}
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Status != Failed || e.installed(notes) != 2 {
		t.Fatalf("%+v", j)
	}
}

func TestOneInstallAtATimeAndCancelling(t *testing.T) {
	e := newEnv(t)
	e.offer("notes 3", 3)
	all, err := e.s.UpdateAll(t.Context(), owner)
	if err != nil || len(all) != 1 {
		t.Fatal(all, err)
	}
	if again, err := e.s.UpdateAll(t.Context(), owner); err != nil || len(again) != 0 {
		t.Fatal(again, err)
	}
	if _, err := e.s.Update(t.Context(), notes, owner); !errors.Is(err, ErrActive) {
		t.Fatal(err)
	}
	if err := e.s.Cancel(t.Context(), all[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := e.s.Cancel(t.Context(), all[0].ID); !errors.Is(err, ErrActive) {
		t.Fatal(err)
	}
	if err := e.s.Cancel(t.Context(), "job_x"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	e.s.Pass(t.Context())
	if e.installed(notes) != 2 {
		t.Fatal("a cancelled update was installed")
	}
}

func TestInspectRefusesBadSizesAndAnOffPhone(t *testing.T) {
	e := newEnv(t)
	for _, size := range []int64{0, -1, deviceapi.MaxUploadSize + 1} {
		if _, err := e.s.Inspect(t.Context(), "a", size, "", bytes.NewReader(nil)); !errors.Is(err, ErrInvalid) {
			t.Fatal(size, err)
		}
	}
	if _, err := e.s.Inspect(t.Context(), "a", 5, "", strings.NewReader("a")); err == nil {
		t.Fatal("a short body was accepted")
	}
	if err := e.m.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Inspect(t.Context(), "a", 1, "", strings.NewReader("a")); !errors.Is(err, ErrPhoneOff) {
		t.Fatal(err)
	}
}

func TestAnUpdateDoesNotBringARemovedAppBack(t *testing.T) {
	e := newEnv(t)
	e.offer("notes 3", 3)
	e.busy = Agent
	j, err := e.s.Update(t.Context(), notes, owner)
	if err != nil {
		t.Fatal(err)
	}
	e.s.Pass(t.Context())
	e.p.Device(fleet.PhoneID).Update(func(s *deviceapitest.State) {
		s.Packages = slices.DeleteFunc(s.Packages, func(p deviceapi.Package) bool { return p.Package == notes })
	})
	e.busy = ""
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Status != Failed || j.Reason != "removed" || e.installed(notes) != 0 {
		t.Fatalf("%+v", j)
	}
}

func TestAnInstallCutByARestartKeepsWhatTheOwnerChose(t *testing.T) {
	const maps = "com.example.maps"
	e := newEnv(t)
	e.sources["shop"] = &shop{body: "maps 1", sha: sum("maps 1"), pkg: maps, v: catalogue.Version{Code: 1, Name: "1.0"}}
	j, err := e.s.Install(t.Context(), "shop", "x", maps, "Maps", catalogue.Version{Code: 1, Name: "1.0"}, owner, How{Permissions: map[string]string{"camera": "deny"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.DB.ExecContext(t.Context(), "UPDATE app_jobs SET status = 'installing', begun = 'new'"); err != nil {
		t.Fatal(err)
	}
	e.p.Device(fleet.PhoneID).Update(func(s *deviceapitest.State) {
		s.Packages = append(s.Packages, deviceapi.Package{Package: maps, VersionCode: 1, Enabled: true})
	})
	if err := e.st.Q.AppJobResume(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.busy = Agent
	e.s.Pass(t.Context())
	e.busy = ""
	e.s.Pass(t.Context())
	want := []string{"permit " + maps + " camera deny", "audit owner app-installed " + maps, "history owner installed " + maps + " 1.0"}
	if j = e.job(j.ID); j.Status != Done || j.Reason != "" || !slices.Equal(e.log, want) {
		t.Fatalf("%+v %v", j, e.log)
	}
}

func TestCancelledJobsDoNotPileUp(t *testing.T) {
	e := newEnv(t)
	e.offer("notes 3", 3)
	for range keepJobs + 5 {
		j, err := e.s.Update(t.Context(), notes, owner)
		if err == nil {
			err = e.s.Cancel(t.Context(), j.ID)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := e.st.DB.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM app_jobs").Scan(&n); err != nil || n != keepJobs {
		t.Fatal(n, err)
	}
}

func TestCancellingDoesNotCutABackup(t *testing.T) {
	e := newEnv(t)
	e.offer("notes 3", 3)
	j, err := e.s.Update(t.Context(), notes, owner)
	if err != nil {
		t.Fatal(err)
	}
	var cut error
	e.s.o.BeforeUpdate = func(ctx context.Context, _ string) error {
		if err := e.s.Cancel(t.Context(), j.ID); err != nil {
			t.Error(err)
		}
		cut = ctx.Err()
		return nil
	}
	e.s.Pass(t.Context())
	if cut != nil || e.job(j.ID).Status != Cancelled || e.installed(notes) != 2 {
		t.Fatal(cut, e.job(j.ID))
	}
}

func TestAnUpdateWaitsForTheBackupUnderWay(t *testing.T) {
	e := newEnv(t)
	e.offer("notes 3", 3)
	j, err := e.s.Update(t.Context(), notes, owner)
	if err != nil {
		t.Fatal(err)
	}
	e.backup = fmt.Errorf("%w: files go back to the phone", ErrLater)
	e.s.Pass(t.Context())
	if got := e.job(j.ID); got.Status != Waiting || got.Reason != Backup {
		t.Fatalf("a backup that runs already failed the update: %+v", got)
	}
	e.backup = nil
	e.s.Pass(t.Context())
	if got := e.job(j.ID); got.Status != Done || e.installed(notes) != 3 {
		t.Fatalf("%+v", got)
	}
}

type pieces struct {
	parts []string
	seen  func()
}

func (p *pieces) Read(b []byte) (int, error) {
	if len(p.parts) == 0 {
		return 0, io.EOF
	}
	if len(p.parts) == 1 {
		p.seen()
	}
	n := copy(b, p.parts[0])
	p.parts = p.parts[1:]
	return n, nil
}

type slowShop struct {
	shop
	seen func()
}

func (s *slowShop) Open(ctx context.Context, id string, code int64) (catalogue.Download, error) {
	d, err := s.shop.Open(ctx, id, code)
	d.Body = io.NopCloser(&pieces{parts: []string{"maps", " ", "1"}, seen: s.seen})
	return d, err
}

func TestADownloadSaysHowFarItIs(t *testing.T) {
	e := newEnv(t)
	var at AppJob
	e.sources["shop"] = &slowShop{shop{body: "maps 1", sha: sum("maps 1"), pkg: "com.example.maps", v: catalogue.Version{Code: 1}}, func() {
		a, _, err := e.s.Jobs(t.Context())
		if err != nil || len(a) != 1 {
			t.Error(a, err)
			return
		}
		at = a[0]
	}}
	j, err := e.s.Install(t.Context(), "shop", "x", "com.example.maps", "Maps", catalogue.Version{Code: 1}, owner, How{})
	if err != nil {
		t.Fatal(err)
	}
	e.s.Pass(t.Context())
	if at.Status != Downloading || at.Received != 5 || at.Size != 6 {
		t.Fatalf("%+v", at)
	}
	if j = e.job(j.ID); j.Status != Done || j.Received != 0 {
		t.Fatalf("%+v", j)
	}
}

func TestAnUploadThatStandsStillLetsTheNextOneIn(t *testing.T) {
	e := newEnv(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { e.s.receiveWithin(w, r, 50*time.Millisecond) }))
	defer srv.Close()
	c, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if _, err := io.WriteString(c, "POST /?name=a.apk HTTP/1.1\r\nHost: x\r\nContent-Length: 100\r\n\r\nPK"); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(20 * time.Second))
	if b := make([]byte, 12); func() error { _, err := io.ReadFull(c, b); return err }() != nil || string(b) == "HTTP/1.1 200" {
		t.Fatalf("a client that sends nothing keeps everyone out: %q", b)
	}
	if f := e.look("maps 1", ""); f.Verdict != Fresh {
		t.Fatalf("%+v", f)
	}
}
