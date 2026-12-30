package skills_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/skills"
)

func ownNames(l []skills.ServerOwn) string {
	out := []string{}
	for _, f := range l {
		out = append(out, f.Name)
	}
	return strings.Join(out, " ")
}

func TestOwnFilesOfAServerAppBelongToItsVersion(t *testing.T) {
	t.Parallel()
	e, _ := withServer(t)
	ctx, files := t.Context(), map[string]string{"compose.yaml": notesText}
	first, err := e.svc.PutServerFiles(ctx, "notes", files, map[string]skills.ServerOwnPut{
		"nginx.conf": {Data: "listen 80;\n"}, "bin/run.sh": {Data: "#!/bin/sh\n", Run: true}, "logo.png": {Data: "\x89PNG\x00\xff"},
	}, "Owner")
	if err != nil {
		t.Fatal(err)
	}
	was, err := e.svc.ServerOwn("notes", first)
	if err != nil || ownNames(was) != "bin/run.sh logo.png nginx.conf" {
		t.Fatal(was, err)
	}
	if !was[0].Run || was[2].Run || !was[1].Binary || was[1].Text != "" || was[2].Text != "listen 80;\n" || was[2].Size != 11 || len(was[2].Sum) != 64 {
		t.Fatalf("%+v", was)
	}
	if same, err := e.svc.PutServerFiles(ctx, "notes", files, nil, "Owner"); err != nil || same != first {
		t.Fatal("nil did not keep them", same, err)
	}
	second, err := e.svc.PutServerFiles(ctx, "notes", files, map[string]skills.ServerOwnPut{"run.sh": {Blob: was[0].Blob}}, "Owner")
	if err != nil || second == first {
		t.Fatal(second, err)
	}
	now, err := e.svc.ServerOwn("notes", "")
	if err != nil || ownNames(now) != "run.sh" || now[0].Run || now[0].Sum != was[0].Sum {
		t.Fatal(now, err)
	}
	if old, err := e.svc.ServerOwn("notes", first); err != nil || len(old) != 3 {
		t.Fatal(old, err)
	}
	if data, err := e.svc.ServerOwnData(was[1]); err != nil || data != "\x89PNG\x00\xff" {
		t.Fatalf("%q %v", data, err)
	}
	if got, err := e.svc.ServerFiles("notes", first); err != nil || len(got) != 1 {
		t.Fatal("own files among the plan files", got, err)
	}
}

