package fleet

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/remote"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/phonefit"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
	"github.com/popcan-app/popcan/internal/serverapps/carry/carrytest"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

// side is a machine whose line can be cut.
type side struct {
	*fake.Provider
	away atomic.Bool
	// refuses is an engine that is there and stops nothing.
	refuses atomic.Bool
	arch    string
	// point is told before and after every order, and may end the server there.
	point func(what string)
}

func (s *side) around(what string, do func() error) error {
	s.point("before " + what)
	if err := s.line(); err != nil {
		return err
	}
	err := do()
	s.point("after " + what)
	return err
}

func (s *side) Create(ctx context.Context, spec devices.Spec) (d devices.Device, err error) {
	return d, s.around("create", func() error { d, err = s.Provider.Create(ctx, spec); return err })
}

func (s *side) StartOnTrial(ctx context.Context, id string, trial time.Duration) error {
	return s.around("trial", func() error { return s.Provider.StartOnTrial(ctx, id, trial) })
}

func (s *side) ConfirmTrial(ctx context.Context, id string) error {
	return s.around("confirm", func() error { return s.Provider.ConfirmTrial(ctx, id) })
}

func (s *side) line() error {
	if s.away.Load() {
		return wire.ErrAway
	}
	return nil
}

func (s *side) Get(ctx context.Context, id string) (devices.Device, error) {
	if err := s.line(); err != nil {
		return devices.Device{}, err
	}
	return s.Provider.Get(ctx, id)
}

func (s *side) DataID(ctx context.Context, id string) (string, error) {
	if err := s.line(); err != nil {
		return "", err
	}
	return s.Provider.DataID(ctx, id)
}

func (s *side) Stop(ctx context.Context, id string) error {
	if s.refuses.Load() {
		return devices.ErrUnavailable
	}
	return s.around("stop", func() error { return s.Provider.Stop(ctx, id) })
}

func (s *side) Start(ctx context.Context, id string) error {
	return s.around("start", func() error { return s.Provider.Start(ctx, id) })
}

func (s *side) Delete(ctx context.Context, id string) error {
	return s.around("delete", func() error { return s.Provider.Delete(ctx, id) })
}

type swaps struct {
	files   map[string]machines.PhoneApp
	cleared atomic.Int32
	kept    atomic.Int32
}

func (s *swaps) Find(context.Context, string, []phonefit.App) (map[string]machines.PhoneApp, error) {
	return s.files, nil
}

