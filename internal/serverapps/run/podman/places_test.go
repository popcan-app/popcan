package podman

import (
	"reflect"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/folders"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestFoldersAnAppWantsAreMadeAfterThoseItMounts(t *testing.T) {
	t.Parallel()
	p := spec.Plan{
		App:      "films",
		Services: []spec.Service{{Name: "web", Mounts: []spec.Mount{{Kind: spec.FromShared, Name: "Media", Target: "/media"}}}},
		Folders:  []spec.Folder{{Kind: spec.Own, Name: "config", From: "web"}, {Kind: spec.Shared, Name: "Media", From: "web"}},
		Wanted:   []string{"Media/Films", "Media/Downloads/complete/films"},
	}
	job, err := places(p, make([]imageConfig, 1))
	if err != nil {
		t.Fatal(err)
	}
	want := []folders.Folder{
		{Path: "films/config"},
		{Shared: true, Path: "Media"},
		{Shared: true, Path: "Media/Films"},
		{Shared: true, Path: "Media/Downloads/complete/films"},
	}
	if !reflect.DeepEqual(job.Make, want) || len(job.Share) != 1 || job.Share[0].Path != "Media" || !job.Share[0].Write {
		t.Errorf("%+v", job)
	}
}
