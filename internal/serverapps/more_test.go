package serverapps_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/shelf/shelftest"
)

func TestAnAppNobodyTestedIsOfferedAsSuch(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.shelf, r.packs = shelftest.New(t), shelftest.Demo(t)
	r.server()
	r.serve()
	ctx := t.Context()
	more := did[serverapps.ServerShelfMore](t)(r.m.More(ctx))
	if len(more.Apps) != 1 || len(more.Categories) != 1 || more.Source.Name == "" {
		t.Fatalf("%+v", more)
	}
	a := more.Apps[0]
	if a.App != "album" || a.Checked || a.Category != "media" || a.Text == "" || a.Lost == "" || a.Installed || a.Page || !slices.Equal(a.Replaces, []string{"Google Photos"}) || a.IconPath != "/api/v1/server-shelf/icons/album" || len(a.Pictures) != 0 {
		t.Errorf("%+v", a)
	}
	front := did[serverapps.ServerShelf](t)(r.m.Shelf(ctx))
	if front.Featured != "demo" || !slices.Equal(front.Start, []string{"demo"}) || front.Room != more.Room {
		t.Errorf("%+v", front)
	}
	checked := front.Apps
	if len(checked) != 1 || !checked[0].Checked || checked[0].Category != "media" || len(checked[0].Pictures) != 1 || checked[0].Pictures[0] != (serverapps.ServerAppPicture{Path: "/api/v1/server-shelf/pictures/demo/1", Width: 300, Height: 200}) {
		t.Errorf("%+v", checked)
	}
	one := did[serverapps.ServerAppMoreOffered](t)(r.m.MoreOffered(ctx, "album"))
	if one.Files.Compose != shelftest.Album || one.Files.Override == "" || !strings.HasSuffix(one.File, "/Apps/Album/docker-compose.yml") {
		t.Errorf("%+v", one)
	}
	if len(one.Pictures) != 2 || one.About.Maker != "Example" || one.About.Packager != "Somebody" || one.About.Docs == "" || one.About.Licence != "MIT" || one.About.LicenceRead == "" {
		t.Errorf("%+v %+v", one.Pictures, one.About)
	}
	if demo := did[serverapps.ServerAppOffered](t)(r.m.Offered(ctx, "demo")); len(demo.Pictures) != 2 || demo.About.Maker != "Demo makers" {
		t.Errorf("%+v", demo)
	}
	if len(r.fetched) != 0 {
		t.Errorf("a list fetched %q", r.fetched)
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
	r.shelf, r.packs = shelftest.New(t), shelftest.Demo(t)
	r.server()
	if b := did[[]byte](t)(r.m.Icon(t.Context(), "album")); len(b) == 0 {
		t.Error("no icon")
	}
	b, kind, err := r.m.Picture(t.Context(), "album", 1)
	if err != nil || len(b) == 0 || kind != "image/jpeg" || !slices.Equal(r.fetched, []string{"https://raw.githubusercontent.com/example/list/0000000000000000000000000000000000000000/Apps/Album/screenshot%201.png"}) {
		t.Error(kind, err, r.fetched)
	}
	if _, _, err := r.m.Picture(t.Context(), "demo", 2); !errors.Is(err, serverapps.ErrNotFound) || len(r.fetched) != 2 {
		t.Error(err, r.fetched)
	}
	for _, x := range []struct {
		app string
		n   int
	}{{"demo", 0}, {"demo", 3}, {"lights", 1}, {"../demo", 1}} {
		if _, _, err := r.m.Picture(t.Context(), x.app, x.n); !errors.Is(err, serverapps.ErrNotFound) || len(r.fetched) != 2 {
			t.Error(x, err)
		}
	}
}

func TestNothingComesFromTheShopBeforeItsNoticeIsAccepted(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.shelf, r.packs, r.notice = shelftest.New(t), shelftest.Demo(t), new(int)
	r.server()
	r.serve()
	ctx := t.Context()
	if n := r.m.ShopNotice(ctx); n.Agreed || n.Version != serverapps.ShopNoticeVersion || n.Source.Page == "" {
		t.Errorf("%+v", n)
	}
	one := did[serverapps.ServerAppMoreOffered](t)(r.m.MoreOffered(ctx, "album"))
	demo := did[serverapps.ServerAppOffered](t)(r.m.Offered(ctx, "demo"))
	if len(one.Pictures)+len(demo.Pictures)+len(did[serverapps.ServerShelf](t)(r.m.Shelf(ctx)).Apps[0].Pictures) != 0 {
		t.Errorf("%+v %+v", one, demo)
	}
	refused := func(when string) {
		t.Helper()
		_, _, pic := r.m.Picture(ctx, "album", 1)
		_, check := r.m.Check(ctx, "album", one.Files, owner)
		_, draft := r.m.PutDraft(ctx, "album", one.Files, owner)
		_, ours := r.m.PutDraft(ctx, "demo", demo.Files, owner)
		for _, err := range []error{pic, check, draft, ours} {
			if !errors.Is(err, serverapps.ErrShopNotice) {
				t.Error(when, err)
			}
		}
	}
	refused("before")
	if _, err := r.m.AgreeShopNotice(ctx, serverapps.ShopNoticeVersion+1); !errors.Is(err, serverapps.ErrChanged) {
		t.Error(err)
	}
	refused("after a yes to other words")
	if len(r.fetched) != 0 {
		t.Errorf("fetched %q", r.fetched)
	}
	if _, err := r.m.PutDraft(ctx, "own", serverapps.ServerAppFiles{Compose: version("1")}, owner); err != nil {
		t.Error("a file of the owner's own needs no shop", err)
	}
	if n := did[serverapps.ServerShelfNotice](t)(r.m.AgreeShopNotice(ctx, serverapps.ShopNoticeVersion)); !n.Agreed {
		t.Errorf("%+v", n)
	}
	if _, err := r.m.PutDraft(ctx, "album", one.Files, owner); err != nil {
		t.Error(err)
	}
	if _, _, err := r.m.Picture(ctx, "album", 1); err != nil {
		t.Error(err)
	}
}

func TestTheRealListIsOffered(t *testing.T) {
	t.Parallel()
	s, err := shelf.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	r := newRig(t)
	r.shelf, r.packs = s, realPacks(t)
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