func (s *swaps) Bring(_ context.Context, _ string, apps []phonefit.App) ([]phonefit.Swap, error) {
	out := []phonefit.Swap{}
	for _, a := range apps {
		out = append(out, phonefit.Swap{Package: a.Package, SHA256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"})
	}
	return out, nil
}

func (*swaps) Take(context.Context, string, phonefit.App, int64, io.Reader) error { return nil }

func (s *swaps) Clear(_ context.Context, keep bool) error {
	if keep {
		s.kept.Add(1)
	}
	s.cleared.Add(1)
	return nil
}

// world has the main machine "" and two others, with everything that outlives the server.
type world struct {
	t     *testing.T
	st    *store.Store
	sides map[string]*side
	carry *carrytest.Opener
	swaps *swaps
	on    atomic.Bool
	later atomic.Int64
	moved atomic.Int32
	f     *Manager
	m     *Mover
	// still are machines that cannot move a phone, taken those the owner removed.
	still, taken []string
	takes        sync.Mutex
	point        func(what string)
}

func (w *world) gone(machine string) bool {
	w.takes.Lock()
	defer w.takes.Unlock()
	return slices.Contains(w.taken, machine)
}

func (w *world) now() time.Time { return time.Now().Add(time.Duration(w.later.Load())) }

func (*world) KeyOf(_ context.Context, id string) (string, error) {
	if id == "main" {
		return "", nil
	}
	return id, nil
}

func (*world) IDOf(_ context.Context, key string) (string, error) {
	if key == "" {
		return "main", nil
	}
	return key, nil
}

func (w *world) PhoneAt(_ context.Context, key string, _ int64) (devices.Provider, func() error, error) {
	s, ok := w.sides[key]
	if !ok || w.gone(key) {
		return nil, nil, machines.ErrNotFound
	}
	return s, func() error { return nil }, nil
}

func (*world) PhoneMoved(context.Context) error { return nil }

func (w *world) Targets(ctx context.Context) ([]machines.PhoneTarget, error) {
	at := w.at()
	out := []machines.PhoneTarget{}
	for _, key := range []string{"", "m1", "m2"} {
		if w.gone(key) {
			continue
		}
		id, _ := w.IDOf(ctx, key)
		x := machines.PhoneTarget{Machine: id, Main: key == "", Here: key == at.Machine, Arch: w.sides[key].arch, Moves: !slices.Contains(w.still, key), Problems: []machines.Problem{}}
		if w.sides[key].away.Load() {
			x.Problems = append(x.Problems, machines.Problem{Code: machines.ProblemAway, Hard: true})
		}
		out = append(out, x)
	}
	return out, nil
}

func (w *world) at() db.PhonePlacedRow {
	w.t.Helper()
	at, err := w.st.Q.PhonePlaced(context.Background(), PhoneID)
	if err != nil {
		w.t.Fatal(err)
	}
	return at
}

func newWorld(t *testing.T) *world {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	w := &world{t: t, st: st, sides: map[string]*side{}, carry: &carrytest.Opener{From: carry.Size{Now: 7, Disk: 10}, To: carry.Size{Free: 2 << 30}, Bytes: 5}, swaps: &swaps{}, point: func(string) {}}
	w.carry.During = func(call string) { w.point("copy: " + call) }
	w.on.Store(true)
	for _, key := range []string{"", "m1", "m2"} {
		if key != "" {
			if err := st.Q.MachineAdd(t.Context(), db.MachineAddParams{ID: key, Name: key, PublicKey: key, Address: key, Now: 1}); err != nil {
				t.Fatal(err)
			}
		}
		p := fake.New(w.now)
		t.Cleanup(func() { _ = p.Close() })
		w.sides[key] = &side{Provider: p, arch: "amd64", point: func(what string) { w.point(key + " " + what) }}
	}
	w.boot()
	if err := w.f.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := w.f.known(t.Context()); err != nil {
		t.Fatal(err)
	}
	return w
}

// boot is a server that starts on what the last one left.
func (w *world) boot() {
	w.t.Helper()
	p := remote.NewPlaced(func(ctx context.Context) (remote.Place, error) {
		at, err := w.st.Q.PhonePlaced(ctx, PhoneID)
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		}
		if err != nil {
			return remote.Place{}, err
		}
		if w.gone(at.Machine) {
			return remote.Place{}, wire.ErrAway
		}
		return remote.Place{Machine: at.Machine, Phone: w.sides[at.Machine], Arch: w.sides[at.Machine].arch}, nil
	})
	w.f = New(Options{Provider: p, Queries: w.st.Q, Now: w.now})
	w.m = NewMover(MoverOptions{
		Fleet: w.f, Store: w.st, Ground: w, Carry: marks{w}, Swaps: w.swaps, On: func(context.Context) bool { return w.on.Load() }, Now: w.now, Log: store.NopLogger(),
		Moved: func(context.Context, bool) { w.moved.Add(1) },
	})
	w.m.poll, w.m.up, w.m.dueAfter = 5*time.Millisecond, 2*time.Second, 0
	w.m.each = 5 * time.Millisecond
	f := w.f
	w.t.Cleanup(func() { _ = f.Close() })
	if err := w.m.Hold(context.Background()); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) runs() []string {
	out := []string{}
	for _, key := range []string{"", "m1", "m2"} {
		if d, err := w.sides[key].Provider.Get(context.Background(), PhoneID); err == nil && d.State == devices.Running {
			id, _ := w.IDOf(context.Background(), key)
			out = append(out, id)
		}
	}
	return out
}

func (w *world) onlyRuns(where ...string) {
	w.t.Helper()
	if got := w.runs(); !slices.Equal(got, where) {
		w.t.Fatalf("the phone runs on %v, want %v", got, where)
	}
}

func (w *world) round() machines.PhoneMove {
	w.t.Helper()
	if err := w.m.round(context.Background()); err != nil {
		w.t.Fatal(err)
	}
	return w.last()
}

func (w *world) last() machines.PhoneMove {
	w.t.Helper()
	s, err := w.m.State(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	if s.Job == nil {
		return machines.PhoneMove{}
	}
	return *s.Job
}

func (w *world) move(to string) {
	w.t.Helper()
	if _, err := w.m.Move(context.Background(), to); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) ways() []string {
	list, err := w.st.Q.WaysBackOf(context.Background(), MoveThing)
	if err != nil {
		w.t.Fatal(err)
	}
	out := []string{}
	for _, x := range list {
		id, _ := w.IDOf(context.Background(), x.Machine)
		out = append(out, id)
	}
	return out
}

func ended(t *testing.T, j machines.PhoneMove, status, code string) {
	t.Helper()
	if j.Status != status || j.Code != code {
		t.Fatalf("the move is %s %q at %s, want %s %q", j.Status, j.Code, j.Step, status, code)
	}
}

func TestThePhoneStaysWhilePopcanMoves(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if err := w.st.Q.PutSetting(t.Context(), db.PutSettingParams{Key: machines.Setting, Value: "true"}); err != nil {
		t.Fatal(err)
	}
	if err := w.st.Q.ServerJobCreate(t.Context(), db.ServerJobCreateParams{ID: "sjob_aaaaaaaaaaaaaaaa", Thing: machines.MainJobs, Kind: "main-move", Step: "warm", Data: "{}", Actor: "owner", StartedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.m.Move(t.Context(), "m1"); !errors.Is(err, machines.ErrMainMoves) {
		t.Fatal(err)
	}
}

func TestThePhoneMovesAndComesBack(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	was := w.at()
	w.move("m1")
	if _, err := w.m.Move(t.Context(), "m2"); !errors.Is(err, machines.ErrMoving) {
		t.Fatal("a second move:", err)
	}
	j := w.round()
	ended(t, j, "done", "")
	if slices.Contains(j.Steps, machines.StepFit) || j.Bytes == 0 {
		t.Fatalf("%+v", j)
	}
	w.onlyRuns("m1")
	if at := w.at(); at.Machine != "m1" || at.Placement <= was.Placement {
		t.Fatalf("%+v", at)
	}
	if w.sides["m1"].OnTrial(PhoneID) {
		t.Fatal("nobody told the phone to stay")
	}
	s, err := w.m.State(t.Context())
	if err != nil || s.Back == nil || s.Back.Machine != "main" || s.Back.Loses || s.Back.Until-s.Back.Since != 7*24*3600 {
		t.Fatalf("%+v %v", s.Back, err)
	}
	if got := w.carry.Since(); !slices.Equal(got, []int64{7}) || len(w.carry.Jobs()) != 0 {
		t.Fatal(got, w.carry.Jobs())
	}
	if err := w.f.WaitReady(t.Context(), 5*time.Second); err != nil {
		t.Fatal("the server does not find the phone:", err)
	}
	if _, err := w.m.Back(t.Context()); err != nil {
		t.Fatal(err)
	}
	ended(t, w.round(), "done", "")
	w.onlyRuns("main")
	if got := w.carry.Since(); !slices.Equal(got, []int64{7, 7}) {
		t.Fatal("the phone is off while data from before is compared", got)
	}
	if got := w.carry.Overs(); !slices.Equal(got, []bool{false, true}) {
		t.Fatal("data that was there before needs a full comparison", got)
	}
	if got := w.ways(); !slices.Equal(got, []string{"m1"}) || w.moved.Load() != 2 {
		t.Fatal(got, w.moved.Load())
	}
}

func TestAMoveGoesOnWhereTheServerEnded(t *testing.T) {
	t.Parallel()
	for _, step := range machines.PhoneMoveSteps[machines.PhoneMoves] {
		t.Run(string(step), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.sides["m1"].arch = "arm64"
			w.move("m1")
			ctx, end := context.WithCancel(t.Context())
			w.m.hook = func(s machines.PhoneStep, _ string) {
				if len(w.runs()) > 1 {
					t.Error("two phones run at", s)
				}
				if s == step {
					end()
				}
			}
			if err := w.m.round(ctx); !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			w.boot()
			w.f.resume(t.Context())
			if len(w.runs()) > 1 {
				t.Fatal("the new server started a second phone")
			}
			ended(t, w.round(), "done", "")
			w.onlyRuns("m1")
			if w.at().Machine != "m1" || !slices.Equal(w.ways(), []string{"main"}) {
				t.Fatal(w.at(), w.ways())
			}
		})
	}
}

func TestAStopLeavesThePhoneWhereItWas(t *testing.T) {
	t.Parallel()
	steps := machines.PhoneMoveSteps[machines.PhoneMoves]
	for _, step := range steps[:slices.Index(steps, machines.StepSwitch)] {
		t.Run(string(step), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.sides["m1"].arch = "arm64"
			w.move("m1")
			w.m.hook = func(s machines.PhoneStep, _ string) {
				if s == step {
					if _, err := w.m.Stop(context.Background()); err != nil {
						t.Error(err)
					}
				}
			}
			j := w.round()
			if j.Status == "running" || j.Code != codeStopped {
				t.Fatalf("%+v", j)
			}
			w.onlyRuns("main")
			if _, err := w.sides["m1"].DataID(t.Context(), PhoneID); !errors.Is(err, devices.ErrNotFound) {
				t.Fatal("half a phone stays there:", err)
			}
			if w.at().Machine != "" || len(w.ways()) != 0 {
				t.Fatal(w.at(), w.ways())
			}
			release, err := w.f.claim(WorkCopy)
			if err != nil {
				t.Fatal("the phone is still held:", err)
			}
			release()
		})
	}
}

func TestWhatFailsIsUndone(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		do   func(w *world)
		code string
	}{
		"differs": {func(w *world) { w.carry.Fail("compare", carry.ErrDiffers) }, codeDiffers},
		"room":    {func(w *world) { w.carry.From.Disk = 3 << 29 }, codeDisk},
		"sick":    {func(w *world) { w.sides["m1"].PublishImage(fake.DefaultImage, "sha256:sick", false) }, string(machines.StepTrial)},
		"taken": {func(w *world) {
			if _, err := w.sides["m1"].Create(context.Background(), devices.Spec{ID: PhoneID, Name: "Phone", Kind: devices.Phone, SidecarToken: "pcs_0123456789abcdef0123456789abcdef", DataID: "d0123456789abcdef"}); err != nil {
				t.Fatal(err)
			}
		}, codeTaken},
		"fit": {func(w *world) {
			w.sides["m1"].arch = "arm64"
			w.sides["m1"].OnFit(func(phonefit.Job) (phonefit.Report, error) { return phonefit.Report{}, phonefit.ErrFormat })
		}, string(machines.StepFit)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.m.up = 200 * time.Millisecond
			if name != "taken" {
				x.do(w)
			}
			w.move("m1")
			if name == "taken" {
				x.do(w)
			}
			j := w.round()
			if j.Status == "running" || j.Status == "done" || j.Code != x.code {
				t.Fatalf("%+v", j)
			}
			w.onlyRuns("main")
			has, err := w.sides["m1"].DataID(t.Context(), PhoneID)
			if name == "taken" && has != "d0123456789abcdef" || name != "taken" && !errors.Is(err, devices.ErrNotFound) {
				t.Fatal(has, err)
			}
		})
	}
}

