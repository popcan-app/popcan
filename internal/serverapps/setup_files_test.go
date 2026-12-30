package serverapps_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/shelf/shelftest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// sets is a draft as the chat of an app makes it.
func (r *rig) sets(name, compose string, changes ...serverapps.ServerAppFileChange) serverapps.ServerAppCheck {
	r.t.Helper()
	f, base, err := r.m.SetupFiles(r.t.Context(), name)
	if err != nil {
		r.t.Fatal(err)
	}
	if compose != "" {
		f.Compose = compose
	}
	in := serverapps.ServerAppEdit{Base: base, Files: &f, Changes: changes}
	c := did[serverapps.ServerAppCheck](r.t)(r.m.CheckEdit(r.t.Context(), name, in, agent))
	out := did[serverapps.ServerAppCheck](r.t)(r.m.Edit(r.t.Context(), name, in, agent))
	if (c.Plan == nil) != (out.Plan == nil) || c.Plan != nil && c.Plan.Hash != out.Plan.Hash {
		r.t.Fatalf("the check said something else: %+v %+v", c, out)
	}
	return out
}

func (r *rig) own(path string) string {
	r.t.Helper()
	return string(did[[]byte](r.t)(r.m.OwnFile(r.t.Context(), app, "", path)))
}

func TestAnAgentOfASetupAddsFilesAndARefusedDraftLeavesThem(t *testing.T) {
	t.Parallel()
	r, _ := withChats(t)
	r.installed(version("1"))
	r.edit(owner, withFiles("1"), put("a", "one"))
	r.installed(withFiles("1"))
	r.begins()

	c := r.sets(app, "", put("a", "two"), put("b", "new"))
	if c.Plan == nil || r.own("a") != "two" || r.names() != "a b" {
		t.Fatalf("%+v %s", c, r.names())
	}
	if a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash}, agent)); !a.Asks {
		t.Fatalf("a changed file runs without the owner: %+v", a)
	}
	if is := r.setup(); is.State != serverapps.SetupWaits || is.Plan != c.Plan.Hash {
		t.Fatalf("%+v", is)
	}
	look := did[serverapps.ServerAppLook](t)(r.m.SetupLook(t.Context(), app))
	if look.File != "kept" || len(look.Beside) != 2 || look.Beside[0].Path != "a" || !look.Beside[0].Used {
		t.Fatalf("%+v", look.Beside)
	}

	before := did[serverapps.ServerAppOwnFiles](t)(r.m.OwnFiles(t.Context(), app, "")).Version
	sent := did[serverapps.ServerAppUpload](t)(r.m.Upload(t.Context(), app, []byte("logo"), agent))
	logo := serverapps.ServerAppFileChange{Do: serverapps.FilePut, Path: "logo", Upload: sent.ID}
	bad := strings.Replace(withFiles("2"), "    image:", "    privileged: true\n    image:", 1)
	if c = r.sets(app, bad, put("a", "three"), logo); c.Plan != nil || !spec.Blocked(c.Lines) {
		t.Fatalf("%+v", c)
	}
	now := did[serverapps.ServerAppOwnFiles](t)(r.m.OwnFiles(t.Context(), app, "")).Version
	if now != before || r.own("a") != "two" || r.names() != "a b" {
		t.Fatal("a draft nobody can run changed the files:", r.names())
	}
	if c = r.sets(app, "", logo); c.Plan == nil || r.own("logo") != "logo" {
		t.Fatalf("what was sent went with the refused draft: %+v", c)
	}

	f, base, err := r.m.SetupFiles(t.Context(), app)
	if err != nil {
		t.Fatal(err)
	}
	r.edit(owner, "", put("a", "of the owner"))
	if _, err := r.m.Edit(t.Context(), app, serverapps.ServerAppEdit{Base: base, Files: &f}, agent); !errors.Is(err, serverapps.ErrChanged) || r.own("a") != "of the owner" {
		t.Fatal("an agent took back what the owner wrote meanwhile", err)
	}

	did[serverapps.ServerAppDetail](t)(r.m.RefuseDraft(t.Context(), app, owner))
	if r.own("a") != "one" || r.names() != "a" {
		t.Fatal(r.own("a"), r.names())
	}
}

func TestARefusedPlanTakesTheFirstFilesAwayAgain(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	r.sets(app, withFiles("1"), put("a", "one"))
	did[serverapps.ServerAppDetail](t)(r.m.RefuseDraft(t.Context(), app, owner))
	if got := r.names(); got != "" {
		t.Fatal(got)
	}
}

