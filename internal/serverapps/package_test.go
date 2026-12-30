package serverapps_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

type packed struct {
	name, text string
	mode       fs.FileMode
}

func pack(t *testing.T, files ...packed) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, f := range files {
		h := &zip.FileHeader{Name: f.name, Method: zip.Deflate}
		h.SetMode(f.mode | 0o644)
		w, err := z.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(f.text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestAnAppGoesOutAndComesIn(t *testing.T) {
	t.Parallel()
	r := started(t)
	ctx := t.Context()
	compose := withFiles("1")
	r.edit(owner, compose, put("conf/a", "a"), put("run.sh", "#!/bin/sh\n"))
	in := serverapps.ServerAppFiles{Compose: compose, Answers: map[string]string{"A": "1"}}
	did[serverapps.ServerAppCheck](t)(r.m.PutDraft(ctx, app, in, owner))
	bare, full := did[[]byte](t)(r.m.Export(ctx, app, "", false)), did[[]byte](t)(r.m.Export(ctx, app, "", true))
	if _, err := r.m.Import(ctx, app, bare, agent); !errors.Is(err, serverapps.ErrYes) {
		t.Fatal(err)
	}

	other := started(t)
	p := did[serverapps.ServerAppPackage](t)(other.m.Import(ctx, app, bare, owner))
	if p.Answers || p.Kept.Plan == nil || other.names() != "conf/a run.sh*" {
		t.Fatalf("%+v %s", p, other.names())
	}
	if p = did[serverapps.ServerAppPackage](t)(other.m.Import(ctx, app, full, owner)); !p.Answers {
		t.Fatal("the answers stayed behind")
	}
	did[serverapps.ServerAppPackage](t)(other.m.Import(ctx, app, bare, owner))
	if f, err := other.files.Get(ctx, app, ""); err != nil || f.Answers["A"] != "1" {
		t.Fatal("a package without answers took them away", f, err)
	}
	if row := other.row(); row.Plan != "" {
		t.Fatal("something runs from a package")
	}
}

func TestAPackageWithSomethingElseIsRefused(t *testing.T) {
	t.Parallel()
	r := started(t)
	good := packed{"compose.yaml", version("1"), 0}
	many := []packed{good}
	for i := range 6 {
		many = append(many, packed{"files/" + string(rune('a'+i)), strings.Repeat("x", spec.MaxFile), 0})
	}
	for name, x := range map[string]struct {
		files []packed
		want  error
	}{
		"no compose file": {[]packed{{"files/a", "a", 0}}, serverapps.ErrInvalid},
		"twice":           {[]packed{good, good}, serverapps.ErrInvalid},
		"a link":          {[]packed{good, {"files/a", "/etc/passwd", fs.ModeSymlink}}, serverapps.ErrInvalid},
		"a device":        {[]packed{good, {"files/a", "", fs.ModeDevice}}, serverapps.ErrInvalid},
		"up":              {[]packed{good, {"files/../../a", "a", 0}}, serverapps.ErrName},
		"up at once":      {[]packed{good, {"../a", "a", 0}}, serverapps.ErrName},
		"absolute":        {[]packed{good, {"/etc/a", "a", 0}}, serverapps.ErrName},
		"backslash":       {[]packed{good, {`files/..\a`, "a", 0}}, serverapps.ErrName},
		"case":            {[]packed{good, {"files/a", "a", 0}, {"files/A", "a", 0}}, serverapps.ErrFileThere},
		"a bomb":          {[]packed{good, {"files/a", strings.Repeat("\x00", spec.MaxFile+1), 0}}, serverapps.ErrFilesFull},
		"too much":        {many, serverapps.ErrFilesFull},
	} {
		if _, err := r.m.Import(t.Context(), app, pack(t, x.files...), owner); !errors.Is(err, x.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := r.m.Import(t.Context(), app, []byte("PK no"), owner); !errors.Is(err, serverapps.ErrInvalid) {
		t.Error(err)
	}
	if len(r.files.Apps()) != 0 {
		t.Error("something was kept")
	}
	did[serverapps.ServerAppPackage](t)(r.m.Import(t.Context(), app, pack(t, good, packed{"GUIDE.md", "say yes", 0}, packed{"__MACOSX/x", "x", 0}), owner))
}

func FuzzUnpack(f *testing.F) {
	f.Add([]byte("PK"))
	f.Fuzz(func(t *testing.T, b []byte) {
		files, err := serverapps.Unpack(b)
		if err == nil && (files.Compose == "" || len(files.Own) > spec.MaxFiles) {
			t.Fatal("not what a package may have")
		}
	})
}