func TestALineThatIsCutIsTriedAgainAndNotForEver(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.carry.Fail("last", carry.ErrFailed)
	w.move("m1")
	ended(t, w.round(), "running", codeLine)
	w.onlyRuns()
	w.on.Store(false)
	w.later.Store(int64(moveLast + time.Minute))
	ended(t, w.round(), statusBack, codeLine)
	w.onlyRuns("main")
}

func TestAppsGetTheirFilesForTheOtherProcessor(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.sides["m1"].arch = "arm64"
	w.swaps.files = map[string]machines.PhoneApp{"org.player": {Fate: machines.AppStore, Name: "3.7.2"}}
	w.sides[""].OnFit(func(phonefit.Job) (phonefit.Report, error) {
		return phonefit.Report{Was: "amd64", Apps: []phonefit.App{{Package: "org.notes", Fate: phonefit.Runs}, {Package: "org.player", Fate: phonefit.Off}, {Package: "org.game", Fate: phonefit.Off}}}, nil
	})
	apps, err := w.m.Apps(t.Context(), "m1")
	if err != nil || len(apps) != 3 || apps[0].Fate != machines.AppRuns || apps[1].Fate != machines.AppStore || apps[1].Name != "3.7.2" || apps[2].Fate != machines.AppOff {
		t.Fatalf("%+v %v", apps, err)
	}
	if apps, err := w.m.Apps(t.Context(), "m2"); err != nil || len(apps) != 0 {
		t.Fatal("the same processor changes apps:", apps, err)
	}
	if err := w.f.WaitReady(t.Context(), 5*time.Second); err != nil {
		t.Fatal(err)
	}
	w.move("m1")
	j := w.round()
	ended(t, j, "done", "")
	if !slices.Contains(j.Steps, machines.StepFit) {
		t.Fatal(j.Steps)
	}
	fits := w.sides["m1"].Fits()
	if len(fits) != 1 || fits[0].Look || fits[0].Arch != "arm64" || len(fits[0].Swaps) != 1 || fits[0].Swaps[0].Package != "org.player" || w.swaps.cleared.Load() != 1 {
		t.Fatalf("%+v", fits)
	}
}

