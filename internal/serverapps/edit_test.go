package serverapps_test

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func withFiles(v string) string {
	return strings.Replace(version(v), "    environment:", "    volumes: [./files:/etc/notes]\n    environment:", 1)
}

func put(path, text string) serverapps.ServerAppFileChange {
	return serverapps.ServerAppFileChange{Do: serverapps.FilePut, Path: path, Text: &text}
}

func (r *rig) edit(by serverapps.By, compose string, changes ...serverapps.ServerAppFileChange) serverapps.ServerAppCheck {
	r.t.Helper()
	in := serverapps.ServerAppEdit{Changes: changes}
	if at, err := r.m.OwnFiles(r.t.Context(), app, ""); err == nil {
		in.Base = at.Version
	}
	if compose != "" {
		in.Files = &serverapps.ServerAppFiles{Compose: compose}
	}
	return did[serverapps.ServerAppCheck](r.t)(r.m.Edit(r.t.Context(), app, in, by))
}

func (r *rig) names() string {
	r.t.Helper()
	out := []string{}
	for _, f := range did[serverapps.ServerAppOwnFiles](r.t)(r.m.OwnFiles(r.t.Context(), app, "")).Files {
		if f.Run {
			f.Path += "*"
		}
		out = append(out, f.Path)
	}
	return strings.Join(out, " ")
}

func TestAChangeOfFilesIsOneVersionOrNone(t *testing.T) {
	t.Parallel()
	r := started(t)
	ctx := t.Context()
	yes, no := true, false
	c := r.edit(owner, withFiles("1"), put("conf/a.conf", "a"), put("run.sh", "#!/bin/sh\n"))
	if c.Plan == nil || r.names() != "conf/a.conf run.sh*" {
		t.Fatal(c.Lines, r.names())
	}
	r.edit(owner, "", put("run.sh", "echo\n"), serverapps.ServerAppFileChange{Do: serverapps.FileRename, Path: "conf", To: "etc"})
	if got := r.names(); got != "etc/a.conf run.sh*" {
		t.Fatal(got)
	}
	r.edit(owner, "", serverapps.ServerAppFileChange{Do: serverapps.FileMark, Path: "run.sh", Run: &no}, serverapps.ServerAppFileChange{Do: serverapps.FileMark, Path: "etc/a.conf", Run: &yes})
	if got := r.names(); got != "etc/a.conf* run.sh" {
		t.Fatal(got)
	}
	base := did[serverapps.ServerAppOwnFiles](t)(r.m.OwnFiles(ctx, app, "")).Version
	for _, x := range []struct {
		change serverapps.ServerAppFileChange
		want   error
	}{
		{put("../x", "x"), serverapps.ErrName},
		{put("etc/./x", "x"), serverapps.ErrName},
		{put("/etc/x", "x"), serverapps.ErrName},
		{put(".gitattributes", "x"), serverapps.ErrName},
		{put("etc", "x"), serverapps.ErrFileThere},
		{put("ETC/b", "x"), serverapps.ErrFileThere},
		{put("big", strings.Repeat("x", spec.MaxFile+1)), serverapps.ErrFilesFull},
		{serverapps.ServerAppFileChange{Do: serverapps.FilePut, Path: "none"}, serverapps.ErrInvalid},
		{serverapps.ServerAppFileChange{Do: serverapps.FilePut, Path: "none", Upload: "nothing"}, serverapps.ErrNotFound},
		{serverapps.ServerAppFileChange{Do: serverapps.FileRename, Path: "run.sh", To: "etc/a.conf"}, serverapps.ErrFileThere},
		{serverapps.ServerAppFileChange{Do: serverapps.FileRename, Path: "etc", To: "../etc"}, serverapps.ErrName},
		{serverapps.ServerAppFileChange{Do: serverapps.FileRemove, Path: "et"}, serverapps.ErrNotFound},
		{serverapps.ServerAppFileChange{Do: serverapps.FileMark, Path: "run.sh"}, serverapps.ErrInvalid},
		{serverapps.ServerAppFileChange{Do: "link", Path: "run.sh"}, serverapps.ErrInvalid},
	} {
		in := serverapps.ServerAppEdit{Base: base, Changes: []serverapps.ServerAppFileChange{put("fine", "x"), x.change}}
		if _, err := r.m.Edit(ctx, app, in, owner); !errors.Is(err, x.want) {
			t.Errorf("%+v: %v", x.change, err)
		}
		if _, err := r.m.CheckEdit(ctx, app, in, owner); !errors.Is(err, x.want) {
			t.Errorf("check of %+v: %v", x.change, err)
		}
	}
	if got := r.names(); got != "etc/a.conf* run.sh" {
		t.Fatal("half a change was kept:", got)
	}
	r.edit(owner, "", put("later", "x"))
	if _, err := r.m.Edit(ctx, app, serverapps.ServerAppEdit{Base: base, Changes: []serverapps.ServerAppFileChange{put("b", "x")}}, owner); !errors.Is(err, serverapps.ErrChanged) {
		t.Fatal(err)
	}
	if _, err := r.m.Edit(ctx, app, serverapps.ServerAppEdit{Files: &serverapps.ServerAppFiles{Compose: version("1")}}, owner); !errors.Is(err, serverapps.ErrChanged) {
		t.Fatal("a new app took the place of another", err)
	}
}

