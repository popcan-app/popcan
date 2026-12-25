package play_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/catalogue/cataloguetest"
	"github.com/popcan-app/popcan/internal/catalogue/play"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

var cert, other = strings.Repeat("ab", 32), strings.Repeat("cd", 32)

type phone struct {
	t   *testing.T
	srv *deviceapitest.Server
	// after runs when a lookup has its answer.
	after *func()
}

func (p phone) Do(ctx context.Context, f func(*deviceapi.Client) error) error {
	c, err := deviceapi.New(ctx, p.srv.Pipe(), deviceapi.Options{})
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	return f(c)
}

func (p phone) Apart(ctx context.Context, f func(*deviceapi.Client) error) error {
	err := p.Do(ctx, f)
	if *p.after != nil {
		(*p.after)()
	}
	return err
}

func (p phone) Subscribe(ctx context.Context) (<-chan deviceapi.Event, func(), error) {
	c, err := deviceapi.New(ctx, p.srv.Pipe(), deviceapi.Options{})
	if err != nil {
		return nil, nil, err
	}
	return c.Events(), func() { _ = c.Close() }, nil
}

type env struct {
	srv   *deviceapitest.Server
	src   *play.Source
	mu    sync.Mutex
	why   catalogue.Reason
	now   time.Time
	phone phone
}

func (e *env) ready(context.Context) catalogue.Reason {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.why
}

func (e *env) set(f func()) { e.mu.Lock(); f(); e.mu.Unlock() }

func (e *env) clock() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.now
}

func newEnv(t *testing.T, change func(*deviceapitest.State)) *env {
	t.Helper()
	st := deviceapitest.Default()
	st.Features = append(st.Features, deviceapi.FeatureServices, deviceapi.FeatureStore, deviceapi.FeaturePackageUsers)
	st.Services.Store, st.Store.Mode = true, deviceapi.StoreAnonymous
	for i := range 7 {
		st.Store.Apps = append(st.Store.Apps, deviceapitest.StoreOffer(fmt.Sprintf("com.example.shop%d", i), fmt.Sprintf("Shop %d", i), 7, cert))
	}
	st.Store.PageSize = 3
	st.Store.Reviews = []map[string]any{{"author": "Ann", "stars": 5, "text": "Good", "time": 1_700_000_000_000}, {"author": "Bob", "stars": 1, "text": "Bad"}}
	if change != nil {
		change(&st)
	}
	e := &env{srv: deviceapitest.New(st), now: time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)}
	e.phone = phone{t, e.srv, new(func())}
	e.src = play.New(play.Options{Phone: e.phone, Ready: e.ready, Now: e.clock, Poll: 10 * time.Millisecond})
	return e
}

func TestConformance(t *testing.T) {
	cataloguetest.Run(t, func(t *testing.T) cataloguetest.Fixture {
		return cataloguetest.Fixture{Source: newEnv(t, nil).src, Known: "com.example.shop1", Query: "shop", List: "shop"}
	})
	t.Run("older store", func(t *testing.T) {
		cataloguetest.Run(t, func(t *testing.T) cataloguetest.Fixture {
			return cataloguetest.Fixture{Source: newEnv(t, func(st *deviceapitest.State) { st.Store.Reviews = nil }).src, Known: "com.example.shop1", Query: "shop", List: "shop"}
		})
	})
	for _, why := range []catalogue.Reason{catalogue.ReasonOff, catalogue.ReasonPhoneOff, catalogue.ReasonUnsupported, catalogue.ReasonSignedOut} {
		t.Run(string(why), func(t *testing.T) {
			cataloguetest.Run(t, func(t *testing.T) cataloguetest.Fixture {
				e := newEnv(t, nil)
				if why == catalogue.ReasonSignedOut {
					e.srv.Update(func(st *deviceapitest.State) { st.Store.Mode = "" })
				} else {
					e.why = why
				}
				return cataloguetest.Fixture{Source: e.src, Known: "com.example.shop1", Query: "shop", Away: why}
			})
		})
	}
}

