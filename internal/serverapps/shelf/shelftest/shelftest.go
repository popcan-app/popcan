// Package shelftest has a public list and a pack with made-up apps.
package shelftest

import (
	"archive/zip"
	"bytes"
	"embed"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// Album is the file of the public list that has a mend.
const Album = "name: album\nservices:\n  album:\n    image: docker.io/example/album:1\n    network_mode: host\n"

//go:embed all:files
var files embed.FS

// New has the app album of the list with a mend, and lights, which is not offered.
func New(t testing.TB) *shelf.Shelf {
	t.Helper()
	s, err := shelf.Load(Files(t, map[string]string{"album": Album}))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Demo is the pack of the app demo.
func Demo(t testing.TB) []shelf.Packed {
	t.Helper()
	return packed(t, Files(t, nil))
}

// Signup is Demo when the app belongs to whoever signs up first, at POST /signup.
func Signup(t testing.TB) []shelf.Packed {
	t.Helper()
	from := Files(t, nil)
	change := func(at string, by func(string) string) {
		from[at] = &fstest.MapFile{Data: []byte(by(string(from[at].Data)))}
	}
	change("packs/demo/compose.yaml", func(text string) string {
		head, _, _ := strings.Cut(text, "  secrets:\n")
		return strings.Replace(head, "    environment:\n      ADMIN_USER: owner\n      ADMIN_PASSWORD: ${ADMIN_PASSWORD}\n", "", 1) + "  first: signup\n"
	})
	change("packs/demo/test.json", func(text string) string {
		return strings.Replace(text, "{", `{"first":[{"method":"POST","path":"/signup","form":{"user":"{login}","password":"{password}"},"status":201}],`, 1)
	})
	return packed(t, from)
}

func packed(t testing.TB, from fs.FS) []shelf.Packed {
	t.Helper()
	out, err := shelf.FromPacks(from)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Files is what New loads, with these files of the public list.
func Files(t testing.TB, listed map[string]string) fstest.MapFS {
	t.Helper()
	from, err := fs.Sub(files, "files")
	if err != nil {
		t.Fatal(err)
	}
	out := fstest.MapFS{}
	err = fs.WalkDir(from, ".", func(at string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(from, at)
		out[at] = &fstest.MapFile{Data: b}
		return err
	})
	b := bytes.Buffer{}
	z := zip.NewWriter(&b)
	for name, file := range listed {
		w, failed := z.Create(name)
		if failed == nil {
			_, failed = w.Write([]byte(file))
		}
		if failed != nil {
			t.Fatal(failed)
		}
	}
	if failed := z.Close(); failed != nil || err != nil {
		t.Fatal(failed, err)
	}
	out[shelf.ListedFile] = &fstest.MapFile{Data: b.Bytes()}
	return out
}

// Whole is the plan of an app of a pack with all of its parts on.
func Whole(a shelf.App) spec.Plan {
	f := compose.Files{Compose: []byte(a.Compose), Own: map[string]compose.Own{}}
	for name, b := range a.Files {
		f.Own[name] = packfile.OwnFile(b)
	}
	on := compose.Defaults(f.Compose)
	for id := range on {
		on[id] = true
	}
	f.Override, _ = compose.SetChoices(nil, on, nil)
	p, _ := compose.Read(f, compose.Vars{App: a.Name, PUID: "1000", PGID: "1000", TZ: "UTC"})
	return p
}
