package remote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/devicestest"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/phonefit"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/store"
)

func TestTheSuitePassesOverTheLine(t *testing.T) {
	t.Parallel()
	devicestest.RunWith(t, func(t *testing.T) devices.Provider {
		_, p := newHelper(t)
		return p
	}, devicestest.Options{Timeout: 30 * time.Second})
}

func TestTheSuitePassesWhereThePhoneIsPlaced(t *testing.T) {
	t.Parallel()
	devicestest.Run(t, func(t *testing.T) devices.Provider {
		f := fake.New(nil)
		t.Cleanup(func() { _ = f.Close() })
		return NewPlaced(func(context.Context) (Place, error) { return Place{Phone: f}, nil })
	})
}

func TestEveryOrderAndQuestionHasTheSettingsAndNoKey(t *testing.T) {
	t.Parallel()
	h, p := newHelper(t)
	ctx := t.Context()
	if _, err := p.Create(ctx, h.spec()); err != nil {
		t.Fatal(err)
	}
	_, herr := p.HasImage(ctx)
	if err := errors.Join(herr, p.FetchImage(ctx, nil), p.WriteToken(ctx, "phone", strings.Repeat("t", 40)), p.Start(ctx, "phone")); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.given) != 4 || len(h.asked) != 1 || h.asked[0].Phone.Settings != settings {
		t.Fatalf("%+v %+v", h.given, h.asked)
	}
	for _, o := range h.given {
		a, err := o.Read()
		if err != nil || a.(wire.Phone).Settings != settings || o.Placement != 1 || o.Term.Number != 1 {
			t.Fatalf("%+v %v", o, err)
		}
	}
}

func TestThePhoneIsReachedThroughTheTunnelAlone(t *testing.T) {
	t.Parallel()
	h, p := newHelper(t)
	ctx := t.Context()
	if _, err := p.Create(ctx, h.spec()); err != nil {
		t.Fatal(err)
	}
	if err := p.Start(ctx, "phone"); err != nil {
		t.Fatal(err)
	}
	d, err := p.Get(ctx, "phone")
	if err != nil || d.Endpoint != "http://10.77.0.2:7300" {
		t.Fatalf("%+v %v", d, err)
	}
	c, err := p.Connect(ctx, "10.77.0.2:7300")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := io.WriteString(c, "GET /nowhere HTTP/1.0\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(c); err != nil || !strings.HasPrefix(string(b), "HTTP/1.0 ") {
		t.Fatalf("%q %v", b, err)
	}
	if _, err := p.Connect(ctx, "192.0.2.7:7300"); !errors.Is(err, wire.ErrAway) {
		t.Fatal(err)
	}
}

func TestAnAnswerThatIsLostIsAskedForAgainAndTheWorkIsDoneOnce(t *testing.T) {
	t.Parallel()
	h, p := newDistant(t)
	ctx := t.Context()
	if _, err := p.Create(ctx, h.spec()); err != nil {
		t.Fatal(err)
	}
	h.set(func() {
		h.after = func(wire.Kind) {
			h.w.Net.Cut(h.w.Helper.At, true)
			time.AfterFunc(2*time.Second, func() { h.w.Net.Cut(h.w.Helper.At, false) })
		}
	})
	s, err := p.CreateSnapshot(ctx, "phone", "Mine", nil)
	if err != nil || s.Name != "Mine" || h.count(wire.PhoneCopy) != 1 {
		t.Fatalf("%+v %v, done %d times", s, err, h.count(wire.PhoneCopy))
	}
}