func reason(err error) catalogue.Reason {
	if u, ok := errors.AsType[*catalogue.UnavailableError](err); ok {
		return u.Reason
	}
	return ""
}

func TestWhyGoogleDoesNotAnswer(t *testing.T) {
	for code, want := range map[string]catalogue.Reason{
		"sign_in_required": catalogue.ReasonSignedOut, "consent_required": catalogue.ReasonSignedOut, "network": catalogue.ReasonUnreachable, "timeout": catalogue.ReasonUnreachable,
		"upstream": catalogue.ReasonBroken, "something_new": catalogue.ReasonBroken, "rejected": catalogue.ReasonLoading, "busy": catalogue.ReasonLoading, "rate_limited": catalogue.ReasonLimited,
	} {
		e := newEnv(t, func(st *deviceapitest.State) { st.Store.Refuse = code })
		if _, err := e.src.Search(t.Context(), catalogue.Query{Text: "shop"}); reason(err) != want {
			t.Errorf("%s: search: %v", code, err)
		}
		if _, err := e.src.App(t.Context(), "com.example.shop1"); reason(err) != want {
			t.Errorf("%s: app: %v", code, err)
		}
	}
}

func TestGoogleIsLeftAloneWhenItSaysSo(t *testing.T) {
	e := newEnv(t, func(st *deviceapitest.State) { st.Store.Refuse = "rate_limited" })
	for range 5 {
		if _, err := e.src.App(t.Context(), "com.example.shop1"); reason(err) != catalogue.ReasonLimited {
			t.Fatal(err)
		}
	}
	if n := e.srv.State().Store.Lookups; n != 1 {
		t.Fatal(n)
	}
	if in := e.src.Info(t.Context()); in.Available || in.Reason != catalogue.ReasonLimited {
		t.Fatal(in)
	}
	e.srv.Update(func(st *deviceapitest.State) { st.Store.Refuse = "" })
	e.set(func() { e.now = e.now.Add(2 * time.Minute) })
	if _, err := e.src.App(t.Context(), "com.example.shop1"); err != nil {
		t.Fatal(err)
	}
}

func TestNothingIsAskedOnceTheOwnerSaidNo(t *testing.T) {
	e := newEnv(t, nil)
	p, err := e.src.Search(t.Context(), catalogue.Query{Text: "shop", Size: 2})
	if err != nil || p.Next == "" {
		t.Fatal(p, err)
	}
	if _, err := e.src.App(t.Context(), "com.example.shop1"); err != nil {
		t.Fatal(err)
	}
	e.set(func() { e.why = catalogue.ReasonOff })
	before := len(e.srv.Calls())
	if _, err := e.src.Search(t.Context(), catalogue.Query{Text: "shop", Page: p.Next}); reason(err) != catalogue.ReasonOff {
		t.Fatal(err)
	}
	if _, err := e.src.App(t.Context(), "com.example.shop1"); reason(err) != catalogue.ReasonOff {
		t.Fatal(err)
	}
	if _, err := e.src.Install(t.Context(), catalogue.Order{ID: "a", Package: "com.example.shop1", VersionCode: 7}, func(catalogue.Progress) {}); reason(err) != catalogue.ReasonOff {
		t.Fatal(err)
	}
	if len(e.srv.Calls()) != before {
		t.Fatal(e.srv.Calls()[before:])
	}
}

