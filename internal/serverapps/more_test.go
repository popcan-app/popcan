package serverapps_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/shelf/shelftest"
)

func TestAnAppNobodyTestedIsOfferedAsSuch(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.shelf, r.pictures = shelftest.New(t), fstest.MapFS{"pictures/album-1.webp": {Data: []byte("picture")}}
	r.server()
	r.serve()
	ctx := t.Context()
	more := did[serverapps.ServerShelfMore](t)(r.m.More(ctx))
	if len(more.Apps) != 1 || len(more.Categories) != 1 || more.Source.Name == "" {
		t.Fatalf("%+v", more)
	}
	a := more.Apps[0]
	if a.App != "album" || a.Checked || a.Category != "media" || a.Text == "" || a.Lost == "" || a.Installed || a.Page || !slices.Equal(a.Replaces, []string{"Google Photos"}) || a.IconPath != "/api/v1/server-shelf/icons/album" || len(a.Pictures) != 1 || a.Pictures[0].Path != "/api/v1/server-shelf/pictures/album/1" {
		t.Errorf("%+v", a)
	}
	checked := did[serverapps.ServerShelf](t)(r.m.Shelf(ctx)).Apps
	if len(checked) != 1 || !checked[0].Checked || checked[0].Category != "media" {
		t.Errorf("%+v", checked)
	}
	one := did[serverapps.ServerAppMoreOffered](t)(r.m.MoreOffered(ctx, "album"))
	if one.Files.Compose != shelftest.Album || one.Files.Override == "" || !strings.HasSuffix(one.File, "/Apps/Album/docker-compose.yml") {
		t.Errorf("%+v", one)
	}
	for _, app := range []string{"demo", "lights", "nobody"} {
		if _, err := r.m.MoreOffered(ctx, app); !errors.Is(err, serverapps.ErrNotFound) {
			t.Error(app, err)
		}
	}
	if c := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(ctx, "album", one.Files, owner)); c.Plan == nil || c.Checked != "" {
		t.Errorf("%+v", c)
	}
	if a := did[serverapps.ServerShelfMore](t)(r.m.More(ctx)).Apps[0]; a.Installed {
		t.Error("a draft counts as installed")
	}
}

func TestThePicturesOfTheShopComeFromThisServer(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.shelf, r.pictures = shelftest.New(t), fstest.MapFS{"pictures/album-1.webp": {Data: []byte("picture")}}
	r.server()
	if b := did[[]byte](t)(r.m.Icon("album")); len(b) == 0 {
		t.Error("no icon")
	}
	if b := did[[]byte](t)(r.m.Picture("album", 1)); string(b) != "picture" {
		t.Errorf("%q", b)
	}
	for _, x := range []struct {
		app string
		n   int
	}{{"album", 0}, {"album", 2}, {"demo", 1}, {"../album", 1}} {
		if _, err := r.m.Picture(x.app, x.n); !errors.Is(err, serverapps.ErrNotFound) {
			t.Error(x, err)
		}
	}
	r.pictures = nil
	r.server()
	if a := did[serverapps.ServerShelfMore](t)(r.m.More(t.Context())).Apps[0]; len(a.Pictures) != 0 || a.IconPath == "" {
		t.Errorf("%+v", a)
	}
}

func TestTheRealListIsOffered(t *testing.T) {
	t.Parallel()
	s, err := shelf.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	r := newRig(t)
	r.shelf = s
	r.server()
	more := did[serverapps.ServerShelfMore](t)(r.m.More(t.Context()))
	if len(more.Apps) != len(s.Offered()) {
		t.Errorf("%d of %d apps", len(more.Apps), len(s.Offered()))
	}
	both, pages := 0, 0
	for _, a := range more.Apps {
		if len(a.Processors) == 2 {
			both++
		}
		if a.Page {
			pages++
		}
		if a.Secure || a.IconPath == "" {
			t.Errorf("%+v", a)
		}
	}
	t.Logf("%d apps, %d for both processors, %d with a page", len(more.Apps), both, pages)
}
