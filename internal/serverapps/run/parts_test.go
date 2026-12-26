package run

import (
	"reflect"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestTheFoldersOfAMove(t *testing.T) {
	t.Parallel()
	own := func(n string) spec.Mount { return spec.Mount{Kind: spec.FromOwn, Name: n, Target: "/" + n} }
	shared := func(n string) spec.Mount { return spec.Mount{Kind: spec.FromShared, Name: n, Target: "/s"} }
	p := spec.Plan{
		App: "notes",
		Services: []spec.Service{
			{Name: "db", Image: spec.Image{Source: "docker.io/library/postgres"}, Mounts: []spec.Mount{own("pg"), shared("Media/db")}},
			{Name: "web", Image: spec.Image{Source: "example.org/notes"}, Mounts: []spec.Mount{own("files"), shared("Media")}},
			{Name: "own", Image: spec.Image{Source: "example.org/books"}, Mounts: []spec.Mount{own("books")}},
		},
		Folders: []spec.Folder{{Kind: spec.Shared, Name: "Media/db"}, {Kind: spec.Own, Name: "pg"}, {Kind: spec.Own, Name: "files"}, {Kind: spec.Own, Name: "books"}, {Kind: spec.Shared, Name: "Media"}, {Kind: spec.Shared, Name: "Music"}},
	}
	p.Copies.Databases = []spec.Database{{Service: "own"}}
	want := []Part{
		{Deep: []string{"pg", "books"}, Made: 4},
		{Shared: true, Path: "Media", Deep: []string{"db"}, Made: 2},
		{Shared: true, Path: "Music", Deep: []string{}, Made: 1},
	}
	if got := Parts(p); !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	if got := Parts(spec.Plan{App: "notes"}); len(got) != 0 {
		t.Fatalf("an app without a folder: %+v", got)
	}
}
