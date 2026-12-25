package backup

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store"
)

func nextServer(t *testing.T, st *store.Store, data string, c *clock, d Devices) *Service {
	t.Helper()
	s := New(st.DB, st.Q, data, "test", c.now)
	if err := s.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.SetDevices(d)
	return s
}

func lastOf(t *testing.T, s *Service) BackupRestore {
	t.Helper()
	st := s.Status(t.Context(), "off", Keep{3, 3})
	if st.LastRestore == nil || st.Restoring != nil || st.Running {
		t.Fatalf("%+v %+v, running %v", st.LastRestore, st.Restoring, st.Running)
	}
	return *st.LastRestore
}

func TestARestoreOfThePhoneThatIsCutOffIsTakenUpAndTold(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		end  error
		code string
	}{"finished": {}, "given up": {fleet.ErrGivenUp, codeInterrupted}, "failed": {errors.New("boom"), "failed"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			svc, st, data, c := setup(t)
			devs := &FakeDevices{}
			svc.SetDevices(devs)
			it, err := svc.CreatePhone(ctx, "image")
			if err != nil {
				t.Fatal(err)
			}
			devs.Hold = make(chan struct{})
			if _, err := svc.StartRestore(ctx, it.ID, RestoreRequest{}); err != nil {
				t.Fatal(err)
			}
			ref := it.Devices[0].Ref
			phone := &FakeDevices{}
			next := nextServer(t, st, data, c, phone)
			if s := next.Status(ctx, "off", Keep{3, 3}); s.Restoring == nil || s.Restoring.ID != it.ID || !s.Restoring.PhoneOnly || s.LastRestore != nil {
				t.Fatalf("%+v %+v", s.Restoring, s.LastRestore)
			}
			if _, err := next.CreatePhone(ctx, "image"); !errors.Is(err, ErrBusy) {
				t.Fatal("a copy over a restore that is not over:", err)
			}
			if err := next.Resume(ctx); err != nil || !slices.Equal(phone.Ordered, []string{ref}) {
				t.Fatal(phone.Ordered, err)
			}
			next.RestoreEnded(ctx, "another", nil)
			c.t = c.t.Add(time.Minute)
			next.RestoreEnded(ctx, ref, tc.end)
			next.RestoreEnded(ctx, ref, errors.New("told twice"))
			want := BackupRestore{ID: it.ID, PhoneOnly: true, Error: tc.code, Finished: c.t.Unix()}
			if got := lastOf(t, next); got != want {
				t.Fatalf("%+v, want %+v", got, want)
			}
			later := nextServer(t, st, data, c, phone)
			if err := later.Resume(ctx); err != nil || len(phone.Ordered) != 1 || lastOf(t, later) != want {
				t.Fatalf("%+v %v %v", lastOf(t, later), phone.Ordered, err)
			}
			close(devs.Hold)
			svc.Wait()
		})
	}
}

func TestARestoreOfThePhoneThatEndedIsStillKnownAfterARestart(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, st, data, c := setup(t)
	devs := &FakeDevices{}
	svc.SetDevices(devs)
	it, err := svc.CreatePhone(ctx, "image")
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"", "failed"} {
		if code != "" {
			devs.Err = errors.New("boom")
		}
		if _, err := svc.StartRestore(ctx, it.ID, RestoreRequest{}); err != nil {
			t.Fatal(err)
		}
		svc.Wait()
		if got := lastOf(t, nextServer(t, st, data, c, devs)); got != lastOf(t, svc) || got.ID != it.ID || got.Error != code {
			t.Fatalf("%+v", got)
		}
	}
}

