package serverapps_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func (r *rig) shared() serverapps.ServerShared {
	r.t.Helper()
	all := did[[]serverapps.ServerShared](r.t)(r.m.Shared(r.t.Context()))
	if len(all) != 1 {
		r.t.Fatalf("%+v", all)
	}
	return all[0]
}

func (r *rig) sharedEnds() serverapps.ServerSharedJob {
	r.t.Helper()
	r.until("a job on the shared folders", func() bool { j := r.shared().Job; return j != nil && j.Status != serverapps.JobRunning })
	return *r.shared().Job
}

func TestSharedFoldersComeBackBesideOrOverWhatIsThere(t *testing.T) {
	t.Parallel()
	r := started(t)
	ctx, all := t.Context(), runtest.SharedText(".")
	r.box.Write(all, "then")
	if _, err := r.m.CopyShared(ctx, "", serverapps.CopyByHand, owner); err != nil {
		t.Fatal(err)
	}
	if j := r.sharedEnds(); j.Status != serverapps.JobDone || j.Kind != serverapps.Copy {
		t.Fatalf("%+v", j)
	}
	copies := r.shared().Copies
	if len(copies) != 1 {
		t.Fatalf("%+v", copies)
	}
	in := serverapps.ServerSharedRestore{Copy: copies[0].ID}
	if _, err := r.m.RestoreShared(ctx, in, owner); !errors.Is(err, serverapps.ErrInvalid) {
		t.Error("nobody said where the files go:", err)
	}
	r.box.Write(all, "now")
	for how, want := range map[serverapps.SharedHow]string{serverapps.SharedFill: "now", serverapps.SharedBeside: "now", serverapps.SharedOver: "then"} {
		r.box.Write(all, "now")
		in.How = how
		if _, err := r.m.RestoreShared(ctx, in, agent); !errors.Is(err, serverapps.ErrYes) {
			t.Error("an agent:", err)
		}
		if _, err := r.m.RestoreShared(ctx, in, owner); err != nil {
			t.Fatal(how, err)
		}
		j := r.sharedEnds()
		if j.Status != serverapps.JobDone || r.box.Text(all) != want || len(r.box.Beside()) != 0 {
			t.Errorf("%s: %+v %q %v", how, j, r.box.Text(all), r.box.Beside())
		}
		if how == serverapps.SharedBeside && r.box.Text(runtest.SharedText(j.Into)) != "then" {
			t.Errorf("beside: %+v", j)
		}
	}
	if got := r.box.calls; slices.Contains(got, "stop") {
		t.Error("an app was touched:", got)
	}
}

func TestACopyOfSharedFoldersGoesOnAfterAStop(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.server()
	r.box.Write(runtest.SharedText("."), "then")
	if _, err := r.m.CopyShared(t.Context(), "", serverapps.CopyPlanned, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := r.m.CopyShared(t.Context(), "", serverapps.CopyByHand, owner); !errors.Is(err, serverapps.ErrBusy) {
		t.Error(err)
	}
	r.server()
	r.serve()
	if j := r.sharedEnds(); j.Status != serverapps.JobDone || len(r.shared().Copies) != 1 {
		t.Errorf("%+v", j)
	}
	r.copier.Fail(context.DeadlineExceeded)
	if _, err := r.m.CopyShared(t.Context(), "", serverapps.CopyByHand, owner); err != nil {
		t.Fatal(err)
	}
	if j := r.sharedEnds(); j.Status != serverapps.JobFailed || j.Code != serverapps.CodeCopy {
		t.Errorf("%+v", j)
	}
	r.copier.Fail(run.ErrDisk)
	if _, err := r.m.CopyShared(t.Context(), "", serverapps.CopyByHand, owner); err != nil {
		t.Fatal(err)
	}
	if j := r.sharedEnds(); j.Code != serverapps.CodeDisk {
		t.Errorf("%+v", j)
	}
	if n := r.notices(); len(n) != 2 || n[0].Kind != serverapps.NoticeShared {
		t.Errorf("%+v", n)
	}
}

func TestACopyOfSharedFoldersDoesNotFillTheDisk(t *testing.T) {
	t.Parallel()
	r := started(t)
	ctx := t.Context()
	r.install("notes")
	r.box.Write(runtest.SharedText("."), "then")
	r.copier.Room = 1 << 20
	r.m.Look(ctx)
	order := func(want serverapps.JobStatus, code string) {
		t.Helper()
		if _, err := r.m.CopyShared(ctx, "", serverapps.CopyByHand, owner); err != nil {
			t.Fatal(err)
		}
		if j := r.sharedEnds(); j.Status != want || j.Code != code {
			t.Fatalf("%+v", j)
		}
	}
	order(serverapps.JobFailed, serverapps.CodeDisk)
	r.copier.Room = 2 << 30
	order(serverapps.JobDone, "")
	r.copier.Room = 1 << 20
	order(serverapps.JobDone, "")
}

func TestWhatARestoreOfSharedFoldersLeftGoesWithTheNextJob(t *testing.T) {
	t.Parallel()
	r := started(t)
	ctx, name := t.Context(), spec.SharedOf("")
	r.box.Write(runtest.SharedText("."), "then")
	if _, err := r.m.CopyShared(ctx, "", serverapps.CopyByHand, owner); err != nil {
		t.Fatal(err)
	}
	r.sharedEnds()
	r.copier.Fail(run.ErrUnavailable)
	if _, err := r.m.RestoreShared(ctx, serverapps.ServerSharedRestore{Copy: r.shared().Copies[0].ID, How: serverapps.SharedOver}, owner); err != nil {
		t.Fatal(err)
	}
	j := r.sharedEnds()
	saved := did[run.Saved](t)(r.box.Save(ctx, name, 1, run.Vault{}, nil))
	if err := r.box.Bring(ctx, name, 1, j.ID, run.Vault{Snapshot: saved.Snapshot}, nil); err != nil || len(r.box.Beside()) != 1 {
		t.Fatal(err, r.box.Beside())
	}
	r.copier.Fail(nil)
	if _, err := r.m.CopyShared(ctx, "", serverapps.CopyByHand, owner); err != nil {
		t.Fatal(err)
	}
	if r.sharedEnds(); len(r.box.Beside()) != 0 {
		t.Error("it stays:", r.box.Beside())
	}
}