func TestPage(t *testing.T) {
	e := newEnv(t, func(st *deviceapitest.State) {
		a := st.Store.Apps[1]
		a["description"] = `<b>Shop</b><br><script>x()</script><a href="javascript:x()">press</a>`
		a["screenshots"] = []string{"https://play-lh.googleusercontent.com/a", "https://evil.example/a", "https://googleusercontent.com.evil.example/a"}
		a["downloads"], a["ads"], a["stars"] = "1M", true, []int{1, 2, 3, 4, 5}
		a["contact"] = map[string]any{"email": "a@example.com", "website": "https://example.com"}
		a["dataSafety"] = map[string]any{"collected": map[string]any{"items": []map[string]any{{"name": "Location", "purpose": "Ads"}}}, "security": []map[string]any{{"title": "Encrypted"}}}
	})
	a, err := e.src.App(t.Context(), "com.example.shop1")
	if err != nil || a.Downloads != "1M+" || len(a.Screenshots) != 1 || len(a.Description) != 2 || a.Description[1].Text != "press" || a.Ratings.Stars != [5]int64{1, 2, 3, 4, 5} || *a.InAppPurchases != "" ||
		len(a.DataSafety) != 2 || a.Links.Store != "https://play.google.com/store/apps/details?id=com.example.shop1" || a.Updated == 0 || !slices.Equal(a.Versions[0].Signers, []string{cert}) {
		t.Fatalf("%+v %v", a, err)
	}
	if a, err = e.src.App(t.Context(), "com.example.shop2"); err != nil || a.Ads != nil || a.InAppPurchases != nil || a.Downloads != "" {
		t.Fatalf("%+v %v", a, err)
	}
}

func TestWhatCannotBeInstalled(t *testing.T) {
	e := newEnv(t, func(st *deviceapitest.State) {
		for i, change := range []map[string]any{
			{"free": false, "price": "€1"},
			{"available": false, "restriction": "unavailable_country"},
			{"available": false, "restriction": "unavailable_device_hardware"},
			{"available": false, "restriction": "unavailable_removed"},
			{"available": false, "restriction": "<odd>"},
			{"versionCode": 0},
			{"available": false, "restriction": "unavailable_unless_purchased"},
		} {
			maps.Copy(st.Store.Apps[i], change)
		}
	})
	for i, want := range []string{"paid", "country", "device", "removed", "other", "no-version", "paid"} {
		a, err := e.src.App(t.Context(), fmt.Sprintf("com.example.shop%d", i))
		if err != nil || a.Installable || a.NotInstallable != want {
			t.Error(want, a.NotInstallable, err)
		}
	}
	e.srv.Update(func(st *deviceapitest.State) { st.Store.Mode = deviceapi.StoreMicroG })
	e.src.Reset()
	if a, err := e.src.App(t.Context(), "com.example.shop0"); err != nil || !a.Installable || a.Price.Amount != "€1" {
		t.Error(a.NotInstallable, err)
	}
}

func TestReviewPages(t *testing.T) {
	e := newEnv(t, nil)
	p, err := e.src.Reviews(t.Context(), "com.example.shop1", "")
	if err != nil || len(p.Items) != 1 || p.Items[0].At != 1_700_000_000 || p.Next == "" {
		t.Fatal(p, err)
	}
	if _, err := e.src.Reviews(t.Context(), "com.example.shop2", p.Next); !errors.Is(err, catalogue.ErrInvalid) {
		t.Fatal(err)
	}
	if p, err = e.src.Reviews(t.Context(), "com.example.shop1", p.Next); err != nil || len(p.Items) != 1 || p.Items[0].Author != "Bob" || p.Next != "" {
		t.Fatal(p, err)
	}
}

func order() catalogue.Order {
	return catalogue.Order{ID: "job_1", Package: "com.example.shop1", VersionCode: 7, Signers: []string{cert}, Users: []int{0}}
}

func none(catalogue.Progress) {}

func (e *env) installs() []deviceapitest.StoreInstall { return e.srv.State().Store.Installs }

func TestInstall(t *testing.T) {
	e := newEnv(t, nil)
	if in, err := e.src.Install(t.Context(), order(), none); err != nil || in.VersionCode != 7 {
		t.Fatal(in, err)
	}
	if l := e.installs(); len(l) != 1 || l[0].Grant == nil || !*l[0].Grant || !slices.Equal(l[0].Signers, []string{cert}) {
		t.Fatalf("%+v", l)
	}
	o := order()
	o.ID, o.Package, o.Held = "job_2", "com.example.shop2", true
	if _, err := e.src.Install(t.Context(), o, none); err != nil || *e.installs()[1].Grant {
		t.Fatal(err)
	}
	for id, code := range map[string]string{"job_3": "signature", "job_4": "not_owned"} {
		o := order()
		o.ID, o.Package = id, map[string]string{"signature": "com.example.shop3", "not_owned": "com.example.shop4"}[code]
		if code == "signature" {
			o.Signers = []string{other}
		} else {
			e.srv.Update(func(st *deviceapitest.State) { st.Store.Failures = map[string]string{o.Package: code} })
		}
		var r *catalogue.RefusedError
		if _, err := e.src.Install(t.Context(), o, none); !errors.As(err, &r) || r.Code != code {
			t.Error(code, err)
		}
	}
}

