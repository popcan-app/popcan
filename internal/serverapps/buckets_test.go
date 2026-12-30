package serverapps_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// desk keeps for each slot of an app the storage it was made in.
type desk struct {
	mu     sync.Mutex
	at     map[string]string
	secret string
	ended  []string
	err    error
}

func (d *desk) Give(_ context.Context, app string, want []spec.Storage, at string) (objects.Values, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.err != nil {
		return objects.Values{}, d.err
	}
	v := objects.Values{Address: "http://popcan.internal:9000", Host: spec.PopcanHost, Port: "9000", Region: objects.Region, Key: "PCkeyof" + app, Secret: objects.NewSecret(d.secret), Buckets: map[string]string{}}
	for _, s := range want {
		if d.at[s.Name] == "" {
			if at == "" {
				at = "usual"
			}
			d.at[s.Name] = at
		}
		v.Buckets[s.Name] = app + "-" + s.Name
	}
	return v, nil
}

func (d *desk) End(_ context.Context, app string, files bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.err != nil {
		return d.err
	}
	d.ended = append(d.ended, fmt.Sprint(app, " ", files))
	return nil
}

func (d *desk) fail(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.err = err
}

type page struct {
	objects.StorageService
	cards []objects.StorageCard
}

func (p page) Page(context.Context) (objects.StoragesPage, error) {
	return objects.StoragesPage{Storages: p.cards}, nil
}

type cards struct {
	objects.BucketService
	list []objects.BucketCard
}

func (c cards) Cards(context.Context) ([]objects.BucketCard, error) { return c.list, nil }

const storing = `  storage:
    files:
      ask: Pictures
      set: {web: {BUCKET: $PopcanBucket_files, S3_KEY: $PopcanS3Key, S3_SECRET: $PopcanS3Secret}}
    notes:
      ask: Notes
      set: {web: {NOTES: $PopcanBucket_notes}}
`

func withDesk(t *testing.T) (*rig, *desk) {
	t.Helper()
	d := &desk{at: map[string]string{}, secret: "a long secret of the bucket"}
	r := newRig(t)
	r.storage = d
	r.storages = page{cards: []objects.StorageCard{
		{ID: "sto_far", Name: "Far", Kind: objects.Outside, State: objects.Away},
		{ID: "sto_b", Name: "Bee", Kind: objects.Outside, State: objects.Works},
		{ID: "sto_a", Name: "Here", Kind: objects.Own, State: objects.Works, Usual: true, Free: 5},
	}}
	r.buckets = cards{list: []objects.BucketCard{{Name: "notes-files", App: app, For: "Pictures", Bytes: 7}, {Name: "x", App: "other", For: "Pictures"}}}
	r.server()
	r.serve()
	return r, d
}

func (r *rig) choose(hash string, at map[string]string) serverapps.ServerJob {
	r.t.Helper()
	a := did[serverapps.ServerAppApplied](r.t)(r.m.Apply(r.t.Context(), app, serverapps.ServerAppApply{Plan: hash, Storage: at}, owner))
	return r.ended(a.Job.ID)
}

func (r *rig) prepared() (string, run.Slot) {
	r.box.mu.Lock()
	defer r.box.mu.Unlock()
	var all strings.Builder
	for _, v := range r.box.slot.Plan.Services[0].Env {
		all.WriteString(v.Name + "=" + r.box.slot.Fill(v.Value) + " ")
	}
	return all.String(), r.box.slot
}

func TestTheOwnerChoosesWhereTheFilesOfAnAppGo(t *testing.T) {
	t.Parallel()
	r, d := withDesk(t)
	c := r.draft(version("1") + storing)
	if c.Plan.NeedsMe || c.Storage == nil || len(c.Storage.Asks) != 2 || c.Storage.Asks[0].Folder || len(c.Storage.Offers) != 3 ||
		c.Storage.Offers[0].ID != "sto_a" || c.Storage.Offers[2].Why != "away" {
		t.Fatalf("%+v", c.Storage)
	}
	for _, bad := range []map[string]string{{"other": "sto_a"}, {"other": ""}} {
		_, err := r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Storage: bad}, owner)
		want(t, err, serverapps.ErrInvalid)
	}
	_, err := r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Storage: map[string]string{"files": "sto_a"}}, agent)
	want(t, err, serverapps.ErrYes)
	if j := r.choose(c.Plan.Hash, map[string]string{"files": "sto_a", "notes": "sto_b"}); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	r.sound()
	if d.at["files"] != "sto_a" || d.at["notes"] != "sto_b" {
		t.Error(d.at)
	}
	env, slot := r.prepared()
	if !strings.Contains(env, "BUCKET=notes-files ") || !strings.Contains(env, "NOTES=notes-notes ") || !strings.Contains(env, "S3_SECRET=a long secret of the bucket ") || len(slot.Plan.Ways()) != 1 {
		t.Error(env)
	}
	got := r.get()
	if !strings.Contains(got.Files.Override, "use: true") || len(got.Buckets) != 1 || got.Buckets[0].Slot != "files" || got.Buckets[0].Bytes != 7 {
		t.Errorf("%+v %+v", got.Files, got.Buckets)
	}
	r.box.lines = []run.Line{{Service: "web", Text: "signing with a long secret of the bucket and PCkeyofnotes"}}
	if lines := did[[]run.Line](t)(r.m.Logs(t.Context(), app, serverapps.ServerAppLogQuery{Most: 5})); strings.Contains(lines[0].Text, "long secret") || strings.Contains(lines[0].Text, "PCkeyof") {
		t.Error(lines)
	}
	d.fail(objects.ErrAway)
	if lines, err := r.m.Logs(t.Context(), app, serverapps.ServerAppLogQuery{Most: 5}); err == nil {
		t.Error("a log nobody could clean is shown", lines)
	}
	d.fail(nil)

	r.good(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, false, owner)).ID)
	if len(d.ended) != 0 {
		t.Error("an app that can come back lost its key", d.ended)
	}
	a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: r.get().Draft.Hash, Again: true, Yes: true}, owner))
	r.good(a.Job.ID)
	r.good(did[serverapps.ServerJob](t)(r.m.RemoveAll(t.Context(), app, owner)).ID)
	if !slices.Equal(d.ended, []string{"notes true"}) {
		t.Error(d.ended)
	}
}

