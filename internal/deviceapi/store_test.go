package deviceapi_test

import (
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

var storeCert, otherCert = strings.Repeat("ab", 32), strings.Repeat("cd", 32)

func storePhone(t *testing.T, st deviceapitest.State) (*deviceapitest.Server, *deviceapi.Client) {
	t.Helper()
	st.Features = append(st.Features, deviceapi.FeatureServices, deviceapi.FeatureStore, deviceapi.FeaturePackageUsers)
	srv := deviceapitest.New(st)
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return srv, c
}

func TestStoreAgainstFake(t *testing.T) {
	st := deviceapitest.Default()
	st.Services.Store, st.Services.MicroG, st.Services.Accounts = true, true, []string{"ann@example.com", "bob@example.com"}
	st.Profiles = []deviceapi.AndroidProfile{{User: 0}, {User: 10}}
	st.Store.Apps = []map[string]any{
		deviceapitest.StoreOffer("com.example.maps", "Maps", 7, storeCert), deviceapitest.StoreOffer("com.example.notes", "Notes", 3, storeCert), deviceapitest.StoreOffer("com.example.paid", "Paid Maps", 3, storeCert),
	}
	st.Store.PageSize = 1
	srv, c := storePhone(t, st)
	ctx := t.Context()

	if _, err := c.StoreSearch(ctx, "maps", ""); deviceapi.Code(err) != "mode_required" {
		t.Fatal(err)
	}
	if _, err := c.StoreSelect(ctx, deviceapi.StoreSelect{Mode: deviceapi.StoreMicroG}); deviceapi.Code(err) != "account_required" {
		t.Fatal(err)
	}
	if s, err := c.StoreSelect(ctx, deviceapi.StoreSelect{Mode: deviceapi.StoreMicroG, Account: "bob@example.com"}); err != nil || s.Action != "" || s.Status.Account != "bob@example.com" || len(s.Status.Accounts) != 2 {
		t.Fatal(s, err)
	}
	if s, err := c.StoreSelect(ctx, deviceapi.StoreSelect{Mode: deviceapi.StoreAnonymous}); err != nil || s.Status.Mode != deviceapi.StoreAnonymous {
		t.Fatal(s, err)
	}
	for _, p := range []deviceapi.StoreSelect{{Mode: "guest"}, {Mode: deviceapi.StoreMicroG, Account: "bob"}, {Mode: deviceapi.StoreManual, Display: -1}} {
		if _, err := c.StoreSelect(ctx, p); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Fatal(p, err)
		}
	}

	found, err := c.StoreSearch(ctx, "maps", "")
	if err != nil || len(found.Apps) != 1 || found.Apps[0].Package != "com.example.maps" || found.Next == "" || len(found.Apps[0].Signers) != 0 {
		t.Fatal(found, err)
	}
	if found, err = c.StoreSearch(ctx, "maps", found.Next); err != nil || len(found.Apps) != 1 || found.Apps[0].Package != "com.example.paid" || found.Next != "" {
		t.Fatal(found, err)
	}
	apps, err := c.StoreDetails(ctx, []string{"com.example.maps", "com.example.none"})
	if err != nil || len(apps) != 1 || !slices.Equal(apps[0].Signers, []string{storeCert}) || apps[0].Description != "" {
		t.Fatal(apps, err)
	}
	if apps, err = c.StoreDetails(ctx, []string{"com.example.maps"}); err != nil || len(apps) != 1 || apps[0].Description == "" {
		t.Fatal(apps, err)
	}

	install := deviceapi.StoreInstall{ID: "job-1", Package: "com.example.maps", VersionCode: 7, Users: []int{10}, ExpectedSigners: []string{storeCert}}
	if err := c.StoreInstall(ctx, install); err != nil {
		t.Fatal(err)
	}
	if j, ok := deviceapi.DecodeStoreEvent(waitEvent(t, c, deviceapi.EventStoreInstalled)); !ok || j.ID != "job-1" || j.Stage != deviceapi.StageInstalled {
		t.Fatal(j, ok)
	}
	if l, err := c.Packages(ctx, true); err != nil || slices.ContainsFunc(l, func(p deviceapi.Package) bool { return p.Package == "com.example.maps" }) {
		t.Fatal(l, err)
	}
	l, err := c.AllPackages(ctx, true)
	i := slices.IndexFunc(l, func(p deviceapi.Package) bool { return p.Package == "com.example.maps" })
	if err != nil || i < 0 || l[i].In(0) || !l[i].In(10) || l[i].Installer != deviceapi.PackagePlayStandIn {
		t.Fatal(l, err)
	}
	if jobs, err := c.StoreInstalls(ctx); err != nil || len(jobs) != 1 || jobs[0].Stage != deviceapi.StageInstalled {
		t.Fatal(jobs, err)
	}
	if err := c.UninstallUser(ctx, "com.example.maps", 0); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatal(err)
	}

	srv.Update(func(s *deviceapitest.State) {
		s.Store.Apps[0]["versionCode"], s.Store.Hold = int64(8), deviceapi.StageDownloading
	})
	u, err := c.StoreUpdates(ctx, []string{"com.example.maps"})
	if err != nil || len(u.Updates) != 1 || !u.Updates[0].SignerMatch || u.Updates[0].InstalledCode != 7 || !slices.Equal(u.Updates[0].Users, []int{10}) {
		t.Fatal(u, err)
	}
	install.ID, install.VersionCode = "job-2", 8
	if err := c.StoreInstall(ctx, install); err != nil {
		t.Fatal(err)
	}
	install.ID = "job-3"
	if err := c.StoreInstall(ctx, install); deviceapi.Code(err) != "busy" {
		t.Fatal(err)
	}
	if err := c.StoreCancel(ctx, "job-2"); err != nil {
		t.Fatal(err)
	}
	if j, ok := deviceapi.DecodeStoreEvent(waitEvent(t, c, deviceapi.EventStoreFailed)); !ok || j.Code != "cancelled" {
		t.Fatal(j, ok)
	}
	if err := c.UninstallUser(ctx, "com.example.maps", 10); err != nil {
		t.Fatal(err)
	}
	if l, err := c.AllPackages(ctx, true); err != nil || slices.ContainsFunc(l, func(p deviceapi.Package) bool { return p.Package == "com.example.maps" }) {
		t.Fatal(l, err)
	}
}