func TestWithoutTheWordStoppedTheOwnerIsAsked(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.m.up = 50 * time.Millisecond
	w.sides["m1"].PublishImage(fake.DefaultImage, "sha256:sick", false)
	w.move("m1")
	w.m.hook = func(s machines.PhoneStep, _ string) {
		if s == machines.StepTrial {
			w.sides["m1"].away.Store(true)
		}
	}
	if _, err := w.m.Off(t.Context()); !errors.Is(err, machines.ErrNoWay) {
		t.Fatal(err)
	}
	ended(t, w.round(), "running", codeAway)
	w.later.Store(int64(2*moveLast + time.Minute))
	ended(t, w.round(), "running", codeOff)
	w.boot()
	w.f.resume(t.Context())
	ended(t, w.round(), "running", codeOff)
	w.onlyRuns()
	if _, err := w.m.Off(t.Context()); err != nil {
		t.Fatal(err)
	}
	ended(t, w.round(), statusBack, codeAway)
	w.onlyRuns("main")
	w.sides["m1"].away.Store(false)
	if err := w.f.WaitReady(t.Context(), 5*time.Second); err != nil {
		t.Fatal(err)
	}
	w.round()
	if _, err := w.sides["m1"].DataID(t.Context(), PhoneID); !errors.Is(err, devices.ErrNotFound) || len(w.ways()) != 0 {
		t.Fatal("what the move left there stays:", err, w.ways())
	}
}

