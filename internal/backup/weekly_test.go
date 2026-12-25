package backup

import (
	"errors"
	"testing"
	"time"
)

func TestOneWeeklyCopyIsKeptApartFromTheOthers(t *testing.T) {
	svc, _, _, c := setup(t)
	ctx := t.Context()
	devs := &FakeDevices{}
	svc.SetDevices(devs)
	due := func(want bool) {
		t.Helper()
		if got, err := svc.WeeklyDue(ctx); err != nil || got != want {
			t.Fatalf("due %v %v, want %v", got, err, want)
		}
	}
	due(true)
	before, err := svc.CreatePhone(ctx, "image")
	if err != nil {
		t.Fatal(err)
	}
	due(true)
	first, err := svc.CreateWeekly(ctx)
	if err != nil || first.Trigger != "weekly" || !first.PhoneOnly || first.Status != "done" || len(first.Devices) != 1 {
		t.Fatalf("%+v %v", first, err)
	}
	if st := svc.Status(ctx, "off", Keep{1, 1}); st.PhoneCopy != first.Finished {
		t.Fatalf("%+v", st)
	}
	due(false)
	c.t = c.t.Add(weeklyEvery - time.Second)
	due(false)
	c.t = c.t.Add(time.Second)
	due(true)
	later, _ := svc.CreatePhone(ctx, "app:com.example.notes")
	if _, err := svc.Prune(ctx, Keep{1, 1}); err != nil {
		t.Fatal(err)
	}
	if got := listed(t, svc); len(got) != 2 || got[first.ID].ID == "" || got[later.ID].ID == "" || got[before.ID].ID != "" {
		t.Fatalf("a copy before an update pushed out the weekly one: %+v", got)
	}
	devs.Err = errors.New("no space")
	if _, err := svc.CreateWeekly(ctx); err == nil {
		t.Fatal("no error")
	}
	if got := listed(t, svc); got[first.ID].Status != "done" {
		t.Fatal("a failed copy cost the last good one")
	}
	due(true)
	devs.Err = nil
	c.t = c.t.Add(time.Second)
	second, err := svc.CreateWeekly(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := listed(t, svc); got[first.ID].ID != "" || got[second.ID].Status != "done" || got[later.ID].Status != "done" {
		t.Fatalf("%+v", got)
	}
	if _, err := svc.Pin(ctx, second.ID, true); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(weeklyEvery)
	if _, err := svc.CreateWeekly(ctx); err != nil {
		t.Fatal(err)
	}
	if got := listed(t, svc); got[second.ID].Status != "done" {
		t.Fatal("a pinned copy is gone")
	}
}

func TestAFinishedCopyIsKeptWhenThePhoneIsSlowToComeBack(t *testing.T) {
	svc, _, _, _ := setup(t)
	ctx := t.Context()
	late := errors.New("not back yet")
	devs := &FakeDevices{Late: late}
	svc.SetDevices(devs)
	for _, copied := range []func() (BackupItem, error){
		func() (BackupItem, error) { return svc.CreateWeekly(ctx) },
		func() (BackupItem, error) { return svc.CreatePhone(ctx, "image") },
	} {
		it, err := copied()
		if !errors.Is(err, late) || it.Status != "done" || len(it.Devices) != 1 || len(devs.Dropped) != 0 {
			t.Fatalf("%+v %v", it, err)
		}
		if got := listed(t, svc)[it.ID]; got.Status != "done" {
			t.Fatalf("%+v", got)
		}
	}
}
