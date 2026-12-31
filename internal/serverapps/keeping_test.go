package serverapps_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// keeper has one bucket of the app with a text for its files.
type keeper struct {
	mu      sync.Mutex
	text    string
	saved   map[string]string
	beside  map[string]string
	swapped map[string]bool
	moving  bool
	dropped []string
	lost    bool
	fails   map[string]error
	// first is called when the files are copied before the app stops.
	first func()
	// still counts copies of an app that stood still already, ended are the apps whose copies were ended.
	still int
	ended []string
}

func (k *keeper) can(what string) error { return k.fails[what] }

func (k *keeper) BucketsBeside(_ context.Context, _ string, copies []serverapps.ServerAppCopy) (serverapps.ServerAppKeptFiles, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := serverapps.ServerAppKeptFiles{Own: 1, Moving: k.moving, Made: map[string]int64{}}
	for _, c := range copies {
		out.Made[c.ID] = c.Created
	}
	return out, k.can("beside")
}

func (k *keeper) SaveBuckets(ctx context.Context, _ string, why serverapps.CopyTrigger, halts func(ctx context.Context) error) error {
	if halts != nil {
		if k.first != nil {
			k.first()
		}
		if err := halts(ctx); err != nil {
			return err
		}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.saved[string(why)] = k.text
	return k.can("save")
}

func (k *keeper) SaveStill(ctx context.Context, name string, why serverapps.CopyTrigger, copies func(ctx context.Context) error) error {
	k.mu.Lock()
	k.still++
	k.mu.Unlock()
	if err := copies(ctx); err != nil {
		return err
	}
	return k.SaveBuckets(ctx, name, why, nil)
}

func (k *keeper) EndCopies(_ context.Context, name string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.ended = append(k.ended, name)
}

func (k *keeper) ChooseBuckets(_ context.Context, _ string, at int64, all bool) (map[string]string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if at == 0 || !all && !k.lost {
		return map[string]string{}, k.can("choose")
	}
	return map[string]string{"notes-files": "bk_files"}, k.can("choose")
}

func (k *keeper) BringBucket(_ context.Context, _, id, job string, _ func(devices.Fetched)) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.beside[job] = "files then"; id != "bk_files" {
		return serverapps.ErrNotFound
	}
	return k.can("bring")
}

func (k *keeper) SwapBucket(_ context.Context, _, job string, back, lost bool) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, ok := k.beside[job]; !ok {
		return run.ErrNotFound
	}
	if k.swapped[job] == back {
		k.text, k.beside[job], k.swapped[job] = k.beside[job], k.text, !back
		if k.lost = back && lost; k.lost {
			k.text = ""
		}
	}
	if back && k.fails["back"] != nil {
		return k.fails["back"]
	}
	return k.can("swap")
}

func (k *keeper) DropBucket(_ context.Context, _, job string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.can("drop"); err != nil {
		return err
	}
	delete(k.beside, job)
	return nil
}

func (k *keeper) LostBuckets(context.Context, string) ([]string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.lost {
		return []string{}, nil
	}
	return []string{"notes-files"}, nil
}

