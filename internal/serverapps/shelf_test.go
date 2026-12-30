package serverapps_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/shelf/shelftest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

func (f *fakeService) Shelf(context.Context) (serverapps.ServerShelf, error) {
	return serverapps.ServerShelf{Apps: []serverapps.ServerAppOffer{}}, nil
}

func (f *fakeService) Offered(context.Context, string) (serverapps.ServerAppOffered, error) {
	return serverapps.ServerAppOffered{}, serverapps.ErrNotFound
}

func (f *fakeService) More(context.Context) (serverapps.ServerShelfMore, error) {
	return serverapps.ServerShelfMore{Apps: []serverapps.ServerAppMore{}, Categories: []serverapps.ServerShelfCategory{}}, nil
}

func (f *fakeService) MoreOffered(context.Context, string) (serverapps.ServerAppMoreOffered, error) {
	return serverapps.ServerAppMoreOffered{}, serverapps.ErrNotFound
}

func (f *fakeService) SignIn(context.Context, string, string) (serverapps.ServerAppSignIn, error) {
	return serverapps.ServerAppSignIn{Known: true, Login: "the-owner"}, nil
}

func (f *fakeService) ChangeSignIn(_ context.Context, _, _ string, in serverapps.ServerAppSignInChange) (serverapps.ServerAppSignIn, error) {
	return serverapps.ServerAppSignIn{Known: true, Login: "the-owner", Always: in.Always != nil && *in.Always}, nil
}

func (f *fakeService) Icon(_ context.Context, app string) ([]byte, error) {
	if app != "album" {
		return nil, serverapps.ErrNotFound
	}
	return []byte("an-icon"), nil
}

func (f *fakeService) Picture(_ context.Context, app string, n int) ([]byte, string, error) {
	switch {
	case app != "album" || n == 2:
		return nil, "", serverapps.ErrNotFound
	case n == 3:
		return nil, "", serverapps.ErrShopNotice
	}
	return []byte("a-picture"), "image/jpeg", nil
}

func (f *fakeService) ShopNotice(context.Context) serverapps.ServerShelfNotice {
	return serverapps.ServerShelfNotice{Version: 7}
}

func (f *fakeService) AgreeShopNotice(_ context.Context, version int) (serverapps.ServerShelfNotice, error) {
	return serverapps.ServerShelfNotice{Version: version, Agreed: true}, nil
}

func (f *fakeService) SeeCard(context.Context, string) (serverapps.ServerAppDetail, error) {
	return serverapps.ServerAppDetail{First: true, Card: &serverapps.ServerAppCard{Kind: serverapps.CardPassword, Login: "the-owner"}}, nil
}

func (f *fakeService) Get(ctx context.Context, app string) (serverapps.ServerAppDetail, error) {
	return f.SeeCard(ctx, app)
}

func (f *fakeService) Check(context.Context, string, serverapps.ServerAppFiles, serverapps.By) (serverapps.ServerAppCheck, error) {
	return serverapps.ServerAppCheck{Says: "words-of-the-file"}, nil
}

func TestACheckedAppIsOfferedAndInstalledFromItsFile(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.packs, r.room = shelftest.Demo(t), serverapps.ServerAppRoom{Memory: 1, Disk: 40 << 30}
	r.server()
	r.serve()
	ctx := t.Context()
	list := did[serverapps.ServerShelf](t)(r.m.Shelf(ctx)).Apps
	if len(list) != 1 {
		t.Fatal(list)
	}
	if o := list[0]; o.App != "demo" || o.Purpose != "photos" || !slices.Equal(o.Shared, []string{"Gallery"}) || !slices.Equal(o.Missing, []serverapps.Missing{serverapps.MissingMemory}) || o.Installed || o.Memory != spec.GuessedMemory {
		t.Errorf("%+v", o)
	}
	if _, err := r.m.Offered(ctx, "nobody"); !errors.Is(err, serverapps.ErrNotFound) {
		t.Error(err)
	}
	one := did[serverapps.ServerAppOffered](t)(r.m.Offered(ctx, "demo"))
	if a := one.About; a.Version != "1.2.0" || a.Site != "https://demo.example" || len(a.Does) != 1 || !slices.Equal(a.Reach, []serverapps.ServerAppReach{
		{Kind: serverapps.ReachOwn, Write: true, Text: "Your photos."}, {Kind: serverapps.ReachShared, Subject: "Gallery", Text: "It shows the photos in it."}, {Kind: serverapps.ReachInternet, Write: true},
	}) {
		t.Errorf("%+v", a)
	}
	if c := did[serverapps.ServerAppCheck](t)(r.m.Check(ctx, "", one.Files, owner)); c.App != "demo" || c.Plan == nil {
		t.Errorf("%+v", c)
	}
}