func TestAFileBesideAnAppOfTheListKeepsWhatPopcanMended(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.shelf = shelftest.New(t)
	r.server()
	_, mend, _ := r.shelf.Listed("album")
	c := r.sets("album", "", put("album.conf", "a"))
	f, base, err := r.m.SetupFiles(t.Context(), "album")
	if err != nil || c.Plan == nil || base == "" || f.Compose != shelftest.Album || f.Override != mend || len(f.Own) != 1 {
		t.Fatalf("%+v %+v %v", c, f, err)
	}
}

func TestAnAgentReadsAFileWithoutThePasswordsOfTheApp(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	r.edit(owner, "", put("plain", "a"), put("told", "key = "+r.secret("KEY")), put("logo", "\x00\x01"))
	for name, hidden := range map[string]bool{"plain": false, "told": true} {
		x := did[serverapps.ServerAppText](t)(r.m.SetupText(t.Context(), app, name))
		if x.Hidden != hidden || strings.Contains(x.Text, r.secret("KEY")) {
			t.Errorf("%s: %+v", name, x)
		}
	}
	if _, err := r.m.SetupText(t.Context(), app, "logo"); !errors.Is(err, serverapps.ErrNoText) {
		t.Error(err)
	}
	if _, err := r.m.SetupText(t.Context(), app, "none"); !errors.Is(err, serverapps.ErrNotFound) {
		t.Error(err)
	}
}

func TestAnAppAnAgentSetUpGoesBackAndStillOpens(t *testing.T) {
	t.Parallel()
	r := atDoor(t, &door{})
	if got := r.tries(byRecipe); got.Code != serverapps.TriedWorked {
		t.Fatalf("%+v", got)
	}
	runs := func(c serverapps.ServerAppCheck) {
		t.Helper()
		if c.Plan == nil {
			t.Fatalf("%+v", c.Lines)
		}
		a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner))
		if j := r.ended(a.Job.ID); j.Status != serverapps.JobDone {
			t.Fatalf("%+v", j)
		}
		if e, err := r.opens(); err != nil || e.Store["token"] == "" {
			t.Fatalf("%+v %v", e, err)
		}
	}
	runs(r.sets(app, withFiles("1"), put("a", "one")))
	runs(r.sets(app, "", put("a", "two")))
	all := did[serverapps.ServerAppHistory](t)(r.m.History(t.Context(), app, "")).Versions
	i := slices.IndexFunc(all, func(v serverapps.ServerAppVersionOf) bool { return !v.Runs && v.Ran })
	if i < 0 {
		t.Fatalf("%+v", all)
	}
	runs(did[serverapps.ServerAppCheck](t)(r.m.PutBack(t.Context(), app, all[i].Version, owner)))
	if got, _ := r.box.Mounted(app, "a"); got != "one" {
		t.Fatalf("%q", got)
	}
	runs(did[serverapps.ServerAppCheck](t)(r.m.PutBack(t.Context(), app, all[len(all)-1].Version, owner)))
	if got := r.names(); got != "" {
		t.Fatal(got)
	}
}

func TestAnExportHasNothingOfTheSetup(t *testing.T) {
	t.Parallel()
	r := atDoor(t, &door{})
	if got := r.tries(byRecipe); got.Code != serverapps.TriedWorked {
		t.Fatalf("%+v", got)
	}
	c := &chats{state: serverapps.ChatState{State: serverapps.SetupNone}}
	r.chats = c
	r.server()
	r.serve()
	r.sets(app, withFiles("1"), put("a", "key: $KEY\n"))
	did[serverapps.ServerAppSetup](t)(r.m.EndSetup(t.Context(), app, r.begins().Chat, serverapps.ServerAppReport{Works: []string{"report-mark"}}, "guide-mark"))
	entry, err := r.opens()
	if err != nil {
		t.Fatal(err)
	}
	hidden := []string{"report-mark", "guide-mark", "/signup", "{login}", "{password}", r.secret("KEY"), entry.Store["token"]}
	for _, answers := range []bool{false, true} {
		packed := did[[]byte](t)(r.m.Export(t.Context(), app, "", answers))
		z := did[*zip.Reader](t)(zip.NewReader(bytes.NewReader(packed), int64(len(packed))))
		names := []string{}
		for _, e := range z.File {
			names = append(names, e.Name)
			f := did[io.ReadCloser](t)(e.Open())
			text := string(did[[]byte](t)(io.ReadAll(f)))
			_ = f.Close()
			for _, x := range hidden {
				if x == "" || strings.Contains(text, x) {
					t.Errorf("%s has %q", e.Name, x)
				}
			}
		}
		if !slices.Equal(names, []string{"compose.yaml", "files/a"}) {
			t.Error(names)
		}
	}
}
