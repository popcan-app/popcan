package appstore

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/appinstall"
	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/storepics"
)

type shelf struct {
	id     string
	app    catalogue.App
	err    error
	closed int
}

// noStore is Google Play on an image without the store.
type noStore struct{ catalogue.Source }

func (noStore) Info(context.Context) catalogue.Info {
	return catalogue.Info{ID: Play, Kind: catalogue.KindPlay, Reason: catalogue.ReasonUnsupported}
}

func (noStore) Search(context.Context, catalogue.Query) (catalogue.Page, error) {
	return catalogue.Page{}, catalogue.Unavailable(catalogue.ReasonUnsupported)
}

func (noStore) App(context.Context, string) (catalogue.App, error) {
	return catalogue.App{}, catalogue.Unavailable(catalogue.ReasonUnsupported)
}

func (noStore) Reviews(context.Context, string, string) (catalogue.ReviewPage, error) {
	return catalogue.ReviewPage{}, catalogue.Unavailable(catalogue.ReasonUnsupported)
}

func (s *shelf) Info(context.Context) catalogue.Info {
	return catalogue.Info{ID: s.id, Kind: catalogue.KindFDroid, Available: true}
}

func (s *shelf) Search(context.Context, catalogue.Query) (catalogue.Page, error) {
	return catalogue.Page{Items: []catalogue.Entry{s.app.Entry}}, s.err
}
func (s *shelf) App(context.Context, string) (catalogue.App, error) { return s.app, s.err }

func (s *shelf) Reviews(context.Context, string, string) (catalogue.ReviewPage, error) {
	return catalogue.ReviewPage{}, catalogue.ErrNoReviews
}
func (s *shelf) Close() error { s.closed++; return nil }

type pictures struct{ asked []string }

func (p *pictures) Ref(string) string { return "ref1" }

func (p *pictures) Get(_ context.Context, ref string, _ int) (storepics.Picture, error) {
	p.asked = append(p.asked, ref)
	if ref != "ref1" {
		return storepics.Picture{}, storepics.ErrNotFound
	}
	return storepics.Picture{Data: []byte("x"), Type: "image/png"}, nil
}

type rig struct {
	*testing.T
	s       *Service
	main    *shelf
	opened  map[string]*shelf
	added   []appupdates.Source
	have    []deviceapi.Package
	got     []string
	dropped []string
	follow  []string
}

func newRig(t *testing.T) *rig {
	r := &rig{T: t, opened: map[string]*shelf{}}
	r.main = &shelf{id: FDroid, app: catalogue.App{
		Entry:       catalogue.Entry{ID: "com.example.maps", Source: FDroid, Package: "com.example.maps", Name: "Maps", Icon: catalogue.Picture{URL: "https://pics.example/i.png"}},
		Installable: true, Screenshots: []catalogue.Picture{{URL: "https://pics.example/s.png"}},
		Versions: []catalogue.Version{
			{Code: 5, Fits: false},
			{Code: 4, Name: "4.0", Fits: true, Suggested: true, Signers: []string{"aa"}, WhatsNew: []catalogue.Block{{Kind: "paragraph", Text: "New map"}}},
			{Code: 3, Fits: true, Signers: []string{"bb"}},
			{Code: 2, Fits: true, Signers: []string{"aa"}},
			{Code: 1, Fits: true, Signers: []string{"aa"}},
		},
	}}
	r.s = New(t.Context(), Options{
		Builtin: []catalogue.Source{noStore{}, r.main},
		Added:   func(context.Context) ([]appupdates.Source, error) { return r.added, nil },
		Open: func(a appupdates.Source) catalogue.Source {
			s := &shelf{id: a.ID, app: r.main.app}
			r.opened[a.ID] = s
			return s
		},
		Drop: func(id string) { r.dropped = append(r.dropped, id) }, Pictures: &pictures{},
		Installed: func(context.Context) []deviceapi.Package { return r.have },
		Install: func(_ context.Context, source, ref, pkg, _ string, v catalogue.Version, _ appinstall.By, _ appinstall.How) (appinstall.AppJob, error) {
			r.got = append(r.got, source+" "+ref+" "+pkg+" "+v.Name)
			return appinstall.AppJob{ID: "job_a"}, nil
		},
		Follow: func(_ context.Context, s string) { r.follow = append(r.follow, s) },
	})
	t.Cleanup(func() { _ = r.s.Close() })
	return r
}