func TestAMachineThatSaysNothingIsAway(t *testing.T) {
	t.Parallel()
	h, p := newDistant(t)
	if _, err := p.List(t.Context()); err != nil {
		t.Fatal(err)
	}
	p.patience, p.quietFor = time.Millisecond, time.Hour
	h.w.Net.Cut(h.w.Helper.At, true)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := p.Start(ctx, "phone"); !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, wire.ErrUnknown) {
		t.Fatal("the caller left:", err)
	}
	p.unheard(time.Now().Add(-time.Second))
	began := time.Now()
	_, err := p.Get(t.Context(), "phone")
	if serr := p.Start(t.Context(), "phone"); !errors.Is(err, wire.ErrAway) || !errors.Is(serr, wire.ErrAway) || time.Since(began) > time.Second {
		t.Fatalf("%v %v after %s", err, serr, time.Since(began))
	}
	h.w.Net.Cut(h.w.Helper.At, false)
	if _, err := p.Get(t.Context(), "phone"); !errors.Is(err, wire.ErrAway) {
		t.Fatal("it is asked for every question:", err)
	}
	if _, err := p.List(wire.Anew(t.Context())); err != nil {
		t.Fatal("a machine that is back is answered for from memory:", err)
	}
}

func TestAnOrderThatWasCutOffIsRepeatedOnlyWhereThatIsHarmless(t *testing.T) {
	t.Parallel()
	h, p := newHelper(t)
	ctx := t.Context()
	h.refuses(wire.ErrUnknown)
	_, cerr := p.CreateSnapshot(ctx, "phone", "Mine", nil)
	_, ierr := p.UpdateImage(ctx, "phone", "")
	for kind, c := range map[wire.Kind]struct {
		err  error
		want int
	}{
		wire.PhoneCopy: {cerr, 1}, wire.PhoneImage: {ierr, 1},
		wire.PhoneStart: {p.Start(ctx, "phone"), repeats}, wire.PhoneRestore: {p.RestoreSnapshot(ctx, "phone", "s1"), repeats},
		wire.PhoneDelete: {p.Delete(ctx, "phone"), 1},
	} {
		if !errors.Is(c.err, wire.ErrUnknown) || h.count(kind) != c.want {
			t.Errorf("%s: %v, given %d times", kind, c.err, h.count(kind))
		}
	}
}

func TestARefusalKeepsItsMeaning(t *testing.T) {
	t.Parallel()
	h, p := newHelper(t)
	ctx := t.Context()
	for _, c := range []struct {
		set  func()
		want error
	}{
		{func() { h.term = 2 }, wire.ErrTerm},
		{func() { h.term, h.place = 1, 2 }, wire.ErrPlacement},
		{func() { h.place = 1 }, devices.ErrNotFound},
	} {
		h.set(c.set)
		if err := p.Start(ctx, "phone"); !errors.Is(err, c.want) {
			t.Fatalf("%v, want %v", err, c.want)
		}
	}
	for said, want := range map[error]error{
		wire.ErrProtocol: wire.ErrProtocol, devices.ErrHost: devices.ErrHost, devices.ErrDiskFull: devices.ErrDiskFull,
		wire.ErrFull: devices.ErrUnavailable, wire.ErrClosed: devices.ErrUnavailable,
	} {
		h.refuses(said)
		if err := p.FetchImage(ctx, nil); !errors.Is(err, want) || errors.Is(err, context.Canceled) {
			t.Fatalf("%v became %v", said, err)
		}
	}
	h.refuses(context.Canceled)
	if err := p.Stop(ctx, "phone"); !errors.Is(err, wire.ErrUnknown) || errors.Is(err, context.Canceled) {
		t.Fatal("the machine's end is not the caller's:", err)
	}
}

