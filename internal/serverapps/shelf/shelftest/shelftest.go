// Package shelftest has a shelf with made-up apps.
package shelftest

import (
	"embed"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

// Album is the file of the public list that has a mend.
const Album = "name: album\nservices:\n  album:\n    image: docker.io/example/album:1\n    network_mode: host\n"

//go:embed all:files
var files embed.FS

// New has the checked app demo, the app album of the list with a mend, and lights, which is not offered.
func New(t testing.TB) *shelf.Shelf {
	t.Helper()
	from, err := fs.Sub(files, "files")
	if err != nil {
		t.Fatal(err)
	}
	s, err := shelf.Load(from)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Signup is New with a demo that belongs to whoever signs up first, at POST /signup.
func Signup(t testing.TB) *shelf.Shelf {
	t.Helper()
	from := fstest.MapFS{}
	err := fs.WalkDir(files, "files", func(at string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := files.ReadFile(at)
		text := string(b)
		switch at {
		case "files/apps/demo/compose.yaml":
			head, _, _ := strings.Cut(text, "  secrets:\n")
			text = strings.Replace(head, "    environment:\n      ADMIN_USER: owner\n      ADMIN_PASSWORD: ${ADMIN_PASSWORD}\n", "", 1) + "  first: signup\n"
		case "files/apps/demo/test.json":
			text = strings.Replace(text, "{", `{"first":[{"method":"POST","path":"/signup","form":{"user":"{login}","password":"{password}"},"status":201}],`, 1)
		}
		from[strings.TrimPrefix(at, "files/")] = &fstest.MapFile{Data: []byte(text)}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	s, err := shelf.Load(from)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