func TestADataFolderAndABucketGoApart(t *testing.T) {
	t.Parallel()
	r, d := withDesk(t)
	c := r.draft(version("1") + storing)
	if j := r.choose(c.Plan.Hash, map[string]string{"files": "", "notes": ""}); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	if env, s := r.prepared(); len(d.at) != 0 || len(s.Given) != 0 || strings.Contains(env, "BUCKET") {
		t.Fatal("a folder made a bucket", d.at, env)
	}
	c = r.draft(version("1") + storing)
	if !c.Storage.Asks[0].Folder {
		t.Error("nobody says that the files of now stay behind")
	}
	a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: r.row().Plan, Storage: map[string]string{"files": "sto_b"}}, owner))
	if j := r.ended(a.Job.ID); j.Kind != serverapps.Change || j.Status != serverapps.JobDone || d.at["files"] != "sto_b" || d.at["notes"] != "" {
		t.Fatalf("%+v %v", j, d.at)
	}
	r.sound()
	r.good(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, true, owner)).ID)
	if !slices.Equal(d.ended, []string{"notes false"}) {
		t.Error("the bucket went with the data of the folder", d.ended)
	}
}

func TestAnAgentCannotGiveAnAppABucket(t *testing.T) {
	t.Parallel()
	r, d := withDesk(t)
	r.installed(version("1") + storing)
	over := "x-popcan: {storage: {files: {use: true}}}\n"
	c := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), app, serverapps.ServerAppFiles{Compose: version("1") + storing, Override: over}, agent))
	if !c.Plan.NeedsMe || !slices.ContainsFunc(c.Plan.Changes, func(x spec.Change) bool { return x.What == spec.StorageChanged }) {
		t.Fatalf("%+v", c.Plan)
	}
	if a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash}, agent)); !a.Asks || len(d.at) != 0 {
		t.Fatal(a, d.at)
	}
	a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner))
	if r.good(a.Job.ID); d.at["files"] != "usual" {
		t.Error(d.at)
	}
}

func TestAnAppThatNeedsABucketIsNotInstalledWithoutOne(t *testing.T) {
	t.Parallel()
	r, d := withDesk(t)
	c := r.draft(version("1") + strings.Replace(storing, "ask: Pictures", "ask: Pictures\n      needed: true", 1))
	if !c.Plan.NeedsMe || !c.Storage.Asks[0].Needed {
		t.Fatalf("%+v", c)
	}
	for _, at := range []map[string]string{nil, {"files": ""}} {
		_, err := r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true, Storage: at}, owner)
		want(t, err, serverapps.ErrStorage)
	}
	d.fail(objects.ErrAway)
	a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true, Storage: map[string]string{"files": "sto_a"}}, owner))
	if j := r.ended(a.Job.ID); j.Status != serverapps.JobFailed || j.Code != serverapps.CodeStorageAway || r.row().State != string(serverapps.Draft) {
		t.Fatalf("%+v", j)
	}
	d.fail(errors.New("no"))
	a = did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: r.get().Draft.Hash, Yes: true, Storage: map[string]string{"files": "sto_a"}}, owner))
	if j := r.ended(a.Job.ID); j.Code != serverapps.CodeStorage {
		t.Fatalf("%+v", j)
	}
	d.fail(nil)
	r.good(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, false, owner)).ID)
	if !slices.Equal(d.ended, []string{"notes true"}) {
		t.Error("an app that never ran leaves a bucket", d.ended)
	}
}

func TestOnlyTheServerOfPopcanGivesBuckets(t *testing.T) {
	t.Parallel()
	r, _ := withDesk(t)
	r.list = []machines.AppMachine{{ID: "m_main", Main: true}, {ID: "m_far", Name: "Far"}}
	c := r.draft(version("1") + storing)
	_, err := r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Machine: "m_far", Storage: map[string]string{"files": "sto_a"}}, owner)
	want(t, err, serverapps.ErrFit)
}

func TestAJobWithABucketOutlivesTheServer(t *testing.T) {
	t.Parallel()
	for _, step := range []serverapps.Step{serverapps.StepPrepare, serverapps.StepStart, serverapps.StepSwitch} {
		r, d := withDesk(t)
		c := r.draft(version("1") + storing)
		j := r.cut(step, "before", func(r *rig) serverapps.ServerJob {
			a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Storage: map[string]string{"files": "sto_b"}}, owner))
			return *a.Job
		})
		if j.Status != serverapps.JobDone || d.at["files"] != "sto_b" {
			t.Errorf("%s: %+v %v", step, j, d.at)
		}
		r.sound()
	}
}