func TestAnAnswerThatCannotBeIsNotBelieved(t *testing.T) {
	t.Parallel()
	h, p := newHelper(t)
	ctx := t.Context()
	device := func(change string) string {
		d := `{"ID":"phone","Name":"Phone","Kind":"phone","State":"running","Resources":{"cpuMillis":0,"memoryMiB":0},"Identity":null,"Image":"a","ImageID":"b","Endpoint":"http://192.0.2.9:80","Created":"2026-12-01T10:00:00Z"}`
		from, to, _ := strings.Cut(change, "=>")
		return strings.Replace(d, from, to, 1)
	}
	ask := map[wire.Kind]func() error{
		wire.AskPhone:  func() error { _, err := p.Get(ctx, "phone"); return err },
		wire.AskPhones: func() error { _, err := p.List(ctx); return err },
		wire.AskData:   func() error { _, err := p.DataID(ctx, "phone"); return err },
		wire.AskCopies: func() error { _, err := p.ListSnapshots(ctx, "phone"); return err },
		wire.AskSize:   func() error { _, err := p.DataUsage(ctx, "phone"); return err },
		wire.AskDisk:   func() error { _, err := p.DiskUsage(ctx, "phone"); return err },
		wire.AskEgress: func() error { _, err := p.EgressAddr(ctx); return err },
		wire.PhoneCopy: func() error { _, err := p.CreateSnapshot(ctx, "phone", "Mine", nil); return err },
		wire.PhonePull: func() error { _, err := p.PullImage(ctx, "phone", nil); return err },
	}
	h.answers(wire.AskPhone, device(""))
	if d, err := p.Get(ctx, "phone"); err != nil || d.Endpoint != p.endpoint() || d.Identity == nil {
		t.Fatalf("%+v %v", d, err)
	}
	for _, c := range []struct {
		kind wire.Kind
		text string
	}{
		{wire.AskPhone, "null"},
		{wire.AskPhone, device(`"ID":"phone"=>"ID":"other"`)},
		{wire.AskPhone, device(`running=>exploded`)},
		{wire.AskPhone, device(`"Name":"Phone"=>"Name":"a\nb"`)},
		{wire.AskPhone, device(`"Image":"a"=>"Image":"a b"`)},
		{wire.AskPhones, "[" + device(`"Kind":"phone"=>"Kind":"car"`) + "]"},
		{wire.AskData, `"../x"`},
		{wire.AskCopies, `[{"ID":"s1","DeviceID":"other","Name":"x","Created":"2026-12-01T10:00:00Z","Size":0,"Peer":null}]`},
		{wire.AskSize, "-1"},
		{wire.AskSize, "9000000000000000000"},
		{wire.AskDisk, `{"Devices":null,"MoreDevices":-1,"MoreBytes":0,"Images":null,"Agents":0}`},
		{wire.AskEgress, `"127.0.0.1"`},
		{wire.AskEgress, `""`},
	} {
		h.answers(c.kind, c.text)
		if err := ask[c.kind](); !errors.Is(err, devices.ErrUnavailable) || errors.Is(err, wire.ErrAway) {
			t.Errorf("%s %s: %v", c.kind, c.text, err)
		}
	}
	for kind, text := range map[wire.Kind]string{
		wire.PhoneCopy: `{"ID":"s1","DeviceID":"phone","Name":"Another","Created":"2026-12-01T10:00:00Z","Size":0,"Peer":null}`,
		wire.PhonePull: `{"From":"a","To":"a","Changed":true}`,
	} {
		h.answers(kind, text)
		if err := ask[kind](); !errors.Is(err, wire.ErrUnknown) {
			t.Errorf("%s: %v", kind, err)
		}
	}
	h.answers(wire.AskFault, `{"Running":false,"Exit":1,"Memory":false,"Refused":"a\u001b[31mb","Lines":["`+strings.Repeat("x", 1000)+`","\u202eb"]}`)
	f, err := p.Fault(ctx, "phone")
	if err != nil || strings.ContainsAny(f.Refused+strings.Join(f.Lines, ""), "\x1b\u202e") || len(f.Lines) == 0 || len(f.Lines[0]) > maxLine+4 {
		t.Fatalf("%+v %v", f, err)
	}
	h.set(func() { h.raw = func(string) string { return fmt.Sprintf(`{"protocol":%d,"new":1}`, wire.Protocol+1) } })
	if err := ask[wire.AskPhone](); !errors.Is(err, wire.ErrProtocol) {
		t.Fatal(err)
	}
	h.set(func() { h.raw = func(string) string { return strings.Repeat("a", 100) } })
	if err := p.Start(ctx, "phone"); !errors.Is(err, wire.ErrUnknown) {
		t.Fatal(err)
	}
}

