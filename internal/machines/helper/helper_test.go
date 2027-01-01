package helper

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/phonefit"
)

func TestMain(m *testing.M) {
	runtime.GOMAXPROCS(2)
	os.Exit(m.Run())
}

const (
	token  = "not-a-real-token-not-a-real-token"
	digest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

// phoneEngine is the fake with the parts it lacks.
type phoneEngine struct{ *fake.Provider }

func (phoneEngine) HasImage(context.Context) (bool, error) { return true, nil }
func (phoneEngine) FetchImage(_ context.Context, said func(devices.Fetched)) error {
	said(devices.Fetched{Bytes: 5, Total: 10})
	return nil
}
func (phoneEngine) PullSidecar(context.Context) error                   { return nil }
func (phoneEngine) UpdateSidecar(context.Context, string) (bool, error) { return true, nil }
func (phoneEngine) Stale(context.Context, string) (bool, error)         { return true, nil }
func (phoneEngine) Fault(context.Context, string) (devices.Fault, error) {
	return devices.Fault{Exit: 3}, nil
}

// carries is an engine that copies the phone. Nobody comes to its socket.
type carries struct {
	phoneEngine
	mu   sync.Mutex
	side devices.Side
	job  string
}

func (c *carries) StartCarry(ctx context.Context, id string, x devices.Carry) (devices.Dial, error) {
	if _, err := c.Get(ctx, id); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.side, c.job = x.Side, x.Job
	return func(context.Context) (net.Conn, error) { return nil, devices.ErrUnavailable }, nil
}

func (c *carries) EndCarry(_ context.Context, _, job string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.job == job {
		c.side, c.job = "", ""
	}
	return nil
}

func (c *carries) now() (devices.Side, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.side, c.job
}

type place struct {
	o     Options
	phone *carries
}

func bonded(t *testing.T) place {
	t.Helper()
	root := t.TempDir()
	p := place{phone: &carries{phoneEngine: phoneEngine{fake.New(nil)}}}
	t.Cleanup(func() { _ = p.phone.Close() })
	p.o = Options{Dir: filepath.Join(root, "machine"), Wishes: filepath.Join(root, "host"), Phone: p.phone, Backups: func(Dial) engine.Engine { return &runs{} }, Facts: func(context.Context) wire.Facts { return wire.Facts{Protocol: wire.Protocol} }}
	b := bond{Key: machinetest.NewKey(t).Open(), Joined: wire.Joined{
		Machine: ids.New(wire.MachineID), Name: "Attic", Address: wire.Main.Next(), Main: machinetest.NewKey(t).Public(), Term: wire.Term{Number: 10},
	}}
	if err := files(p.o.Dir).write(bondFile, b); err != nil {
		t.Fatal(err)
	}
	return p
}

func (p place) start(t *testing.T) *Helper {
	t.Helper()
	h, err := Load(p.o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h
}

func order(t *testing.T, kind wire.Kind, args any) wire.Order {
	t.Helper()
	b, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	o := wire.Order{Protocol: wire.Protocol, ID: ids.New(wire.OrderID), Term: wire.Term{Number: 10}, Kind: kind, Args: b}
	if strings.HasPrefix(string(kind), "phone.") {
		o.Placement = 3
	}
	if err := o.Check(); err != nil {
		t.Fatalf("%s: %v", kind, err)
	}
	return o
}

func again(o wire.Order) wire.Order {
	o.ID = ids.New(wire.OrderID)
	return o
}

func ended(t *testing.T, h *Helper, o wire.Order) wire.Report {
	t.Helper()
	if _, err := h.Take(o); err != nil {
		t.Fatalf("%s: %v", o.Kind, err)
	}
	r, err := h.Report(t.Context(), o.ID, wire.MaxWait)
	if err != nil || r.Check() != nil {
		t.Fatalf("%s: %v %+v", o.Kind, err, r)
	}
	return r
}

func done(t *testing.T, h *Helper, o wire.Order) wire.Report {
	t.Helper()
	r := ended(t, h, o)
	if r.State != wire.Done || r.Answer.Refusal != nil {
		t.Fatalf("%s: %s %+v", o.Kind, r.State, r.Answer.Refusal)
	}
	return r
}

var aSide = wire.Carry{Job: "sjob_aaaaaaaaaaaaaaaa", Side: devices.Give, Deep: []string{}, Drop: []string{}}

var spec = devices.Spec{ID: "phone", Name: "Phone", Kind: devices.Phone, SidecarToken: token}

func phone(a wire.Phone) wire.Phone {
	a.ID = "phone"
	return a
}

type act struct {
	kind wire.Kind
	args func(t *testing.T, p place) any
	// ready is what has to be there before.
	ready func(t *testing.T, p place)
	// after is true when the work is done.
	after func(t *testing.T, p place) bool
}

func create(t *testing.T, p place) {
	t.Helper()
	if _, err := p.phone.Create(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
}

func run(t *testing.T, p place) {
	t.Helper()
	create(t, p)
	if err := p.phone.Start(t.Context(), "phone"); err != nil {
		t.Fatal(err)
	}
}

func copied(t *testing.T, p place) {
	t.Helper()
	create(t, p)
	if _, err := p.phone.CreateSnapshot(t.Context(), "phone", "before", nil); err != nil {
		t.Fatal(err)
	}
}

func state(p place) devices.State {
	d, err := p.phone.Get(context.Background(), "phone")
	if err != nil {
		return devices.Missing
	}
	return d.State
}

func copies(p place) int {
	l, _ := p.phone.ListSnapshots(context.Background(), "phone")
	return len(l)
}

func wish(p place, name string) string {
	b, _ := os.ReadFile(filepath.Join(p.o.Wishes, name))
	return string(b)
}

func always(*testing.T, place) bool { return true }

func with(a wire.Phone) func(*testing.T, place) any {
	return func(*testing.T, place) any { return a }
}

func withCopy(t *testing.T, p place) any {
	l, err := p.phone.ListSnapshots(t.Context(), "phone")
	if err != nil || len(l) == 0 {
		t.Fatal(err, "no copy")
	}
	return phone(wire.Phone{Snapshot: l[0].ID})
}

func acts() []act {
	return []act{
		{wire.PhoneCreate, with(wire.Phone{Spec: &spec}), func(*testing.T, place) {}, func(_ *testing.T, p place) bool { return state(p) == devices.Stopped }},
		{wire.PhoneStart, with(phone(wire.Phone{})), create, func(_ *testing.T, p place) bool { return state(p) == devices.Running }},
		{wire.PhoneStop, with(phone(wire.Phone{})), run, func(_ *testing.T, p place) bool { return state(p) == devices.Stopped }},
		{wire.PhoneDelete, with(phone(wire.Phone{})), run, func(_ *testing.T, p place) bool { return state(p) == devices.Missing }},
		{wire.PhoneResources, with(phone(wire.Phone{Resources: &devices.Resources{CPUMillis: 2000, MemoryMiB: 2048}})), create, func(_ *testing.T, p place) bool {
			d, _ := p.phone.Get(context.Background(), "phone")
			return d.Resources.MemoryMiB == 2048
		}},
		{wire.PhoneFetch, with(wire.Phone{}), create, always},
		{wire.PhonePull, with(phone(wire.Phone{})), create, always},
		{wire.PhoneImage, with(phone(wire.Phone{Image: fake.DefaultImage})), create, always},
		{wire.PhoneImageRemove, with(wire.Phone{Image: "old"}), func(t *testing.T, p place) {
			create(t, p)
			p.phone.PublishImage("old", "sha256:old", true)
		}, func(_ *testing.T, p place) bool { return slices.Contains(p.phone.RemovedImages(), "sha256:old") }},
		{wire.PhoneSidecarPull, with(wire.Phone{}), create, always},
		{wire.PhoneSidecar, with(phone(wire.Phone{})), create, always},
		{wire.PhoneToken, with(phone(wire.Phone{Token: token + "2"})), create, always},
		{wire.PhoneCopy, with(phone(wire.Phone{Name: "nightly"})), create, func(_ *testing.T, p place) bool { return copies(p) > 0 }},
		{wire.PhoneCopyRemove, withCopy, copied, func(_ *testing.T, p place) bool { return copies(p) == 0 }},
		{wire.PhoneRestore, withCopy, copied, always},
		{wire.PhoneCopyEmpty, with(phone(wire.Phone{Name: "from-elsewhere"})), create, func(_ *testing.T, p place) bool { return copies(p) > 0 }},
		{wire.PhoneConfirm, with(phone(wire.Phone{})), func(t *testing.T, p place) {
			create(t, p)
			if err := p.phone.StartOnTrial(t.Context(), "phone", time.Minute); err != nil {
				t.Fatal(err)
			}
		}, func(_ *testing.T, p place) bool { return !p.phone.OnTrial("phone") }},
		{wire.PhoneFit, with(phone(wire.Phone{Fit: &phonefit.Job{Arch: "arm64"}})), create, func(_ *testing.T, p place) bool { return len(p.phone.Fits()) > 0 }},
		{wire.PhoneCarry, with(phone(wire.Phone{Carry: &aSide})), create, func(_ *testing.T, p place) bool {
			side, job := p.phone.now()
			return side == devices.Give && job == aSide.Job
		}},
		{wire.PhoneCarryEnd, with(phone(wire.Phone{Carry: &aSide})), func(t *testing.T, p place) {
			create(t, p)
			if _, err := p.phone.StartCarry(t.Context(), "phone", devices.Carry(aSide)); err != nil {
				t.Fatal(err)
			}
		}, func(_ *testing.T, p place) bool { side, _ := p.phone.now(); return side == "" }},
		{wire.PhoneWhole, with(phone(wire.Phone{Carry: &aSide})), func(t *testing.T, p place) { create(t, p); p.phone.Begin("phone", aSide.Job) }, func(t *testing.T, p place) bool {
			mark, err := p.phone.Mark(t.Context(), "phone")
			return err == nil && mark == devices.Mark{Job: aSide.Job}
		}},
		{wire.PhoneUsed, with(phone(wire.Phone{})), create, func(t *testing.T, p place) bool {
			mark, err := p.phone.Mark(t.Context(), "phone")
			return err == nil && mark.Number > 0
		}},
		{wire.PhoneCarryDrop, with(phone(wire.Phone{})), create, func(_ *testing.T, p place) bool { return p.phone.Drops() > 0 }},
		{wire.PhoneSave, withRun, copied, always},
		{wire.PhoneBring, withRun, copied, always},
		{wire.MachineAddresses, func(*testing.T, place) any {
			return wire.Addresses{UDP: []string{"new.example.com:20001"}, Panel: "https://new.example.com"}
		}, create, func(_ *testing.T, p place) bool {
			var b bond
			return files(p.o.Dir).read(bondFile, &b) == nil && b.Joined.Panel == "https://new.example.com" && b.Joined.UDP[0] == "new.example.com:20001"
		}},
		{wire.MachineWants, func(*testing.T, place) any {
			return json.RawMessage(`{"apps":true,"public":["203.0.113.4","2001:db8::4"]}`)
		}, create, func(_ *testing.T, p place) bool {
			return wish(p, wishApps) == "on\n" && wish(p, wishAddresses) == "203.0.113.4\n2001:db8::4\n"
		}},
		{wire.MachineUpdate, func(*testing.T, place) any { return wire.Update{Digest: digest} }, create, func(_ *testing.T, p place) bool { return wish(p, wishImage) == digest+"\n" }},
		{wire.MachineSystem, func(*testing.T, place) any { return wire.SystemWish{Do: wire.SystemUpdate, Number: 7} }, create, func(_ *testing.T, p place) bool {
			return wish(p, wishSystem) == "update 7\n"
		}},
		{wire.MachineDisks, func(*testing.T, place) any {
			return wire.DiskWish{Do: wire.DiskErase, Number: 8, Print: strings.Repeat("0a", 32), Expect: wire.ExpectEmpty}
		}, create, func(_ *testing.T, p place) bool {
			return wish(p, wishDisks) == "erase 8 "+strings.Repeat("0a", 32)+" empty\n"
		}},
		{wire.MachineLeave, func(*testing.T, place) any { return wire.Leave{Data: true} }, func(t *testing.T, p place) {
			copied(t, p)
			if err := p.phone.Start(t.Context(), "phone"); err != nil {
				t.Fatal(err)
			}
		}, func(_ *testing.T, p place) bool { return state(p) == devices.Missing }},
	}
}

func TestEveryOrderHasItsCase(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("../wire/order.go")
	if err != nil {
		t.Fatal(err)
	}
	var want, got []string
	for _, m := range regexp.MustCompile(`(?m)^\t(?:Phone|Machine)\w+\s+Kind = "([a-z.-]+)"$`).FindAllSubmatch(b, -1) {
		want = append(want, string(m[1]))
	}
	for _, a := range acts() {
		got = append(got, string(a.kind))
	}
	slices.Sort(want)
	slices.Sort(got)
	if len(want) == 0 || !slices.Equal(got, want) {
		t.Fatalf("cases for %v, orders are %v", got, want)
	}
}

// already is what repeating an order answers when the work was done before the crash.
func already(err error) bool {
	return err == nil || errors.Is(err, devices.ErrExists) || errors.Is(err, devices.ErrNotFound)
}

func TestEveryOrderIsRepeatedAfterACrashAtEachPoint(t *testing.T) {
	t.Parallel()
	for _, a := range acts() {
		for _, point := range []string{"believed", "noted", "worked", "written"} {
			t.Run(string(a.kind)+" "+point, func(t *testing.T) {
				t.Parallel()
				p := bonded(t)
				a.ready(t, p)
				if a.kind == wire.PhoneDelete {
					if err := files(p.o.Dir).write(placedFile, placed{Phone: "phone", Placement: 3}); err != nil {
						t.Fatal(err)
					}
				}
				o := order(t, a.kind, a.args(t, p))
				dead := p.start(t)
				if point == "believed" {
					if err := dead.believe(o, "phone"); err != nil {
						t.Fatal(err)
					}
				} else {
					there, release := make(chan struct{}), make(chan struct{})
					t.Cleanup(func() { close(release) })
					dead.at = func(at string) {
						if at == point {
							close(there)
							<-release
							runtime.Goexit()
						}
					}
					if _, err := dead.Take(o); err != nil {
						t.Fatal(err)
					}
					<-there
				}

				h := p.start(t)
				r, err := h.Report(t.Context(), o.ID, 0)
				switch point {
				case "believed":
					if !errors.Is(err, wire.ErrOrder) {
						t.Fatalf("an order that never began: %v %+v", err, r)
					}
					done(t, h, o)
				case "written":
					if err != nil || r.State != wire.Done || r.Answer.Refusal != nil {
						t.Fatalf("a result was lost: %v %+v", err, r)
					}
				default:
					if err != nil || r.Check() != nil || r.State != wire.Cut {
						t.Fatalf("%v %+v", err, r)
					}
					if same, err := h.Take(o); err != nil || same.State != wire.Cut {
						t.Fatalf("the same id again: %v %+v", err, same)
					}
					if point == "noted" && a.kind != wire.MachineLeave && a.kind != wire.PhoneCreate && state(p) == devices.Missing {
						t.Fatal("work was done without the main machine asking")
					}
					r = ended(t, h, again(o))
					if _, err := wire.Hear[json.RawMessage](r.Answer); r.State != wire.Done || !already(err) {
						t.Fatalf("under a new id: %s %v", r.State, err)
					}
				}
				if !a.after(t, p) {
					t.Fatal("the work is not done")
				}
			})
		}
	}
}

func TestTheSameOrderIsDoneOnce(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	h := p.start(t)
	done(t, h, order(t, wire.PhoneCreate, wire.Phone{Spec: &spec}))
	o := order(t, wire.PhoneCopy, phone(wire.Phone{Name: "once"}))
	first := done(t, h, o)
	h.Close()
	h = p.start(t)
	if r := done(t, h, o); string(r.Answer.Result) != string(first.Answer.Result) || copies(p) != 1 {
		t.Fatalf("%d copies, %s", copies(p), r.Answer.Result)
	}
	o.Kind = wire.PhoneStop
	if _, err := h.Take(o); !errors.Is(err, wire.ErrMessage) {
		t.Fatalf("another order under a known id: %v", err)
	}
}

func TestTermAndPlacement(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	h := p.start(t)
	create := order(t, wire.PhoneCreate, wire.Phone{Spec: &spec})
	create.Term.Number = 9
	if _, err := h.Take(create); !errors.Is(err, wire.ErrTerm) {
		t.Fatal(err)
	}
	create.Term = wire.Term{Number: 20, Proof: "p"}
	done(t, h, create)

	h.Close()
	h = p.start(t)
	refused := func(kind wire.Kind, term, placement int64, want error) {
		t.Helper()
		o := order(t, kind, phone(wire.Phone{}))
		o.Term.Number, o.Placement = term, placement
		if _, err := h.Take(o); !errors.Is(err, want) {
			t.Errorf("%s with term %d and placement %d: %v", kind, term, placement, err)
		}
	}
	refused(wire.PhoneStop, 19, 3, wire.ErrTerm)
	refused(wire.PhoneStop, 20, 2, wire.ErrPlacement)
	refused(wire.PhoneDelete, 20, 2, wire.ErrPlacement)
	refused(wire.PhoneDelete, 20, 4, wire.ErrPlacement)
	refused(wire.PhoneDelete, 99, 4, wire.ErrPlacement)
	refused(wire.PhoneStop, 19, 3, wire.ErrTerm)
	if state(p) != devices.Stopped {
		t.Fatal("the phone's data went for a placement it does not have")
	}
	back := order(t, wire.PhoneStart, phone(wire.Phone{}))
	back.Term.Number, back.Placement = 20, 5
	done(t, h, back)
	refused(wire.PhoneDelete, 20, 3, wire.ErrPlacement)
	gone := order(t, wire.PhoneDelete, phone(wire.Phone{}))
	gone.Term.Number, gone.Placement = 20, 5
	done(t, h, gone)
}

func TestAnotherProtocolMayOnlyUpdateAndLeave(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	h := p.start(t)
	for _, a := range acts() {
		if a.kind == wire.MachineLeave {
			continue
		}
		if a.kind == wire.PhoneCopyRemove || a.kind == wire.PhoneRestore {
			a.args = with(phone(wire.Phone{Snapshot: "s"}))
		}
		if a.kind == wire.PhoneSave || a.kind == wire.PhoneBring {
			a.args = with(aRun("s"))
		}
		o := order(t, a.kind, a.args(t, p))
		o.Protocol++
		_, err := h.Take(o)
		if want := a.kind == wire.MachineUpdate; (err == nil) != want || !want && !errors.Is(err, wire.ErrProtocol) {
			t.Errorf("%s: %v", a.kind, err)
		}
	}
	if _, err := h.Ask(t.Context(), wire.Question{Protocol: wire.Protocol + 1, Kind: wire.AskPhones}); !errors.Is(err, wire.ErrProtocol) {
		t.Error(err)
	}
	o := order(t, wire.MachineLeave, wire.Leave{})
	o.Protocol++
	done(t, h, o)
}

func TestTheLedgerHoldsTheLastOrdersAndNoSecret(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	h := p.start(t)
	first := order(t, wire.PhoneCreate, wire.Phone{Spec: &spec, Settings: wire.PhoneSettings{CA: "certificate-text"}})
	done(t, h, first)
	done(t, h, order(t, wire.PhoneToken, phone(wire.Phone{Token: token})))
	for range wire.MaxOrders {
		done(t, h, order(t, wire.PhoneStop, phone(wire.Phone{})))
	}
	if _, err := h.Report(t.Context(), first.ID, 0); !errors.Is(err, wire.ErrOrder) {
		t.Errorf("the oldest: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(p.o.Dir, ordersFile))
	if err != nil {
		t.Fatal(err)
	}
	var kept []entry
	if json.Unmarshal(b, &kept) != nil || len(kept) != wire.MaxOrders {
		t.Errorf("%d orders are kept", len(kept))
	}
	if strings.Contains(string(b), token) || strings.Contains(string(b), "certificate-text") {
		t.Error("the list of orders holds what an order carried")
	}
}

func TestAnOrderGoesOnWithoutTheLineAndIsCutWithTheMachine(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	create(t, p)
	h := p.start(t)
	begun, goOn := make(chan struct{}, maxRunning), make(chan struct{})
	p.phone.OnPullImage(func(ctx context.Context, said func(devices.Fetched)) error {
		said(devices.Fetched{Bytes: 1, Total: 4})
		begun <- struct{}{}
		select {
		case <-goOn:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	o := order(t, wire.PhonePull, phone(wire.Phone{}))
	if _, err := h.Take(o); err != nil {
		t.Fatal(err)
	}
	<-begun
	gone, hangUp := context.WithCancel(t.Context())
	hangUp()
	r, err := h.Report(gone, o.ID, wire.MaxWait)
	if err != nil || r.State != wire.Running || r.Progress == nil || r.Progress.Total != 4 || r.Check() != nil {
		t.Fatalf("%v %+v", err, r)
	}
	goOn <- struct{}{}
	if r := done(t, h, o); r.Progress == nil {
		t.Errorf("%+v", r)
	}

	for range maxRunning {
		if _, err := h.Take(again(o)); err != nil {
			t.Fatal(err)
		}
		<-begun
	}
	if _, err := h.Take(again(o)); !errors.Is(err, wire.ErrFull) {
		t.Errorf("one too many: %v", err)
	}
	h.Close()
	h = p.start(t)
	cut := 0
	for _, e := range h.orders.entries {
		if e.Report.State == wire.Cut {
			cut++
		}
	}
	if cut != maxRunning {
		t.Errorf("%d are cut", cut)
	}
}

func TestLeavingEndsWhatRuns(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	run(t, p)
	h := p.start(t)
	begun, ends, end := make(chan struct{}), make(chan struct{}), make(chan struct{})
	p.phone.OnPullImage(func(ctx context.Context, _ func(devices.Fetched)) error {
		close(begun)
		<-ctx.Done()
		close(ends)
		<-end
		return ctx.Err()
	})
	pull := order(t, wire.PhonePull, phone(wire.Phone{}))
	if _, err := h.Take(pull); err != nil {
		t.Fatal(err)
	}
	<-begun
	leave := order(t, wire.MachineLeave, wire.Leave{})
	if _, err := h.Take(leave); err != nil {
		t.Fatal(err)
	}
	<-ends
	if _, err := h.Take(order(t, wire.MachineLeave, wire.Leave{})); !errors.Is(err, wire.ErrFull) {
		t.Errorf("a machine that has not left yet says it did: %v", err)
	}
	close(end)
	done(t, h, leave)
	if _, err := h.Take(order(t, wire.MachineLeave, wire.Leave{})); !errors.Is(err, wire.ErrClosed) {
		t.Errorf("a machine that left: %v", err)
	}
	if state(p) != devices.Stopped {
		t.Errorf("without data the phone stops and stays, it is %s", state(p))
	}
	if r, err := h.Report(t.Context(), pull.ID, 0); err != nil || r.State != wire.Cut {
		t.Errorf("%v %+v", err, r)
	}
	if _, err := h.Take(order(t, wire.PhoneStart, phone(wire.Phone{}))); !errors.Is(err, wire.ErrClosed) {
		t.Errorf("an order after leaving: %v", err)
	}
}

func TestAStartStartsNoPhone(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	create(t, p)
	h := p.start(t)
	done(t, h, order(t, wire.PhoneStart, phone(wire.Phone{})))
	if err := p.phone.Stop(t.Context(), "phone"); err != nil {
		t.Fatal(err)
	}
	h.Close()
	p.start(t)
	if state(p) != devices.Stopped {
		t.Error("two machines could run one phone")
	}
}

func TestQuestions(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	h := p.start(t)
	copied(t, p)
	b, err := os.ReadFile("../wire/order.go")
	if err != nil {
		t.Fatal(err)
	}
	kinds := regexp.MustCompile(`(?m)^\tAsk\w+\s+Kind = "([a-z.-]+)"$`).FindAllSubmatch(b, -1)
	if len(kinds) == 0 {
		t.Fatal("no questions")
	}
	for _, m := range kinds {
		q := wire.Question{Protocol: wire.Protocol, Kind: wire.Kind(m[1]), Phone: phone(wire.Phone{})}
		if v, err := h.Ask(t.Context(), q); err != nil || v == nil {
			t.Errorf("%s: %v %v", q.Kind, v, err)
		}
	}
	h.o.Phone = bare{p.phone}
	if _, err := h.Ask(t.Context(), wire.Question{Protocol: wire.Protocol, Kind: wire.AskFault, Phone: phone(wire.Phone{})}); !errors.Is(err, devices.ErrUnavailable) {
		t.Errorf("a machine that cannot: %v", err)
	}
}

type bare struct{ devices.Provider }

func TestSettingsComeWithTheOrder(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	seen := make(chan wire.PhoneSettings, 2)
	p.o.Phone = reads{p.phone.phoneEngine, seen}
	h := p.start(t)
	want := wire.PhoneSettings{Image: "registry.example/device:16", CA: "certificate-text"}
	ended(t, h, order(t, wire.PhoneStart, phone(wire.Phone{Settings: want})))
	if got := <-seen; got != want {
		t.Errorf("%+v", got)
	}
	ended(t, h, order(t, wire.PhoneStart, phone(wire.Phone{})))
	if got := <-seen; got != (wire.PhoneSettings{}) {
		t.Errorf("settings of an order before: %+v", got)
	}
}

type reads struct {
	phoneEngine
	seen chan wire.PhoneSettings
}

func (r reads) Start(ctx context.Context, _ string) error {
	r.seen <- Settings(ctx)
	return nil
}

func TestABrokenProviderIsAnAnswer(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	p.o.Phone = bare{}
	h := p.start(t)
	r := ended(t, h, order(t, wire.PhoneStart, phone(wire.Phone{})))
	if _, err := wire.Hear[json.RawMessage](r.Answer); r.State != wire.Done || !errors.Is(err, devices.ErrUnavailable) {
		t.Errorf("%+v", r)
	}
	if _, err := h.Ask(t.Context(), wire.Question{Protocol: wire.Protocol, Kind: wire.AskPhones}); !errors.Is(err, devices.ErrUnavailable) {
		t.Error(err)
	}
}

func TestBrokenFiles(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	put := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(p.o.Dir, name), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(ordersFile)
	h := p.start(t)
	done(t, h, order(t, wire.MachineUpdate, wire.Update{Digest: digest}))
	h.Close()
	put(placedFile)
	if _, err := Load(p.o); err == nil {
		t.Error("where the phone belongs is unknown, and it starts")
	}
	if err := os.Remove(filepath.Join(p.o.Dir, bondFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p.o); !errors.Is(err, ErrNotJoined) {
		t.Error(err)
	}
}

func TestAnOrderThatCannotBeWrittenDownIsNotBegun(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	create(t, p)
	h := p.start(t)
	h.files = files(filepath.Join(p.o.Dir, bondFile, "no-folder"))
	h.orders.files = h.files
	o := order(t, wire.PhoneStart, phone(wire.Phone{}))
	if _, err := h.Take(o); !errors.Is(err, devices.ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := h.Report(t.Context(), o.ID, 0); !errors.Is(err, wire.ErrOrder) || state(p) != devices.Stopped {
		t.Errorf("%v %s", err, state(p))
	}
}

func short(t *testing.T) context.Context {
	t.Helper()
	ctx, stop := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(stop)
	return ctx
}

func TestAnotherAddressChangesNothingElse(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	read := func() (b bond) {
		if err := files(p.o.Dir).read(bondFile, &b); err != nil {
			t.Fatal(err)
		}
		return b
	}
	was := read()
	for _, bad := range []string{"panel.example.com", "ftp://panel.example.com", "https://a:b@panel.example.com", "https://panel.example.com/x", "https://panel.example.com/?x", "https://panel.example.com/#x", "https://", "https://:80"} {
		if err := Address(p.o.Dir, bad, 20001); !errors.Is(err, ErrAddress) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if !read().same(was) {
		t.Fatal("a refused address was written down")
	}
	if err := Address(p.o.Dir, "https://new.example.com:8443/", 20001); err != nil {
		t.Fatal(err)
	}
	is := read()
	if is.Joined.Panel != "https://new.example.com:8443" || !slices.Equal(is.Joined.UDP, []string{"new.example.com:20001"}) || is.Last.Panel == is.Joined.Panel {
		t.Errorf("%+v", is)
	}
	is.Joined.Panel, is.Joined.UDP, is.Last = was.Joined.Panel, was.Joined.UDP, was.Last
	if !is.same(was) {
		t.Errorf("%+v, was %+v", is, was)
	}
	if err := Address(t.TempDir(), "https://new.example.com", 20001); !errors.Is(err, ErrNotJoined) {
		t.Error(err)
	}
}

func TestTheAddressThatWorkedIsWrittenIntoItsOwnBondOnly(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	h := p.start(t)
	line, err := h.line()
	if err != nil {
		t.Fatal(err)
	}
	read := func() (b bond, err error) { err = files(p.o.Dir).read(bondFile, &b); return b, err }
	line.Reached(wire.Addresses{Panel: "https://one.example"})
	if b, err := read(); err != nil || b.Last.Panel != "https://one.example" {
		t.Fatal(b.Last, err)
	}
	if line, err = p.start(t).line(); err != nil || line.Last.Panel != "https://one.example" {
		t.Fatal(line.Last, err)
	}
	other, err := read()
	if err != nil {
		t.Fatal(err)
	}
	other.Joined.Machine = ids.New(wire.MachineID)
	if err := files(p.o.Dir).write(bondFile, other); err != nil {
		t.Fatal(err)
	}
	line.Reached(wire.Addresses{Panel: "https://two.example"})
	if b, err := read(); err != nil || b.Joined.Machine != other.Joined.Machine || b.Last.Panel != "https://one.example" {
		t.Fatal(b.Joined.Machine, b.Last, err)
	}
	if err := files(p.o.Dir).remove(bondFile); err != nil {
		t.Fatal(err)
	}
	line.Reached(wire.Addresses{Panel: "https://three.example"})
	if _, err := read(); err == nil {
		t.Fatal("a bond is there again after the machine left")
	}
}