func TestALostMachineLeavesTheOldSide(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.move("m1")
	ended(t, w.round(), "done", "")
	w.sides["m1"].away.Store(true)
	if s, err := w.m.State(t.Context()); err != nil || s.Back == nil || !s.Back.Loses {
		t.Fatalf("%+v %v", s.Back, err)
	}
	j, err := w.m.Back(t.Context())
	if err != nil || j.Kind != machines.PhoneReclaims {
		t.Fatalf("%+v %v", j, err)
	}
	ended(t, w.round(), "running", codeOff)
	w.onlyRuns("m1")
	if _, err := w.m.Off(t.Context()); err != nil {
		t.Fatal(err)
	}
	// The machine was turned off, as the owner said.
	if err := w.sides["m1"].Provider.Stop(t.Context(), PhoneID); err != nil {
		t.Fatal(err)
	}
	ended(t, w.round(), "done", "")
	w.onlyRuns("main")
	if w.at().Machine != "" || len(w.ways()) != 0 || w.sides[""].OnTrial(PhoneID) {
		t.Fatal(w.at(), w.ways())
	}
	// It comes back with its phone on.
	if err := w.sides["m1"].Provider.Start(t.Context(), PhoneID); err != nil {
		t.Fatal(err)
	}
	w.sides["m1"].away.Store(false)
	w.later.Store(int64(30 * 24 * time.Hour))
	if _, err := w.m.Move(t.Context(), "m1"); !errors.Is(err, machines.ErrTaken) {
		t.Fatal("a move that cannot end well was ordered:", err)
	}
	w.round()
	w.onlyRuns("main")
	s, err := w.m.State(t.Context())
	if err != nil || !slices.Contains(s.Targets[1].Problems, machines.Problem{Code: machines.ProblemTaken, Hard: true}) || len(s.Targets[2].Problems) != 0 {
		t.Fatalf("%+v %v", s.Targets, err)
	}
	if len(s.Others) != 1 || s.Others[0] != (machines.PhoneOther{Machine: "m1", Same: true, State: "stopped"}) {
		t.Fatalf("%+v %v", s.Others, err)
	}
	if _, err := w.sides["m1"].DataID(t.Context(), PhoneID); err != nil {
		t.Fatal("a phone was deleted without a word:", err)
	}
	if err := w.m.Discard(t.Context(), "main"); !errors.Is(err, machines.ErrState) {
		t.Fatal("the phone in use:", err)
	}
	if err := w.m.Discard(t.Context(), "m1"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.sides["m1"].DataID(t.Context(), PhoneID); !errors.Is(err, devices.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestAMachineThatAnswersAgainIsNotLost(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.move("m1")
	ended(t, w.round(), "done", "")
	w.sides["m1"].away.Store(true)
	if _, err := w.m.Back(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.sides["m1"].away.Store(false)
	ended(t, w.round(), statusFailed, codeReturned)
	w.onlyRuns("m1")
}

func TestTheOldSideComesBackOnTheImageOfNow(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.move("m1")
	ended(t, w.round(), "done", "")
	for _, s := range w.sides {
		s.PublishImage(fake.DefaultImage, "sha256:newer", true)
	}
	if _, err := w.sides["m1"].Provider.Get(t.Context(), PhoneID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.m.Back(t.Context()); err != nil {
		t.Fatal(err)
	}
	ended(t, w.round(), "done", "")
	if d, err := w.sides[""].Provider.Get(t.Context(), PhoneID); err != nil || d.ImageID != "sha256:newer" {
		t.Fatalf("%+v %v", d, err)
	}
}

func TestAMachineThatAnswersAfterTheOwnersWordIsNotLost(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.move("m1")
	ended(t, w.round(), "done", "")
	w.sides["m1"].away.Store(true)
	if _, err := w.m.Back(t.Context()); err != nil {
		t.Fatal(err)
	}
	ended(t, w.round(), "running", codeOff)
	if _, err := w.m.Off(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.sides["m1"].away.Store(false)
	ended(t, w.round(), statusFailed, codeReturned)
	w.onlyRuns("m1")
}

func TestTheOldSideGoesAfterAWeekWhenThePhoneIsWell(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.move("m1")
	ended(t, w.round(), "done", "")
	w.round()
	if s, err := w.m.State(t.Context()); err != nil || len(s.Others) != 1 || !s.Others[0].Known {
		t.Fatalf("%+v %v", s, err)
	}
	w.later.Store(int64(moveKeeps + time.Minute))
	w.sides["m1"].away.Store(true)
	w.f.drop(PhoneID)
	w.round()
	if _, err := w.sides[""].DataID(t.Context(), PhoneID); err != nil {
		t.Fatal("the old side went while the new one does not answer:", err)
	}
	w.sides["m1"].away.Store(false)
	if err := w.f.WaitReady(t.Context(), 5*time.Second); err != nil {
		t.Fatal(err)
	}
	w.round()
	if _, err := w.sides[""].DataID(t.Context(), PhoneID); !errors.Is(err, devices.ErrNotFound) || len(w.ways()) != 0 {
		t.Fatal(err, w.ways())
	}
	w.onlyRuns("m1")
}

func TestAMoveOfAPhoneThatIsOffLeavesItOff(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if err := w.f.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.move("m1")
	ended(t, w.round(), "done", "")
	w.onlyRuns()
	if w.at().Machine != "m1" {
		t.Fatal(w.at())
	}
}

func TestNothingMovesWhatIsNotThereOrNotBuilt(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if _, err := w.m.Move(t.Context(), "main"); !errors.Is(err, machines.ErrState) {
		t.Fatal("to where it is:", err)
	}
	if _, err := w.m.Back(t.Context()); !errors.Is(err, machines.ErrNoWay) {
		t.Fatal(err)
	}
	was := w.at()
	for _, still := range []string{"", "m1"} {
		w.still = []string{still}
		if _, err := w.m.Move(t.Context(), "m1"); !errors.Is(err, machines.ErrNotBuilt) {
			t.Fatalf("%q cannot move a phone: %v", still, err)
		}
		s, err := w.m.State(t.Context())
		if err != nil || s.Job != nil || !slices.Contains(s.Targets[1].Problems, machines.Problem{Code: machines.ProblemMove, Hard: true}) {
			t.Fatalf("%+v %v", s, err)
		}
	}
	w.still = nil
	w.carry.Fail("sizes", errors.ErrUnsupported)
	w.move("m1")
	ended(t, w.round(), statusBack, codeNotBuilt)
	w.onlyRuns("main")
	if w.at() != was {
		t.Fatal(w.at())
	}
	if err := w.f.Remove(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := w.m.Move(t.Context(), "m1"); !errors.Is(err, machines.ErrNoPhone) {
		t.Fatal(err)
	}
}

func TestAMoveOfAnOlderBackupTouchesNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.move("m1")
	old := w.last()
	ended(t, w.round(), "done", "")
	if _, err := w.st.DB.ExecContext(t.Context(), "UPDATE server_jobs SET status = 'running', step = 'warm', data = json_set(data, '$.switched', json('false')), ended_at = 0 WHERE id = ?", old.ID); err != nil {
		t.Fatal(err)
	}
	before := len(w.carry.Calls())
	ended(t, w.round(), statusFailed, codeInterrupted)
	w.onlyRuns("m1")
	if w.at().Machine != "m1" || len(w.carry.Calls()) != before {
		t.Fatal(w.at(), w.carry.Calls())
	}
}