func TestADownloadSaysHowFarItIs(t *testing.T) {
	t.Parallel()
	h, p := newHelper(t)
	ctx := t.Context()
	if _, err := p.Create(ctx, h.spec()); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	h.set(func() { h.after = func(wire.Kind) { <-release } })
	var last devices.Fetched
	ch, err := p.PullImage(ctx, "phone", func(f devices.Fetched) {
		if last == (devices.Fetched{}) {
			close(release)
		}
		last = f
	})
	if err != nil || ch.Changed || last.Bytes != 5 || last.Total != 20 {
		t.Fatalf("%+v %+v %v", ch, last, err)
	}
	if n, err := p.Free(ctx); err != nil || n != 40 {
		t.Fatal(n, err)
	}
}

func TestEventsFollowThePhone(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	a, b := fake.New(nil), fake.New(nil)
	at := make(chan Place, 1)
	at <- Place{Phone: a}
	p := NewPlaced(func(context.Context) (Place, error) {
		v := <-at
		at <- v
		return v, nil
	})
	p.look = 5 * time.Millisecond
	for _, f := range []*fake.Provider{a, b} {
		if _, err := f.Create(ctx, devices.Spec{ID: "phone", Name: "Phone", Kind: devices.Phone, SidecarToken: strings.Repeat("k", 40)}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
	}
	events, err := p.Events(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Start(ctx, "phone"); err != nil {
		t.Fatal(err)
	}
	if e := <-events; e.State != devices.Running {
		t.Fatal(e)
	}
	<-at
	at <- Place{Machine: "m_other", Phone: b, Free: func(context.Context) (int64, error) { return 7, nil }}
	if d, err := p.Get(ctx, "phone"); err != nil || d.State != devices.Stopped {
		t.Fatalf("%+v %v", d, err)
	}
	if n, err := p.Free(); n != 7 || err != nil {
		t.Fatal(n, err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; {
		if err := errors.Join(b.Start(ctx, "phone"), b.Stop(ctx, "phone")); err != nil {
			t.Fatal(err)
		}
		select {
		case <-events:
			return
		case <-time.After(10 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatal("no event of the other machine")
		}
	}
}

func TestTheFleetReachesThePhoneThroughTheTunnel(t *testing.T) {
	t.Parallel()
	h, p := newDistant(t)
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	m := fleet.New(fleet.Options{Provider: NewPlaced(func(context.Context) (Place, error) {
		return Place{Machine: h.w.Machine, Phone: p, Free: p.Free}, nil
	}), Queries: st.Q})
	t.Cleanup(func() {
		_ = m.Close()
		_ = st.Close()
	})
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.WaitReady(ctx, 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := m.Do(ctx, func(c *deviceapi.Client) error { _, err := c.Displays(ctx); return err }); err != nil {
		t.Fatal(err)
	}
	h.fake.PublishImage(fake.DefaultImage, "sha256:fake0002", true)
	u, err := m.UpdateImage(ctx, 30*time.Second)
	if err != nil || !u.Changed || u.GoesOn {
		t.Fatalf("%+v %v", u, err)
	}
	h.w.Net.Cut(h.w.Helper.At, true)
	p.patience = time.Millisecond
	p.unheard(time.Now().Add(-time.Second))
	if d, err := m.Get(ctx); err != nil || d.State != devices.Running {
		t.Fatalf("%+v %v", d, err)
	}
}

func TestARefusalAfterAnOrderThatMayHaveArrivedIsNoRefusal(t *testing.T) {
	t.Parallel()
	h, p := newHelper(t)
	l := p.o.Net.(*loop)
	h.set(func() { h.term = 2 })
	lose := func() {
		p.http.CloseIdleConnections()
		l.mu.Lock()
		defer l.mu.Unlock()
		l.lose = 1
	}
	lose()
	if _, err := p.UpdateImage(t.Context(), "phone", ""); !errors.Is(err, wire.ErrUnknown) {
		t.Fatal(err)
	}
	lose()
	if err := p.RestoreSnapshot(t.Context(), "phone", "s1"); !errors.Is(err, wire.ErrUnknown) || !errors.Is(err, wire.ErrTerm) {
		t.Fatal(err)
	}
}

func TestAMachineThatIsAtWorkForEverIsNotWaitedForNorAskedWithoutAPause(t *testing.T) {
	t.Parallel()
	h, p := newHelper(t)
	p.longest = func(wire.Kind) time.Duration { return time.Second }
	free := make(chan struct{})
	t.Cleanup(func() { close(free) })
	asked := 0
	h.set(func() {
		h.before = func(wire.Kind) *wire.Answer { <-free; return new(wire.Say(nil, nil)) }
		h.raw = func(path string) string {
			id, ok := strings.CutPrefix(path, wire.OrdersPath+"/")
			if !ok {
				return ""
			}
			h.set(func() { asked++ })
			return `{"id":"` + id + `","state":"running","progress":null,"answer":{"result":null,"refusal":null}}`
		}
	})
	began := time.Now()
	if err := p.Start(t.Context(), "phone"); !errors.Is(err, wire.ErrAway) {
		t.Fatal(err)
	}
	h.set(func() {
		if took := time.Since(began); asked > 2+int(took/againMin) {
			t.Fatalf("asked %d times in %s", asked, took)
		}
	})
}

func TestTheDataOfAPhoneElsewhereIsFittedThere(t *testing.T) {
	t.Parallel()
	h, p := newHelper(t)
	ctx := t.Context()
	if _, err := p.Create(ctx, devices.Spec{ID: "phone", Name: "Phone", Kind: devices.Phone, SidecarToken: strings.Repeat("k", 43)}); err != nil {
		t.Fatal(err)
	}
	want := phonefit.Report{Was: "amd64", Changed: true, Apps: []phonefit.App{{Package: "org.example.game", Signers: []string{}, ABIs: []string{"x86_64"}, Fate: phonefit.Off}}}
	h.fake.OnFit(func(phonefit.Job) (phonefit.Report, error) { return want, nil })
	if got, err := p.FitData(ctx, "phone", phonefit.Job{Arch: "arm64"}); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v %v", got, err)
	}
	h.fake.OnFit(func(phonefit.Job) (phonefit.Report, error) {
		return phonefit.Report{Apps: []phonefit.App{}, Error: "swap"}, phonefit.ErrSwap
	})
	if _, err := p.FitData(ctx, "phone", phonefit.Job{Arch: "arm64"}); !errors.Is(err, phonefit.ErrSwap) {
		t.Fatal(err)
	}
	h.fake.OnFit(func(phonefit.Job) (phonefit.Report, error) {
		return phonefit.Report{Apps: []phonefit.App{{Package: "../x", Fate: phonefit.Off}}}, nil
	})
	if _, err := p.FitData(ctx, "phone", phonefit.Job{Arch: "arm64"}); err == nil {
		t.Fatal("a report nobody makes was taken")
	}
}

func TestTheSpeedIsThatOfAsManyConnectionsAsACopyHas(t *testing.T) {
	t.Parallel()
	_, p := newHelper(t)
	if n, err := p.Speed(t.Context()); err != nil || n <= 0 {
		t.Fatal(n, err)
	}
}

func TestACopyOutlivesACutOfTenMinutes(t *testing.T) {
	t.Parallel()
	h, p := newHelper(t)
	if p.copies <= 10*time.Minute {
		t.Fatalf("a copy waits only %s", p.copies)
	}
	p.patience, p.quietFor = time.Millisecond, time.Millisecond
	end := time.Now().Add(300 * time.Millisecond)
	h.set(func() {
		h.before = func(wire.Kind) *wire.Answer {
			return new(wire.Say(wire.Saved{Snapshot: strings.Repeat("a", 64), Files: 1}, nil))
		}
		h.raw = func(string) string {
			if time.Now().Before(end) {
				panic(http.ErrAbortHandler)
			}
			return ""
		}
	})
	if _, err := p.Apps().Save(t.Context(), "demo", 1, run.Vault{Run: ids.New(wire.RunID), Password: strings.Repeat("p", 40), Hint: strings.Repeat("b", 64), Tags: []string{"one"}, At: time.Unix(1_800_000_000, 0).UTC()}, nil); err != nil {
		t.Fatal(err)
	}
}