func TestTheCardOfTheFirstSignInIsSeenOnce(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	ctx := t.Context()
	if d := did[serverapps.ServerAppDetail](t)(r.m.Get(ctx, app)); d.Card != nil {
		t.Fatalf("%+v", d.Card)
	}
	r.installed(version("1") + "  admin: {login: me, password: stash:notes/KEY}\n")
	d := did[serverapps.ServerAppDetail](t)(r.m.Get(ctx, app))
	if d.Card == nil || *d.Card != (serverapps.ServerAppCard{Kind: serverapps.CardPassword, Login: "me", Secret: "KEY"}) {
		t.Fatalf("%+v", d.Card)
	}
	first := func() bool { return did[[]serverapps.ServerApp](t)(r.m.List(ctx))[0].First }
	if !d.First || first() {
		t.Error("an app without an address has nothing to open in the list")
	}
	r.opensAt("http://192.0.2.1:8101")
	if !first() {
		t.Error("the list does not say that the owner has not signed in yet")
	}
	seen := did[serverapps.ServerAppDetail](t)(r.m.SeeCard(ctx, app)).Card.Seen
	if first() || did[serverapps.ServerAppDetail](t)(r.m.Get(ctx, app)).First {
		t.Error("the card was seen")
	}
	r.advance(1e12)
	if again := did[serverapps.ServerAppDetail](t)(r.m.SeeCard(ctx, app)).Card.Seen; seen == 0 || again != seen {
		t.Error(seen, again)
	}
	if _, err := r.m.SeeCard(ctx, "nobody"); !errors.Is(err, serverapps.ErrNotFound) {
		t.Error(err)
	}
}

func TestTheAddressIsAPictureForThePhone(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	r.until("the word that it is ready", func() bool { return slices.Equal(r.readied(), []string{app}) })
	for address, there := range map[string]bool{"": false, "http://notes.apps.localhost:8082": false, "http://localhost:8101": false, "http://127.0.0.1:8101": false, "http://[::1]:8101": false, "http://192.0.2.1:8101": true} {
		r.opensAt(address)
		rows := did[serverapps.ServerAppDetail](t)(r.m.Get(t.Context(), app)).QR
		if (len(rows) > 0) != there || there && len(rows[0]) != len(rows) {
			t.Errorf("%q: %d rows", address, len(rows))
		}
	}
	r.installed(version("2"))
	if ready := r.readied(); len(ready) != 1 {
		t.Error("a change is told as an installation", ready)
	}
}

func TestTheWordsOfTheFileThatRunsAreShown(t *testing.T) {
	t.Parallel()
	r := started(t)
	says := func(v, words string) string {
		return version(v) + "x-casaos: {tips: {before_install: {en_us: " + words + "}}}\n"
	}
	r.installed(says("1", "of the first"))
	r.draft(says("2", "of a draft"))
	if d := did[serverapps.ServerAppDetail](t)(r.m.Get(t.Context(), app)); d.Card == nil || d.Card.Kind != serverapps.CardFile || d.Card.Says != "of the first" {
		t.Errorf("%+v", d.Card)
	}
}

func TestAFileWithAHiddenCharacterIsNotKept(t *testing.T) {
	t.Parallel()
	r := started(t)
	c := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), app, serverapps.ServerAppFiles{Compose: strings.Replace(version("1"), "$KEY", "a\u200bb", 1)}, owner))
	if c.Plan != nil || !slices.ContainsFunc(c.Lines, func(l spec.Line) bool { return l.Code == spec.HiddenCharacter && l.Line == 6 }) {
		t.Errorf("%+v", c)
	}
	if _, err := r.m.Get(t.Context(), app); !errors.Is(err, serverapps.ErrNotFound) {
		t.Error(err)
	}
}