func TestSourcesFollowTheOwnersList(t *testing.T) {
	r := newRig(t)
	r.added = []appupdates.Source{{ID: "a", URL: "https://repo.example/fdroid"}, {ID: "g", URL: "https://github.com/example/app"}, {ID: "m", URL: mainRepo}}
	if n := r.s.News(t.Context(), "a", "com.example.maps", 4); len(n) != 1 {
		t.Fatal("a server that just started does not know its sources", n)
	}
	if _, ok := r.s.Open(t.Context(), "a"); !ok {
		t.Fatal("no source after a start")
	}
	got, err := r.s.Sources(t.Context())
	if err != nil || len(got) != 3 || got[0].ID != Play || got[0].Available || got[0].Reason != catalogue.ReasonUnsupported || got[2].ID != "a" {
		t.Fatalf("%+v %v", got, err)
	}
	first := r.opened["a"]
	if n := r.s.News(t.Context(), "m", "com.example.maps", 4); len(n) != 1 || n[0].Text != "New map" {
		t.Fatal(n)
	}
	if n := r.s.News(t.Context(), "g", "com.example.maps", 4); n == nil || len(n) != 0 {
		t.Fatal(n)
	}
	if p, err := r.s.App(t.Context(), "m", "com.example.maps"); err != nil || p.App == nil || p.App.Source != FDroid {
		t.Fatal("the source of an update does not lead to the page of the app", err)
	}
	if _, err := r.s.Install(t.Context(), "m", "com.example.maps", 0, appinstall.By{}, appinstall.How{}); err != nil || r.got[0] != "fdroid com.example.maps com.example.maps 4.0" {
		t.Fatal(r.got, err)
	}
	r.added = nil
	if _, err := r.s.App(t.Context(), "a", "com.example.maps"); !errors.Is(err, ErrNoSource) || first.closed != 1 || len(r.dropped) != 1 {
		t.Fatal(err, first.closed, r.dropped)
	}
}

func TestALinkLeadsToItsPage(t *testing.T) {
	r := newRig(t)
	for text, want := range map[string]StoreFound{
		"https://play.google.com/store/apps/details?id=com.example.maps&hl=en": {Play, "com.example.maps"},
		"market://details?id=com.example.maps":                                 {Play, "com.example.maps"},
		"https://f-droid.org/en/packages/com.example.maps/":                    {FDroid, "com.example.maps"},
		"https://f-droid.org/packages/com.example.maps":                        {FDroid, "com.example.maps"},
	} {
		p, err := r.s.Search(t.Context(), FDroid, catalogue.Query{Text: text})
		if err != nil || p.Found == nil || *p.Found != want {
			t.Fatalf("%s: %+v %v", text, p.Found, err)
		}
	}
	for _, text := range []string{"https://play.google.com.evil.example/store/apps/details?id=com.example.maps", "https://f-droid.org/packages/../x", "maps", "https://f-droid.org/packages"} {
		if p, err := r.s.Search(t.Context(), FDroid, catalogue.Query{Text: text}); err != nil || p.Found != nil || len(p.Items) != 1 || p.Items[0].Icon.Ref != "ref1" {
			t.Fatalf("%s: %+v %v", text, p, err)
		}
	}
}