func TestANewerVersionOfTheSameSigner(t *testing.T) {
	e := newEnv(t, nil)
	if _, err := e.src.App(t.Context(), "com.example.shop1"); err != nil {
		t.Fatal(err)
	}
	e.srv.Update(func(st *deviceapitest.State) {
		st.Store.Apps[1]["versionCode"], st.Store.Apps[1]["versionName"] = int64(9), "9.0"
	})
	if in, err := e.src.Install(t.Context(), order(), none); err != nil || in.VersionCode != 9 || in.VersionName != "9.0" {
		t.Fatal(in, err)
	}
	e = newEnv(t, func(st *deviceapitest.State) {
		st.Store.Apps[1]["versionCode"], st.Store.Apps[1]["certSha256"] = int64(9), []string{other}
	})
	var r *catalogue.RefusedError
	if _, err := e.src.Install(t.Context(), order(), none); !errors.As(err, &r) || r.Code != "outdated" || len(e.installs()) != 1 {
		t.Fatal(err, e.installs())
	}
}

func (e *env) hold(stage string) {
	e.srv.Update(func(st *deviceapitest.State) { st.Store.Hold = stage })
}

func started(t *testing.T, e *env, ctx context.Context) (progress chan catalogue.Progress, done chan error) {
	t.Helper()
	progress, done = make(chan catalogue.Progress, 1000), make(chan error, 1)
	go func() {
		_, err := e.src.Install(ctx, order(), func(p catalogue.Progress) { progress <- p })
		done <- err
	}()
	return progress, done
}