func (k *keeper) DropBuckets(ctx context.Context, name string) error {
	if _, limited := ctx.Deadline(); !limited {
		return errors.New("this could take for ever")
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.can("drop"); err != nil {
		return err
	}
	k.dropped = append(k.dropped, name)
	clear(k.beside)
	return nil
}

func (k *keeper) is(t *testing.T, text string) {
	t.Helper()
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.text != text || len(k.beside) != 0 {
		t.Fatalf("the files are %q, beside them lies %v", k.text, k.beside)
	}
}

func keeps(t *testing.T) (*rig, *keeper) {
	t.Helper()
	k := &keeper{text: "files now", saved: map[string]string{}, beside: map[string]string{}, swapped: map[string]bool{}, fails: map[string]error{}}
	r := newRig(t)
	r.stored = k
	r.server()
	r.serve()
	restores(r)
	return r, k
}

func (r *rig) restoreFiles(keep bool) serverapps.ServerJob {
	r.t.Helper()
	return did[serverapps.ServerJob](r.t)(r.m.Restore(r.t.Context(), app, serverapps.ServerAppRestore{Copy: byHand(r.copies()).ID, Keep: keep, Files: true}, owner))
}

func TestTheFilesOfAnAppComeBackOnlyWhenAsked(t *testing.T) {
	t.Parallel()
	r, k := keeps(t)
	c := did[serverapps.ServerAppCopies](t)(r.m.Copies(t.Context(), app))
	if c.Files == nil || c.Files.Own != 1 || c.Files.Made[byHand(c.Copies).ID] == 0 {
		t.Fatalf("%+v", c.Files)
	}
	if j := r.ended(r.restore(true).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	if k.is(t, "files now"); len(k.saved) != 0 {
		t.Fatal(k.saved)
	}
	if j := r.ended(r.restoreFiles(true).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	if k.is(t, "files then"); !maps.Equal(k.saved, map[string]string{string(serverapps.CopyBeforeRestore): "files now"}) {
		t.Fatal(k.saved)
	}
}

func TestLostFilesComeBackUnasked(t *testing.T) {
	t.Parallel()
	r, k := keeps(t)
	k.lost = true
	if j := r.ended(r.restore(false).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	k.is(t, "files then")
}

func TestFilesThatMoveAreNotPutBack(t *testing.T) {
	t.Parallel()
	r, k := keeps(t)
	k.moving = true
	_, err := r.m.Restore(t.Context(), app, serverapps.ServerAppRestore{Copy: byHand(r.copies()).ID, Files: true}, owner)
	want(t, err, serverapps.ErrState)
	r.stored = nil
	r.server()
	_, err = r.m.Restore(t.Context(), app, serverapps.ServerAppRestore{Copy: byHand(r.copies()).ID, Files: true}, owner)
	want(t, err, serverapps.ErrNotBuilt)
}

func TestTheFilesGoBackWithTheApp(t *testing.T) {
	t.Parallel()
	for what, err := range map[string]error{"choose": objects.ErrAway, "bring": run.ErrDisk, "save": serverapps.ErrCopy, "start": nil} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			r, k := keeps(t)
			if k.fails[what] = err; what == "start" {
				r.box.ill(byHand(r.copies()).Plan, run.ServiceState{State: run.Failing, Exit: 1})
			}
			j := r.ended(r.restoreFiles(true).ID)
			if j.Status != serverapps.JobBack || r.box.Text(app) != "now" || len(r.box.Beside()) != 0 {
				t.Fatalf("%+v %q %v", j, r.box.Text(app), r.box.Beside())
			}
			k.is(t, "files now")
		})
	}
}

func TestARestoreWithFilesOutlivesTheServerAtEveryStep(t *testing.T) {
	t.Parallel()
	for _, step := range serverapps.Steps[serverapps.Restore][1:] {
		for _, when := range moments {
			t.Run(string(step)+" "+when, func(t *testing.T) {
				t.Parallel()
				r, k := keeps(t)
				if j := r.cut(step, when, func(r *rig) serverapps.ServerJob { return r.restoreFiles(true) }); j.Status != serverapps.JobDone || r.box.Text(app) != "then" {
					t.Fatalf("%+v %q", j, r.box.Text(app))
				}
				k.is(t, "files then")
			})
		}
	}
}

func TestAnAppThatStoodStillBeforeARestartGoesFirst(t *testing.T) {
	t.Parallel()
	r, k := keeps(t)
	if j := r.cut(serverapps.StepCopy, "during", func(r *rig) serverapps.ServerJob { return r.restoreFiles(true) }); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	if k.is(t, "files then"); k.still != 1 {
		t.Fatalf("%d copies went first", k.still)
	}
}

func TestWhatLiesBesideTheFilesIsDroppedLater(t *testing.T) {
	t.Parallel()
	r, k := keeps(t)
	k.fails["drop"] = errors.New("the disk does not answer")
	r.ended(r.restoreFiles(false).ID)
	k.mu.Lock()
	if k.fails["drop"] = nil; len(k.beside) != 1 {
		t.Error("nothing was left beside")
	}
	k.mu.Unlock()
	for range 3 {
		r.advance(2 * time.Hour)
		r.m.CleanUp(t.Context())
	}
	k.is(t, "files then")
}

func TestLostFilesThatWentBackAreLostAgain(t *testing.T) {
	t.Parallel()
	r, k := keeps(t)
	k.text, k.lost = "", true
	then := byHand(r.copies()).Plan
	r.box.ill(then, run.ServiceState{State: run.Failing, Exit: 1})
	if j := r.ended(r.restore(false).ID); j.Status != serverapps.JobBack {
		t.Fatalf("%+v", j)
	}
	if k.is(t, ""); !k.lost {
		t.Fatal("an empty bucket hides the loss")
	}
	r.box.well(then)
	if j := r.ended(r.restore(false).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	k.is(t, "files then")
}

func TestAnAppRunsWhileItsFilesAreCopiedFirst(t *testing.T) {
	t.Parallel()
	r, k := keeps(t)
	var seen run.State
	k.first = func() { seen = r.onMachine().State }
	if j := r.ended(r.restoreFiles(true).ID); j.Status != serverapps.JobDone || seen != run.Healthy {
		t.Fatalf("%+v %q", j, seen)
	}
}

func TestNothingStaysBesideTheFilesOfAnAppThatGoes(t *testing.T) {
	t.Parallel()
	for name, goes := range map[string]func(r *rig) serverapps.ServerJob{
		"removed": func(r *rig) serverapps.ServerJob {
			return did[serverapps.ServerJob](r.t)(r.m.Remove(r.t.Context(), app, true, owner))
		},
		"put away": func(r *rig) serverapps.ServerJob {
			return did[serverapps.ServerJob](r.t)(r.m.PutAway(r.t.Context(), app, serverapps.ServerAppPutAway{AsIs: true}, owner))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, k := keeps(t)
			r.storage = &desk{at: map[string]string{}}
			r.server()
			r.serve()
			k.fails["back"] = errors.New("the engine is away")
			r.box.ill(byHand(r.copies()).Plan, run.ServiceState{State: run.Failing, Exit: 1})
			r.ended(r.restoreFiles(false).ID)
			k.mu.Lock()
			left := len(k.beside)
			k.mu.Unlock()
			if left != 1 {
				t.Fatal("nothing was left beside")
			}
			if j := r.ended(goes(r).ID); j.Status != serverapps.JobDone {
				t.Fatalf("%+v", j)
			}
			k.mu.Lock()
			defer k.mu.Unlock()
			want := app
			if name == "put away" {
				want = spec.AwayOf(r.aways()[0].ID)
			}
			if len(k.beside) != 0 || !slices.Contains(k.dropped, want) {
				t.Fatal(k.beside, k.dropped)
			}
			if slices.Contains(k.ended, want) != (name == "removed") {
				t.Fatal("copies were ended of", k.ended)
			}
		})
	}
}
