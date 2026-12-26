// Package shelftest has a shelf with made-up apps.
package shelftest

import (
	"embed"
	"io/fs"
	"testing"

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