func TestAPhoneThatIsSlowAfterItsRestoreHasItsDataBack(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, _, _, _ := setup(t)
	devs := &FakeDevices{Hold: make(chan struct{})}
	svc.SetDevices(devs)
	it, err := svc.CreatePhone(ctx, "image")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartRestore(ctx, it.ID, RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
	svc.RestoreEnded(ctx, it.Devices[0].Ref, nil)
	if st := svc.Status(ctx, "off", Keep{3, 3}); st.Restoring == nil || !st.Running {
		t.Fatal("over before the phone is back")
	}
	devs.mu.Lock()
	devs.Err = fleet.ErrNotRunning
	devs.mu.Unlock()
	close(devs.Hold)
	svc.Wait()
	if got := lastOf(t, svc); got.Error != "" {
		t.Fatalf("%+v", got)
	}
}

func TestAServerThatEndsLeavesTheRestoreOpen(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, st, data, c := setup(t)
	devs := &FakeDevices{Hold: make(chan struct{})}
	svc.SetDevices(devs)
	it, err := svc.CreatePhone(ctx, "image")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartRestore(ctx, it.ID, RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
	devs.mu.Lock()
	devs.Err = errors.New("cut off")
	devs.mu.Unlock()
	svc.stop()
	close(devs.Hold)
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
	if s := nextServer(t, st, data, c, devs).Status(ctx, "off", Keep{3, 3}); s.Restoring == nil {
		t.Fatalf("%+v", s.LastRestore)
	}
}

func TestARestoreOfTheServerThatIsCutOffDidNotHappen(t *testing.T) {
	t.Parallel()
	svc, st, data, c := setup(t)
	it, err := svc.Create(t.Context(), "manual")
	if err != nil {
		t.Fatal(err)
	}
	if err := writeLast(data, lastRestore{ID: it.ID, Open: true}, syncPath, os.Rename); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(svc.staging(), nameDB), "half")
	want := BackupRestore{ID: it.ID, Error: codeInterrupted, Finished: c.t.Unix()}
	for range 2 {
		if got := lastOf(t, nextServer(t, st, data, c, nil)); got != want || there(svc.staging()) {
			t.Fatalf("%+v", got)
		}
	}
}

func TestARestoreOfTheServerIsKnownAfterItTookItsPlace(t *testing.T) {
	t.Parallel()
	for name, cut := range map[string]bool{"told": false, "cut off right after it was staged": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			svc, st, data, c := setup(t)
			it, err := svc.Create(ctx, "manual")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.StartRestore(ctx, it.ID, RestoreRequest{}); err != nil {
				t.Fatal(err)
			}
			svc.Wait()
			if got := lastOf(t, svc); !got.NeedsRestart || got.Copy == "" {
				t.Fatalf("%+v", got)
			}
			if cut {
				if err := writeLast(data, lastRestore{ID: it.ID, Open: true}, syncPath, os.Rename); err != nil {
					t.Fatal(err)
				}
			}
			_ = st.Close()
			if _, err := ApplyPending(data); err != nil {
				t.Fatal(err)
			}
			if got := lastOf(t, nextServer(t, reopen(t, data), data, c, nil)); got.ID != it.ID || got.NeedsRestart || got.Error != "" || !cut && got.Copy == "" {
				t.Fatalf("%+v", got)
			}
		})
	}
}

func TestAnEndThatCannotBeStoredIsNotDoneTwice(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, st, data, c := setup(t)
	devs := &FakeDevices{Hold: make(chan struct{})}
	svc.SetDevices(devs)
	it, err := svc.CreatePhone(ctx, "image")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartRestore(ctx, it.ID, RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
	svc.mu.Lock()
	svc.sync = func(string) error { return errors.New("no space") }
	svc.mu.Unlock()
	svc.RestoreEnded(ctx, it.Devices[0].Ref, nil)
	close(devs.Hold)
	svc.Wait()
	next := nextServer(t, st, data, c, devs)
	if err := next.Resume(ctx); err != nil || len(devs.Ordered) != 0 {
		t.Fatal("the phone loses what it got since:", devs.Ordered, err)
	}
	if _, err := svc.StartRestore(ctx, it.ID, RestoreRequest{}); err == nil || svc.Running() {
		t.Fatal("a restore began that a restart would forget")
	}
}

func TestACancelledOrForgottenRestoreIsNotToldAgain(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(*Service) error{"cancelled": (*Service).CancelRestore, "reset": (*Service).Forget} {
		svc, st, data, c := setup(t)
		it, err := svc.Create(t.Context(), "manual")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.StartRestore(t.Context(), it.ID, RestoreRequest{}); err != nil {
			t.Fatal(err)
		}
		svc.Wait()
		if err := end(svc); err != nil {
			t.Fatal(name, err)
		}
		if s := nextServer(t, st, data, c, nil).Status(t.Context(), "off", Keep{3, 3}); s.LastRestore != nil {
			t.Fatalf("%s: %+v", name, s.LastRestore)
		}
	}
}

func TestADamagedNoteOfARestoreIsNone(t *testing.T) {
	t.Parallel()
	for _, b := range []string{"", "{", "[]", `{"open":true}`, strings.Repeat("x", 100)} {
		_, st, data, c := setup(t)
		put(t, filepath.Join(data, lastFile), b)
		if s := nextServer(t, st, data, c, nil).Status(t.Context(), "off", Keep{3, 3}); s.LastRestore != nil || s.Restoring != nil {
			t.Fatalf("%q: %+v", b, s)
		}
	}
}

func TestTheCopyOfAnUpdateIsListedOnceWithItsSize(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, _, _, c := setup(t)
	made := PhoneCopy{Ref: "s-1", Name: "Before image update", Created: c.t, Size: 42, Update: true}
	nameless := made
	nameless.Size = 0
	svc.SetDevices(&FakeDevices{Loose: []PhoneCopy{nameless}})
	if err := errors.Join(svc.AddCopy(ctx, made), svc.AddCopy(ctx, made), svc.AdoptCopies(ctx)); err != nil {
		t.Fatal(err)
	}
	l, err := svc.List(ctx, OfPhone, "", 10)
	if err != nil || len(l.Items) != 1 || l.Items[0].Size != 42 || l.Items[0].Trigger != triggerUpdate || l.Items[0].Label != labelImage {
		t.Fatalf("%+v %v", l.Items, err)
	}
}
