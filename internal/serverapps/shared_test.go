package serverapps_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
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