func TestAFileThatWasSentIsKeptWhenAChangeNamesIt(t *testing.T) {
	t.Parallel()
	r := started(t)
	ctx := t.Context()
	data := []byte{0, 1, 2}
	r.edit(owner, withFiles("1"), put("a", "a"))
	named := func(id string) serverapps.ServerAppFileChange {
		return serverapps.ServerAppFileChange{Do: serverapps.FilePut, Path: "logo.png", Upload: id}
	}
	base := did[serverapps.ServerAppOwnFiles](t)(r.m.OwnFiles(ctx, app, "")).Version
	u := did[serverapps.ServerAppUpload](t)(r.m.Upload(ctx, app, data, owner))
	if u.Text || u.Size != 3 {
		t.Fatalf("%+v", u)
	}
	if _, err := r.m.Edit(ctx, app, serverapps.ServerAppEdit{Base: base, Changes: []serverapps.ServerAppFileChange{named(u.ID)}}, agent); !errors.Is(err, serverapps.ErrNotFound) {
		t.Fatal("another took it", err)
	}
	r.edit(owner, "", named(u.ID))
	if got := did[[]byte](t)(r.m.OwnFile(ctx, app, "", "logo.png")); !bytes.Equal(got, data) {
		t.Fatal(got)
	}
	u = did[serverapps.ServerAppUpload](t)(r.m.Upload(ctx, app, data, owner))
	r.advance(25 * time.Hour)
	base = did[serverapps.ServerAppOwnFiles](t)(r.m.OwnFiles(ctx, app, "")).Version
	if _, err := r.m.Edit(ctx, app, serverapps.ServerAppEdit{Base: base, Changes: []serverapps.ServerAppFileChange{named(u.ID)}}, owner); !errors.Is(err, serverapps.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := r.m.Upload(ctx, app, make([]byte, spec.MaxFile+1), owner); !errors.Is(err, serverapps.ErrFilesFull) {
		t.Fatal(err)
	}
}

func TestAPasswordInAFileIsSaidAndStopsNothing(t *testing.T) {
	t.Parallel()
	r := started(t)
	c := r.edit(owner, withFiles("1"), put("a", "x: 1\ndb_password = \"q7Rt9ZpLm2Xv8KwB4nYc\"\n"))
	i := slices.IndexFunc(c.Lines, func(l spec.Line) bool { return l.Code == spec.LooksSecret })
	if c.Plan == nil || i < 0 || c.Lines[i].File != "files/a" || c.Lines[i].Line != 2 || c.Lines[i].Answer != spec.Said {
		t.Fatalf("%+v", c.Lines)
	}
}

func TestAnEnvFileWithAPasswordIsSaidOnce(t *testing.T) {
	t.Parallel()
	r := started(t)
	compose := strings.Replace(withFiles("1"), "    image:", "    env_file: ./files/app.env\n    image:", 1)
	c := r.edit(owner, compose, put("app.env", "LEVEL=1\nDB_PASSWORD=\"q7Rt9ZpLm2Xv8KwB4nYc\"\n"))
	said := slices.DeleteFunc(slices.Clone(c.Lines), func(l spec.Line) bool { return l.Code != spec.LooksSecret })
	if c.Plan == nil || len(said) != 1 || said[0].File != "files/app.env" || said[0].Line != 2 {
		t.Fatalf("%+v", c.Lines)
	}
	if f := did[serverapps.ServerAppOwnFiles](t)(r.m.OwnFiles(t.Context(), app, "")).Files; !slices.ContainsFunc(f, func(f serverapps.ServerAppOwnFile) bool { return f.Path == "app.env" && f.Used }) {
		t.Errorf("%+v", f)
	}
}

func TestAnAgentBringsNeitherHiddenCharactersNorTooMuch(t *testing.T) {
	t.Parallel()
	r := started(t)
	hidden := func(c serverapps.ServerAppCheck) spec.Answer {
		i := slices.IndexFunc(c.Lines, func(l spec.Line) bool { return l.Code == spec.HiddenCharacter && l.File == "files/a" && l.Line == 2 })
		if i < 0 {
			return ""
		}
		return c.Lines[i].Answer
	}
	bad := put("a", "one\nt\u202ewo")
	if c := r.edit(owner, withFiles("1"), bad); c.Plan == nil || hidden(c) != spec.Said {
		t.Fatalf("%+v", c.Lines)
	}
	if c := r.edit(agent, "", put("b", "b")); c.Plan == nil || hidden(c) != "" {
		t.Fatalf("what the owner keeps stops an agent: %+v", c.Lines)
	}
	r.edit(owner, "", serverapps.ServerAppFileChange{Do: serverapps.FileRemove, Path: "a"})
	if c := r.edit(agent, "", bad); c.Plan != nil || hidden(c) != spec.Refused || r.names() != "b" {
		t.Fatalf("%+v %s", c.Lines, r.names())
	}
	var err error
	for i := range 12 {
		var at serverapps.ServerAppOwnFiles
		if at, err = r.m.OwnFiles(t.Context(), app, ""); err != nil {
			t.Fatal(err)
		}
		text := string(rune('a'+i)) + strings.Repeat("x", spec.MaxFile-1)
		if _, err = r.m.Edit(t.Context(), app, serverapps.ServerAppEdit{Base: at.Version, Changes: []serverapps.ServerAppFileChange{put("b", text)}}, agent); err != nil {
			break
		}
	}
	if !errors.Is(err, serverapps.ErrOften) {
		t.Fatal(err)
	}
	r.edit(owner, "", put("b", strings.Repeat("y", spec.MaxFile)))
}

func TestFilesComeToTheMachineAndGoBack(t *testing.T) {
	t.Parallel()
	r := started(t)
	sick := false
	run1 := func(compose string, changes ...serverapps.ServerAppFileChange) serverapps.ServerJob {
		c := r.edit(owner, compose, changes...)
		if c.Plan == nil {
			t.Fatalf("%+v", c.Lines)
		}
		if sick {
			r.box.ill(c.Plan.Hash, run.ServiceState{State: run.Failing})
		}
		a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner))
		return r.ended(a.Job.ID)
	}
	mounted := func(want string) {
		t.Helper()
		if got, _ := r.box.Mounted(app, "a"); got != want {
			t.Fatalf("%q", got)
		}
	}
	if j := run1(withFiles("1"), put("a", "one")); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	mounted("one")
	first := did[serverapps.ServerAppHistory](t)(r.m.History(t.Context(), app, "")).Versions[0]
	if !first.Runs || !first.Ran || !first.Newest {
		t.Fatalf("%+v", first)
	}
	if j := run1("", put("a", "two")); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	mounted("two")
	sick = true
	if j := run1("", put("a", "three")); j.Status == serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	c := did[serverapps.ServerAppCheck](t)(r.m.PutBack(t.Context(), app, first.Version, owner))
	mounted("two")
	if got := string(did[[]byte](t)(r.m.OwnFile(t.Context(), app, "", "a"))); got != "one" {
		t.Fatal(got)
	}
	a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner))
	if j := r.ended(a.Job.ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	mounted("one")
}