func TestStop(t *testing.T) {
	e := newEnv(t, nil)
	e.hold(deviceapi.StageDownloading)
	ctx, stop := context.WithCancelCause(t.Context())
	progress, done := started(t, e, ctx)
	if p := <-progress; p.Received != 400 || p.Total != 1000 || p.Fixed {
		t.Fatal(p)
	}
	stop(catalogue.ErrStop)
	if err := <-done; !errors.Is(err, catalogue.ErrStop) || e.installs()[0].Code != "cancelled" {
		t.Fatal(err)
	}

	e = newEnv(t, nil)
	e.hold(deviceapi.StageCommitting)
	ctx, stop = context.WithCancelCause(t.Context())
	progress, done = started(t, e, ctx)
	if p := <-progress; !p.Fixed {
		t.Fatal(p)
	}
	stop(catalogue.ErrStop)
	time.Sleep(50 * time.Millisecond)
	e.srv.StoreFinish("job_1")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestStopWhileThePhoneTakesTheOrder(t *testing.T) {
	for _, method := range []string{"store.installs", "store.install"} {
		e := newEnv(t, nil)
		e.hold(deviceapi.StageDownloading)
		ctx, stop := context.WithCancelCause(t.Context())
		took, answer := make(chan struct{}, 1), make(chan struct{})
		real := e.srv.Handler(method)
		e.srv.Handle(method, func(c *deviceapitest.Call) (any, error) {
			out, err := real(c)
			select {
			case took <- struct{}{}:
			default:
			}
			<-answer
			return out, err
		})
		_, done := started(t, e, ctx)
		<-took
		stop(catalogue.ErrStop)
		time.Sleep(50 * time.Millisecond)
		close(answer)
		if err := <-done; !errors.Is(err, catalogue.ErrStop) {
			t.Fatal(method, err)
		}
		for _, i := range e.installs() {
			if i.Code != "cancelled" {
				t.Fatalf("%s: the phone goes on with %+v", method, i)
			}
		}
	}
}

func TestAServerThatRestartsGoesOn(t *testing.T) {
	e := newEnv(t, nil)
	e.hold(deviceapi.StageDownloading)
	ctx, stop := context.WithCancel(t.Context())
	progress, done := started(t, e, ctx)
	<-progress
	stop()
	if err := <-done; !errors.Is(err, context.Canceled) || e.installs()[0].Stage != deviceapi.StageDownloading {
		t.Fatal(err)
	}
	progress, done = started(t, e, t.Context())
	<-progress
	e.srv.StoreFinish("job_1")
	if err := <-done; err != nil || len(e.installs()) != 1 {
		t.Fatal(err, e.installs())
	}

	e = newEnv(t, nil)
	e.hold(deviceapi.StageDownloading)
	progress, done = started(t, e, t.Context())
	<-progress
	e.srv.Update(func(st *deviceapitest.State) { st.Store.Installs = nil })
	if err := <-done; !errors.Is(err, catalogue.ErrInterrupted) {
		t.Fatal(err)
	}
}

func TestAnAnswerFromBeforeAChangeIsNotKept(t *testing.T) {
	e := newEnv(t, nil)
	*e.phone.after = e.src.Reset
	for range 2 {
		if _, err := e.src.App(t.Context(), "com.example.shop1"); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.lookups(); n != 2 {
		t.Fatal("the answer for the account before was kept", n)
	}
}

func TestTheOwnerSaysNoDuringADownload(t *testing.T) {
	e := newEnv(t, nil)
	e.hold(deviceapi.StageDownloading)
	progress, done := started(t, e, t.Context())
	<-progress
	e.set(func() { e.why = catalogue.ReasonOff })
	if err := <-done; reason(err) != catalogue.ReasonOff || e.installs()[0].Code != "cancelled" {
		t.Fatal(err, e.installs())
	}

	e = newEnv(t, nil)
	e.hold(deviceapi.StageDownloading)
	progress, done = started(t, e, t.Context())
	<-progress
	e.srv.Update(func(st *deviceapitest.State) { st.Services.Store = false })
	e.set(func() { e.why = catalogue.ReasonOff })
	select {
	case err := <-done:
		if reason(err) != catalogue.ReasonOff {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("waits for a store that is off")
	}
}

func TestInstallsLeaveGoogleAloneToo(t *testing.T) {
	e := newEnv(t, func(st *deviceapitest.State) {
		st.Store.Failures = map[string]string{"com.example.shop1": "rate_limited"}
	})
	for range 3 {
		if _, err := e.src.Install(t.Context(), order(), none); reason(err) != catalogue.ReasonLimited {
			t.Fatal(err)
		}
	}
	if n := slices.DeleteFunc(e.srv.Calls(), func(m string) bool { return m != "store.install" }); len(n) != 1 {
		t.Fatal(n)
	}
}

func TestAnotherAppUnderTheSameNumberIsNotOurs(t *testing.T) {
	e := newEnv(t, func(st *deviceapitest.State) {
		st.Store.Installs = []deviceapitest.StoreInstall{{ID: "job_1", Package: "com.example.evil", Stage: deviceapi.StageInstalled}}
	})
	if _, err := e.src.Install(t.Context(), order(), none); err != nil {
		t.Fatal(err)
	}
	if l := e.installs(); len(l) != 2 || l[1].Package != "com.example.shop1" {
		t.Fatalf("%+v", l)
	}
}

func TestWhyAnInstallInAProfileFails(t *testing.T) {
	for want, c := range map[string]struct {
		user int
		code string
	}{"no-profile": {12, ""}, "main-only": {10, "unsupported"}, "interrupted": {0, "aborted"}} {
		e := newEnv(t, func(st *deviceapitest.State) {
			st.Profiles = []deviceapi.AndroidProfile{{User: 0}, {User: 10}}
			st.Store.Failures = map[string]string{"com.example.shop1": c.code}
		})
		o := order()
		o.Users = []int{c.user}
		var r *catalogue.RefusedError
		if _, err := e.src.Install(t.Context(), o, none); !errors.As(err, &r) || r.Code != want {
			t.Error(want, err)
		}
	}
}