func TestStoreReviews(t *testing.T) {
	st := deviceapitest.Default()
	st.Services.Store, st.Store.Mode = true, deviceapi.StoreAnonymous
	srv, c := storePhone(t, st)
	if ok, err := c.StoreHasReviews(t.Context()); err != nil || ok {
		t.Fatal(ok, err)
	}
	srv.Update(func(s *deviceapitest.State) {
		s.Store.Reviews = []map[string]any{{"author": "Ann", "stars": 5, "text": "Good", "time": 5, "reply": map[string]any{"text": "Thanks"}}, {"stars": 9}}
	})
	if ok, err := c.StoreHasReviews(t.Context()); err != nil || !ok {
		t.Fatal(ok, err)
	}
	r, err := c.StoreReviews(t.Context(), "com.example.maps", "")
	if err != nil || len(r.Reviews) != 1 || r.Reviews[0].Reply != "Thanks" || r.Next == "" {
		t.Fatal(r, err)
	}
	if r, err = c.StoreReviews(t.Context(), "com.example.maps", r.Next); err != nil || len(r.Reviews) != 0 || r.Next != "" {
		t.Fatal(r, err)
	}
}

func TestStoreRefusesBeforeAsking(t *testing.T) {
	st := deviceapitest.Default()
	st.Services.Store, st.Store.Mode = true, deviceapi.StoreAnonymous
	srv, c := storePhone(t, st)
	ctx := t.Context()
	for name, err := range map[string]error{
		"query":   second(c.StoreSearch(ctx, " ", "")),
		"long":    second(c.StoreSearch(ctx, strings.Repeat("a", 201), "")),
		"page":    second(c.StoreSearch(ctx, "a", strings.Repeat("a", 4097))),
		"none":    second(c.StoreDetails(ctx, nil)),
		"many":    second(c.StoreDetails(ctx, slices.Repeat([]string{"a.b"}, 51))),
		"package": second(c.StoreDetails(ctx, []string{"../x"})),
		"updates": second(c.StoreUpdates(ctx, nil)),
		"id":      c.StoreInstall(ctx, deviceapi.StoreInstall{ID: "a b", Package: "a.b", VersionCode: 1}),
		"version": c.StoreInstall(ctx, deviceapi.StoreInstall{ID: "a", Package: "a.b"}),
		"signer":  c.StoreInstall(ctx, deviceapi.StoreInstall{ID: "a", Package: "a.b", VersionCode: 1, ExpectedSigners: []string{"zz"}}),
		"user":    c.StoreInstall(ctx, deviceapi.StoreInstall{ID: "a", Package: "a.b", VersionCode: 1, Users: []int{-1}}),
		"cancel":  c.StoreCancel(ctx, ""),
	} {
		if !errors.Is(err, deviceapi.ErrInvalid) {
			t.Error(name, err)
		}
	}
	if slices.ContainsFunc(srv.Calls(), func(m string) bool { return strings.HasPrefix(m, "store.") }) {
		t.Fatal("sent")
	}
	old := deviceapitest.New(deviceapitest.Default())
	o, err := deviceapi.New(ctx, old.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	if _, err := o.StoreSearch(ctx, "maps", ""); deviceapi.Code(err) != "unsupported" {
		t.Fatal(err)
	}
	if err := o.UninstallUser(ctx, "com.example.maps", 10); deviceapi.Code(err) != "unsupported" {
		t.Fatal(err)
	}
}

func second[T any](_ T, err error) error { return err }

func TestDecodeStorePage(t *testing.T) {
	b := `{"apps":[{"package":"com.example.maps","name":"Maps","icon":"javascript:alert(1)","rating":9,"ratings":-4,"certSha256":["` + storeCert + `","` + storeCert + `","ZZ"],"restriction":"Evil <b>",
"screenshots":["https://play-lh.googleusercontent.com/a","http://127.0.0.1/","https://user@x/"],"downloads":"1M","ads":true,"stars":[1,2,3,4,5],"contact":{"email":"a@example.com","website":"ftp://x"},
"privacyPolicy":"https://example.com/p","permissions":["android.permission.CAMERA","<x>"],"dataSafety":{"collected":{"title":"Collected","items":[{"category":"Location","name":"","purpose":"Ads"}]},"security":[{"title":"Encrypted"}]}},
{"package":"com.example.bad","versionCode":-1},{"package":"../../x"},{"package":"com.example.old","stars":"many"},{"package":"com.example.maps","name":"Twin"}]}`
	f, err := deviceapi.DecodeStoreFound([]byte(b))
	if err != nil || len(f.Apps) != 2 {
		t.Fatal(f, err)
	}
	a := f.Apps[0]
	if a.Name != "Maps" || a.Icon != "" || a.Rating != 0 || a.Ratings != 0 || !slices.Equal(a.Signers, []string{storeCert}) || a.Restriction != "" || len(a.Screenshots) != 1 || a.Stars == nil || a.Stars[4] != 5 ||
		a.Contact.Website != "" || a.Contact.Email != "a@example.com" || !slices.Equal(a.Permissions, []string{"android.permission.CAMERA"}) || a.Data.Shared != nil || a.Data.Collected.Items[0].Name != "Location" {
		t.Fatalf("%+v", a)
	}
	if o := f.Apps[1]; o.Stars != nil || o.Ads != nil || o.Data != nil || o.Downloads != "" {
		t.Fatalf("%+v", o)
	}
	for _, ev := range []deviceapi.Event{
		{Name: "store.progress", Data: json.RawMessage(`{"id":"a","package":"a.b","stage":"installed"}`)}, {Name: "store.installed", Data: json.RawMessage(`{"id":"../a","package":"a.b"}`)},
		{Name: "apps.installed", Data: json.RawMessage(`{"id":"a","package":"a.b"}`)}, {Name: "store.failed", Data: json.RawMessage(`null`)},
	} {
		if j, ok := deviceapi.DecodeStoreEvent(ev); ok {
			t.Fatal(ev.Name, j)
		}
	}
}

func FuzzDecodeStore(f *testing.F) {
	for _, s := range []string{
		`{"apps":[{"package":"a.b","name":"A","icon":"https://play-lh.googleusercontent.com/a","versionCode":1,"certSha256":["` + storeCert + `"],"stars":[1,2,3,4,5],"dataSafety":{"shared":{"items":[{"name":"x"}]}}}],"next":"n"}`,
		`{"reviews":[{"author":"a","stars":5,"text":"t","time":1}],"next":"n"}`,
		`{"updates":[{"package":"a.b","versionCode":2,"installed":{"versionCode":1},"users":[0,10]}],"missing":["c.d"],"checked":2}`,
		`{"installs":[{"id":"a","package":"a.b","stage":"downloading","bytes":9,"total":4}]}`,
		`{"mode":"anonymous","accounts":["a@example.com"],"signIn":{"state":"open","error":"x"}}`, `{"action":"consent","status":{"mode":"none"}}`, `null`, `[]`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		found, _ := deviceapi.DecodeStoreFound(b)
		for _, a := range found.Apps {
			if !deviceapi.ValidPackage(a.Package) || a.VersionCode < 0 || a.Size < 0 || a.Rating < 0 || a.Rating > 5 || len(a.Signers) > 16 || len(a.Screenshots) > 16 || len(a.Permissions) > 200 || strings.Contains(a.Name, "\n") {
				t.Fatalf("%+v", a)
			}
			for _, s := range append([]string{a.Icon}, a.Screenshots...) {
				if u, err := url.Parse(s); s != "" && (err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil) {
					t.Fatal(s)
				}
			}
			noBadText(t, reflect.ValueOf(a))
		}
		r, _ := deviceapi.DecodeStoreReviews(b)
		if len(r.Reviews) > deviceapi.MaxStoreReviews {
			t.Fatal(len(r.Reviews))
		}
		noBadText(t, reflect.ValueOf(r))
		u, _ := deviceapi.DecodeStoreUpdates(b)
		for _, x := range u.Updates {
			if x.VersionCode <= x.InstalledCode || len(x.Users) > deviceapi.MaxStoreUsers {
				t.Fatalf("%+v", x)
			}
		}
		noBadText(t, reflect.ValueOf(u))
		jobs, _ := deviceapi.DecodeStoreInstalls(b)
		for _, name := range []string{deviceapi.EventStoreProgress, deviceapi.EventStoreInstalled, deviceapi.EventStoreFailed} {
			if j, ok := deviceapi.DecodeStoreEvent(deviceapi.Event{Name: name, Data: b}); ok {
				jobs = append(jobs, j)
			}
		}
		for _, j := range jobs {
			if j.Bytes < 0 || j.Bytes > j.Total || !deviceapi.ValidPackage(j.Package) || j.Stage == deviceapi.StageFailed && j.Code == "" {
				t.Fatalf("%+v", j)
			}
		}
		if a, err := deviceapi.DecodeStoreAuth(b); err == nil && (!slices.Contains(deviceapi.StoreModes, a.Mode) || len(a.Accounts) > 16) {
			t.Fatalf("%+v", a)
		}
		if s, err := deviceapi.DecodeStoreSelected(b); err == nil && s.Action != "" && s.Action != deviceapi.StoreConsent && s.Action != deviceapi.StoreSignIn {
			t.Fatalf("%+v", s)
		}
	})
}

func noBadText(t *testing.T, v reflect.Value) {
	t.Helper()
	switch v.Kind() {
	case reflect.String:
		if s := v.String(); !utf8.ValidString(s) || strings.ContainsRune(s, 0) || len(s) > 64<<10 {
			t.Fatalf("%q", s)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			noBadText(t, v.Field(i))
		}
	case reflect.Slice:
		for i := range v.Len() {
			noBadText(t, v.Index(i))
		}
	case reflect.Pointer:
		if !v.IsNil() {
			noBadText(t, v.Elem())
		}
	}
}