func TestAnAppThatHoldsItsAddressWaitsForOne(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.draft(version("1"))
	row := did[db.ServerAppPlan](t)(r.st.Q.ServerAppPlanNewest(t.Context(), app))
	p := did[spec.Plan](t)(spec.Decode([]byte(row.Plan)))
	p.Services[0].Env = append(p.Services[0].Env, spec.Var{Name: "URL", Value: spec.Text{{Address: spec.AddressWhole}}})
	b, hash := did[[]byte](t)(spec.Encode(p)), did[string](t)(spec.Hash(p))
	put := func() string {
		if err := r.st.Q.ServerAppPlanPut(t.Context(), db.ServerAppPlanPutParams{App: app, Hash: hash, Plan: string(b), Tree: row.Tree, CreatedAt: row.CreatedAt + 1}); err != nil {
			t.Fatal(err)
		}
		a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: hash, Yes: true}, owner))
		return a.Job.ID
	}
	if j := r.ended(put()); j.Status == serverapps.JobDone || j.Code != serverapps.CodeAddress {
		t.Fatalf("%+v", j)
	}
	r.opensAt("http://192.0.2.1:8101")
	if j := r.ended(put()); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	if a := did[serverapps.ServerAppDetail](t)(r.m.Get(t.Context(), app)); a.Address != r.address || a.Opens != r.address+"/" {
		t.Errorf("%q %q", a.Address, a.Opens)
	}
	r.sound()
}

func TestOnlyTheOwnerGetsTheCard(t *testing.T) {
	t.Parallel()
	e := openAPI(t)
	for _, x := range []struct {
		as, method, path, body, says string
		code                         int
		there                        bool
	}{
		{e.owner, http.MethodGet, "/api/v1/server-apps/notes", "", "the-owner", http.StatusOK, true},
		{e.token, http.MethodGet, "/api/v1/server-apps/notes", "", "the-owner", http.StatusOK, false},
		{e.token, http.MethodGet, "/api/v1/server-apps/notes", "", `"first"`, http.StatusOK, false},
		{e.owner, http.MethodGet, "/api/v1/server-apps", "", `"first"`, http.StatusOK, true},
		{e.token, http.MethodGet, "/api/v1/server-apps", "", `"first"`, http.StatusOK, false},
		{e.owner, http.MethodPost, "/api/v1/server-apps/check", `{"compose":"x"}`, "words-of-the-file", http.StatusOK, true},
		{e.token, http.MethodPost, "/api/v1/server-apps/check", `{"compose":"x"}`, "words-of-the-file", http.StatusOK, false},
		{e.owner, http.MethodPost, "/api/v1/server-apps/notes/card/seen", "", "the-owner", http.StatusOK, true},
		{e.token, http.MethodPost, "/api/v1/server-apps/notes/card/seen", "", "the-owner", http.StatusForbidden, false},
		{e.owner, http.MethodGet, "/api/v1/server-apps/notes/signin", "", "the-owner", http.StatusOK, true},
		{e.token, http.MethodGet, "/api/v1/server-apps/notes/signin", "", "the-owner", http.StatusForbidden, false},
		{e.owner, http.MethodPut, "/api/v1/server-apps/notes/signin", `{"always":true}`, `"always":true`, http.StatusOK, true},
		{e.token, http.MethodPut, "/api/v1/server-apps/notes/signin", `{"always":true}`, "the-owner", http.StatusForbidden, false},
		{e.token, http.MethodGet, "/api/v1/server-shelf", "", `"apps":[]`, http.StatusOK, true},
		{e.token, http.MethodGet, "/api/v1/server-shelf/more", "", `"categories":[]`, http.StatusOK, true},
		{e.token, http.MethodGet, "/api/v1/server-shelf/more/demo", "", "not found", http.StatusNotFound, true},
		{e.token, http.MethodGet, "/api/v1/server-shelf/icons/album", "", "an-icon", http.StatusOK, true},
		{e.token, http.MethodGet, "/api/v1/server-shelf/icons/..%2Falbum", "", "not found", http.StatusNotFound, true},
		{e.token, http.MethodGet, "/api/v1/server-shelf/pictures/album/1", "", "a-picture", http.StatusOK, true},
		{e.token, http.MethodGet, "/api/v1/server-shelf/pictures/album/2", "", "not found", http.StatusNotFound, true},
		{e.token, http.MethodGet, "/api/v1/server-shelf/pictures/album/3", "", "shop-notice", http.StatusConflict, true},
		{e.token, http.MethodGet, "/api/v1/server-shelf/notice", "", `"agreed":false`, http.StatusOK, true},
		{e.token, http.MethodPost, "/api/v1/server-shelf/notice", `{"version":7}`, `"agreed":true`, http.StatusForbidden, false},
		{e.owner, http.MethodPost, "/api/v1/server-shelf/notice", `{"version":7}`, `"agreed":true`, http.StatusOK, true},
		{e.token, http.MethodGet, "/api/v1/server-shelf/pictures/album/9", "", "a-picture", http.StatusUnprocessableEntity, false},
		{e.token, http.MethodGet, "/api/v1/server-shelf/demo", "", "not found", http.StatusNotFound, true},
	} {
		e.is(t, x.as, x.method, x.path, x.body, x.code, x.says, x.there)
	}
}