func TestOwnFilesThatCannotBeKept(t *testing.T) {
	t.Parallel()
	e, _ := withServer(t)
	one := func(name, data string) map[string]skills.ServerOwnPut {
		return map[string]skills.ServerOwnPut{name: {Data: data}}
	}
	many := map[string]skills.ServerOwnPut{}
	for i := range spec.MaxFiles + 1 {
		many[strings.Repeat("a", 1+i%50)+"/"+strings.Repeat("b", 1+i/50)] = skills.ServerOwnPut{Data: "x"}
	}
	big := map[string]skills.ServerOwnPut{}
	for _, n := range []string{"a", "b", "c", "d", "e", "f"} {
		big[n] = skills.ServerOwnPut{Data: strings.Repeat(n, spec.MaxFile)}
	}
	for name, x := range map[string]struct {
		own  map[string]skills.ServerOwnPut
		want error
	}{
		"up":          {one("../compose.yaml", "x"), skills.ErrInvalid},
		"git":         {one(".git/config", "x"), skills.ErrInvalid},
		"directions":  {one("AGENTS.md", "x"), skills.ErrInvalid},
		"not ASCII":   {one("caf\u00e9.conf", "x"), skills.ErrInvalid},
		"case":        {map[string]skills.ServerOwnPut{"A": {Data: "x"}, "a": {Data: "y"}}, skills.ErrInvalid},
		"folder":      {map[string]skills.ServerOwnPut{"a": {Data: "x"}, "a/b": {Data: "y"}}, skills.ErrInvalid},
		"no such one": {map[string]skills.ServerOwnPut{"a": {Blob: strings.Repeat("a", 40)}}, nil},
		"one too big": {one("a", strings.Repeat("x", spec.MaxFile+1)), skills.ErrServerFull},
		"too many":    {many, skills.ErrServerFull},
		"all too big": {big, skills.ErrServerFull},
	} {
		_, err := e.svc.PutServerFiles(t.Context(), "notes", map[string]string{"compose.yaml": notesText}, x.own, "Owner")
		if err == nil || x.want != nil && !errors.Is(err, x.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if own, err := e.svc.ServerOwn("notes", ""); !errors.Is(err, skills.ErrNotFound) {
		t.Fatal("something was kept", own, err)
	}
}

func TestAnAgentEditsOwnFilesInItsDraft(t *testing.T) {
	t.Parallel()
	e, _ := withServer(t)
	if _, err := e.svc.PutServerFiles(t.Context(), "notes", map[string]string{"compose.yaml": notesText}, map[string]skills.ServerOwnPut{
		"run.sh": {Data: "#!/bin/sh\n", Run: true}, "logo.png": {Data: "\x00\xff"},
	}, "Owner"); err != nil {
		t.Fatal(err)
	}
	draftFiles(t, e, agent, map[string]string{"server/notes/files/run.sh": "#!/bin/sh\necho 1\n", "server/notes/files/new.sh": "#!/bin/sh\n", "server/notes/files/a.conf": "a\n"})
	own, err := e.svc.DraftServerOwn(agent, "notes")
	if err != nil || ownNames(own) != "a.conf logo.png new.sh run.sh" {
		t.Fatal(own, err)
	}
	if own[0].Run || !own[2].Run || !own[3].Run {
		t.Fatalf("%+v", own)
	}
	if main, err := e.svc.ServerOwn("notes", ""); err != nil || ownNames(main) != "logo.png run.sh" {
		t.Fatal("a draft reached main", main, err)
	}
	if _, err := e.svc.WorkspaceRead(t.Context(), agent, "server/notes/files/logo.png", false); !errors.Is(err, skills.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestAPushBringsOwnFiles(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	a := &serverApps{}
	a.on.Store(true)
	e.svc.SetServerApps(a)
	c := gitServer(t, e)
	c.write(notesCompose, notesText)
	c.write("server/notes/files/logo.png", "\x89PNG\x00\xff")
	c.write("server/notes/files/bin/run", "#!/bin/sh\n")
	c.write("server/notes/files/words.txt", strings.Repeat("a line\n", 100000))
	if err := os.Chmod(filepath.Join(c.dir, "server/notes/files/bin/run"), 0o755); err != nil { //nolint:gosec // a script has to be one
		t.Fatal(err)
	}
	c.commit("Files")
	c.must("push", "-q", "origin", "HEAD:main")
	own, err := e.svc.ServerOwn("notes", "")
	if err != nil || ownNames(own) != "bin/run logo.png words.txt" || !own[0].Run || own[1].Run || !own[1].Binary {
		t.Fatalf("%v %v", ownNames(own), err)
	}

	c.write("server/notes/files/words.txt", "other\n")
	c.commit("One file")
	c.must("push", "-q", "origin", "HEAD:main")
	if !slices.Equal(a.landed, []string{"notes", "notes"}) {
		t.Fatal("a push of a file alone makes no draft", a.landed)
	}
	if all, _, err := e.svc.ServerHistory("notes", "", 10); err != nil || len(all) != 2 || !slices.Equal(all[0].Files, []string{"files/words.txt"}) {
		t.Fatal(all, err)
	}

	c.write("server/notes/files/big.bin", strings.Repeat("x", spec.MaxFile+1))
	c.commit("Big")
	c.refused("server/notes/files/big.bin", "a file may have 2048")
	c.write("server/notes/files/caf\u00e9.conf", "x")
	c.commit("Name")
	c.refused("server/notes/files/caf")
	if err := os.Symlink("/etc/passwd", filepath.Join(c.dir, "server/notes/files/link")); err != nil {
		t.Fatal(err)
	}
	c.commit("Link")
	c.refused("server/notes/files/link", "is a link")
}