func TestVersionsAreMeasuredAgainstThePhone(t *testing.T) {
	r := newRig(t)
	r.have = []deviceapi.Package{{Package: "com.example.maps", VersionCode: 2, Signers: []string{"aa"}}}
	p, err := r.s.App(t.Context(), FDroid, "com.example.maps")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{stateUnfit, stateUpdate, stateOtherSigner, stateInstalled, stateOlder}
	for i, s := range p.App.States {
		if s.State != want[i] {
			t.Fatalf("%+v", p.App.States)
		}
	}
	for _, code := range []int64{5, 3, 2, 1, 99} {
		want := ErrVersion
		if code == 2 {
			want = ErrInstalled
		}
		_, err := r.s.Install(t.Context(), FDroid, "com.example.maps", code, appinstall.By{}, appinstall.How{})
		if !errors.Is(err, want) || !strings.Contains(apiErr(err).Error(), strings.TrimPrefix(want.Error(), "appstore: ")) {
			t.Fatal(code, err)
		}
	}
	if _, err := r.s.Install(t.Context(), FDroid, "com.example.maps", 0, appinstall.By{}, appinstall.How{}); err != nil || len(r.got) != 1 || r.got[0] != "fdroid com.example.maps com.example.maps 4.0" || len(r.follow) != 1 {
		t.Fatal(err, r.got)
	}
	r.have = nil
	if _, err := r.s.Install(t.Context(), FDroid, "com.example.maps", 1, appinstall.By{}, appinstall.How{}); err != nil {
		t.Fatal("an older version of an app that is not there was refused", err)
	}
	r.main.app.Installable = false
	if _, err := r.s.Install(t.Context(), FDroid, "com.example.maps", 0, appinstall.By{}, appinstall.How{}); !errors.Is(err, ErrVersion) {
		t.Fatal(err)
	}
}

func TestAnAppOfAProfileIsNewForTheMainPhone(t *testing.T) {
	r := newRig(t)
	install := func(users ...int) error {
		_, err := r.s.Install(t.Context(), FDroid, "com.example.maps", 4, appinstall.By{}, appinstall.How{Users: users})
		return err
	}
	r.have = []deviceapi.Package{{Package: "com.example.maps", VersionCode: 4, Signers: []string{"aa"}, Users: []int{10}}}
	p, err := r.s.App(t.Context(), FDroid, "com.example.maps")
	if err != nil || p.App.States[1].State != stateNew || !slices.Equal(p.App.Installed.Users, []int{10}) {
		t.Fatalf("%+v %v", p.App, err)
	}
	if err := install(); err != nil {
		t.Fatal(err)
	}
	r.have[0].Users = []int{0, 10}
	for _, c := range []struct {
		users []int
		want  error
	}{{nil, ErrInstalled}, {[]int{0}, ErrInstalled}, {[]int{10}, ErrInstalled}, {[]int{11}, nil}} {
		if err := install(c.users...); !errors.Is(err, c.want) {
			t.Errorf("%v: %v", c.users, err)
		}
	}
}

func TestOverHTTP(t *testing.T) {
	r := newRig(t)
	e := apitest.New(t)
	Register(e.API, r.s, nil)
	e.Start()
	e.Token = e.Owner()
	var page StorePage
	code, body := e.Do(http.MethodGet, "/api/v1/apps/store/play/search?q=maps", "")
	if err := json.Unmarshal([]byte(body), &page); err != nil || code != 200 || page.Unavailable != catalogue.ReasonUnsupported || page.Items == nil {
		t.Fatal(code, body)
	}
	code, body = e.Do(http.MethodGet, "/api/v1/apps/store/fdroid/app?id=com.example.maps", "")
	if code != 200 || strings.Contains(body, "pics.example") || !strings.Contains(body, `"ref":"ref1"`) {
		t.Fatal(code, body)
	}
	for path, want := range map[string]int{
		"/api/v1/apps/store/none/search":                                  404,
		"/api/v1/apps/store/fdroid/app":                                   422,
		"/api/v1/apps/store/fdroid/reviews?id=x":                          404,
		"/api/v1/apps/pictures/https%3A%2F%2F169.254.169.254%2Flatest%2F": 404,
	} {
		if code, body := e.Do(http.MethodGet, path, ""); code != want {
			t.Fatal(path, code, body)
		}
	}
	if code, _ := e.Do(http.MethodPost, "/api/v1/apps/store/play/install", `{"id":"com.example.maps"}`); code != 503 {
		t.Fatal(code)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, e.Server.URL+"/api/v1/apps/pictures/ref1", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+e.Token)
	res, err := e.Server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	if string(b) != "x" || res.Header.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(res.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatal(res.StatusCode, res.Header)
	}
}

func FuzzLink(f *testing.F) {
	f.Add("https://play.google.com/store/apps/details?id=com.example.maps")
	f.Add("market://details?id=x")
	f.Fuzz(func(t *testing.T, text string) {
		if l, ok := link(text); ok && (!deviceapi.ValidPackage(l.ID) || l.Source != Play && l.Source != FDroid) {
			t.Fatal(l)
		}
	})
}
