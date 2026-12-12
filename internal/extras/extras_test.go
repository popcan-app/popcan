package extras

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store"
)

type rawVersion struct {
	File struct {
		Name   string `json:"name"`
		SHA256 string `json:"sha256"`
		Size   int64  `json:"size"`
	} `json:"file"`
	Manifest struct {
		VersionName string `json:"versionName"`
		VersionCode int64  `json:"versionCode"`
		Signer      struct {
			SHA256 []string `json:"sha256"`
		} `json:"signer"`
	} `json:"manifest"`
}

type repo struct {
	mu    sync.Mutex
	doc   map[string]any
	files map[string][]byte
	apks  map[string]deviceapi.Package
	gets  []string
}

func apkBytes(pkg string, code int64) []byte {
	return []byte("PK\x03\x04 " + pkg + " " + strconv.FormatInt(code, 10))
}

func digest(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func loadRepo(t *testing.T, fixture string) *repo {
	t.Helper()
	b, err := os.ReadFile("testdata/" + fixture)
	if err != nil {
		t.Fatal(err)
	}
	r := &repo{files: map[string][]byte{}, apks: map[string]deviceapi.Package{}}
	if err := json.Unmarshal(b, &r.doc); err != nil {
		t.Fatal(err)
	}
	r.rewrite(func(string, *rawVersion) {})
	return r
}

func (r *repo) rewrite(f func(pkg string, v *rawVersion)) {
	pkgs := r.doc["packages"].(map[string]any)
	for name, p := range pkgs {
		vs := p.(map[string]any)["versions"].(map[string]any)
		for k, raw := range vs {
			b, _ := json.Marshal(raw)
			var v rawVersion
			_ = json.Unmarshal(b, &v)
			f(name, &v)
			body := apkBytes(name, v.Manifest.VersionCode)
			r.files[v.File.Name] = body
			r.apks[digest(body)] = deviceapi.Package{Package: name, VersionCode: v.Manifest.VersionCode, VersionName: v.Manifest.VersionName}
			m := raw.(map[string]any)
			m["file"] = map[string]any{"name": v.File.Name, "sha256": digest(body), "size": len(body)}
			man := m["manifest"].(map[string]any)
			man["signer"] = map[string]any{"sha256": v.Manifest.Signer.SHA256}
			man["versionCode"] = v.Manifest.VersionCode
			man["versionName"] = v.Manifest.VersionName
			vs[k] = m
		}
	}
}

func (r *repo) add(pkg string, code int64, signer string) {
	pkgs := r.doc["packages"].(map[string]any)
	vs := pkgs[pkg].(map[string]any)["versions"].(map[string]any)
	body := apkBytes(pkg, code)
	file := "/" + pkg + "_" + strconv.FormatInt(code, 10) + ".apk"
	vs[digest(body)] = map[string]any{
		"file":     map[string]any{"name": file, "sha256": digest(body), "size": len(body)},
		"manifest": map[string]any{"versionCode": code, "versionName": "v" + strconv.FormatInt(code, 10), "signer": map[string]any{"sha256": []string{signer}}},
	}
	r.files[file] = body
	r.apks[digest(body)] = deviceapi.Package{Package: pkg, VersionCode: code, VersionName: "v" + strconv.FormatInt(code, 10)}
}

func (r *repo) paths() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.gets)
}

func (r *repo) serve(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gets = append(r.gets, req.URL.Path)
	index, _ := json.Marshal(r.doc)
	switch req.URL.Path {
	case "/entry.json":
		_ = json.NewEncoder(w).Encode(map[string]any{"index": map[string]any{"name": "/index-v2.json", "sha256": digest(index), "size": len(index)}})
	case "/index-v2.json":
		_, _ = w.Write(index)
	default:
		b, ok := r.files[req.URL.Path]
		if !ok {
			http.NotFound(w, req)
			return
		}
		_, _ = w.Write(b)
	}
}

type recorder struct {
	mu   sync.Mutex
	rows []string
}

func (r *recorder) Record(_ context.Context, actor, action, target string, _ int) error {
	r.mu.Lock()
	r.rows = append(r.rows, actor+" "+action+" "+target)
	r.mu.Unlock()
	return nil
}

type env struct {
	t      *testing.T
	p      *fake.Provider
	m      *fleet.Manager
	s      *Service
	microg *repo
	aurora *repo
	audit  *recorder
}

func deviceState(apks ...map[string]deviceapi.Package) deviceapitest.State {
	st := deviceapitest.Default()
	st.Features = append(st.Features, deviceapi.FeatureSystemPackages, deviceapi.FeatureSignatures, deviceapi.FeatureAppAccess)
	st.System.Signatures.Available = true
	st.System.APKs = map[string]deviceapi.Package{}
	for _, m := range apks {
		maps.Copy(st.System.APKs, m)
	}
	return st
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, microg: loadRepo(t, "microg-index-v2.json"), aurora: loadRepo(t, "fdroid-index-v2.json"), audit: &recorder{}}
	mux := http.NewServeMux()
	mux.Handle("/microg/", http.StripPrefix("/microg", http.HandlerFunc(e.microg.serve)))
	mux.Handle("/fdroid/", http.StripPrefix("/fdroid", http.HandlerFunc(e.aurora.serve)))
	srv := httptest.NewTLSServer(mux)
	e.p = fake.New(func() time.Time { return time.Unix(1_700_000_000, 0) })
	e.p.SetInitial(func() deviceapitest.State { return deviceState(e.microg.apks, e.aurora.apks) })
	e.m = fleet.New(fleet.Options{Provider: e.p, Queries: st.Q})
	repos := appupdates.New(st.Q, srv.Client(), time.Now, func(context.Context) (map[string][]deviceapi.Package, error) { return nil, nil })
	e.s = New(Options{Fleet: e.m, Repos: repos, Queries: st.Q, Audit: e.audit, ReadyWait: 10 * time.Second, ReadyPoll: 10 * time.Millisecond})
	for i := range e.s.cat {
		switch e.s.cat[i].Name {
		case MicroG:
			e.s.cat[i].Repo = srv.URL + "/microg"
		case Aurora:
			e.s.cat[i].Repo = srv.URL + "/fdroid"
		}
	}
	t.Cleanup(func() {
		_ = e.s.Close()
		_ = e.m.Close()
		_ = e.p.Close()
		srv.Close()
		_ = st.Close()
	})
	return e
}

func (e *env) device(start bool) string {
	e.t.Helper()
	d, err := e.m.Create(e.t.Context(), fleet.CreateInput{Name: "Pixel", Kind: devices.Phone})
	if err != nil {
		e.t.Fatal(err)
	}
	if start {
		if err := e.m.Start(e.t.Context(), d.ID); err != nil {
			e.t.Fatal(err)
		}
		if err := e.s.waitReady(e.t.Context(), d.ID); err != nil {
			e.t.Fatal(err)
		}
	}
	return d.ID
}

func (e *env) state(id string) deviceapitest.State {
	e.t.Helper()
	srv := e.p.Device(id)
	if srv == nil {
		e.t.Fatal("device not running")
	}
	return srv.State()
}

func (e *env) status(id, name string) Status {
	e.t.Helper()
	e.s.wg.Wait()
	list, err := e.s.Statuses(e.t.Context(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	e.s.wg.Wait()
	for _, st := range list {
		if st.Name == name {
			return st
		}
	}
	e.t.Fatal("no status", name)
	return Status{}
}

func (e *env) request(id, name, want string, consent int) {
	e.t.Helper()
	if err := e.s.Request(e.t.Context(), id, name, want, consent, "owner"); err != nil {
		e.t.Fatal(err)
	}
	e.s.wg.Wait()
}

func TestCatalogPinsSigners(t *testing.T) {
	t.Parallel()
	for _, x := range Catalog() {
		if len(x.Signer) != 64 || strings.Trim(x.Signer, "0123456789abcdef") != "" || x.Warning < 1 || !strings.HasPrefix(x.Repo, "https://") || len(x.Packages) == 0 {
			t.Fatalf("%+v", x)
		}
	}
	cases := []struct {
		fixture, extra string
	}{
		{"microg-index-v2.json", MicroG},
		{"fdroid-index-v2.json", Aurora},
	}
	for _, c := range cases {
		t.Run(c.extra, func(t *testing.T) {
			f, err := os.Open("testdata/" + c.fixture)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			x, _ := Lookup(c.extra)
			wanted := map[string]bool{}
			for _, p := range x.Packages {
				wanted[p] = true
			}
			idx, err := appupdates.DecodeIndex(f, wanted)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range x.Packages {
				if _, ok := pick(idx[p], x.Signer); !ok {
					t.Fatalf("%s: no version by the pinned signer", p)
				}
			}
		})
	}
}

func TestInstallMicroG(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := e.device(true)
	if st := e.status(id, MicroG); st.State != StateAbsent {
		t.Fatalf("%+v", st)
	}
	e.request(id, MicroG, WantInstall, 1)
	st := e.status(id, MicroG)
	if st.State != StateInstalled || st.VersionCode != 252432036 || len(st.Problems) != 0 || st.Error != "" || st.Want != "" || st.Consent != 1 {
		t.Fatalf("%+v", st)
	}
	dev := e.state(id)
	if dev.System.Staged != 2 || dev.System.Boots < 3 {
		t.Fatalf("staged %d, boots %d", dev.System.Staged, dev.System.Boots)
	}
	for _, p := range []string{"com.google.android.gms", "com.android.vending"} {
		sp, ok := deviceapi.SystemPackages{Packages: dev.System.Packages}.Find(p)
		if !ok || sp.State != "active" || !sp.Privileged {
			t.Fatal(p, sp)
		}
		g, ok := dev.System.Signatures.Find(p)
		if !ok || !g.Chosen || !g.Granted {
			t.Fatal(p, g)
		}
	}
	if !dev.System.Signatures.Active {
		t.Fatal("override not active")
	}
	if a := dev.Access["com.google.android.gms"]; a.Battery != "unrestricted" {
		t.Fatalf("battery %+v", a)
	}
	if len(e.audit.rows) != 1 || e.audit.rows[0] != "owner extras-consent.microg.v1 "+id {
		t.Fatal(e.audit.rows)
	}
	boots := dev.System.Boots
	e.request(id, MicroG, WantInstall, 1)
	if dev := e.state(id); dev.System.Staged != 2 || dev.System.Boots != boots {
		t.Fatal("a second install must change nothing", dev.System.Staged, dev.System.Boots)
	}
}

func TestConsent(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := e.device(true)
	cases := []struct {
		name    string
		want    string
		consent int
		warning int
		err     error
	}{
		{"none", WantInstall, 0, 1, ErrConsent},
		{"future", WantUpdate, 2, 1, ErrConsent},
		{"stale", WantInstall, 1, 2, ErrConsent},
		{"unknown", WantInstall, 1, 1, ErrUnknown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e.s.cat[0].Warning = c.warning
			name := MicroG
			if errors.Is(c.err, ErrUnknown) {
				name = "playstore"
			}
			if err := e.s.Request(t.Context(), id, name, c.want, c.consent, "owner"); !errors.Is(err, c.err) {
				t.Fatal(err)
			}
		})
	}
	e.s.cat[0].Warning = 1
	if err := e.s.Check([]string{MicroG, MicroG}, map[string]int{MicroG: 1}); !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
	if err := e.s.Check([]string{MicroG, Aurora}, map[string]int{MicroG: 1}); !errors.Is(err, ErrConsent) {
		t.Fatal(err)
	}
	if err := e.s.Check([]string{MicroG, Aurora}, map[string]int{MicroG: 1, Aurora: 1}); err != nil {
		t.Fatal(err)
	}
	e.s.wg.Wait()
	if len(e.audit.rows) != 0 || e.state(id).System.Staged != 0 {
		t.Fatal(e.audit.rows)
	}
}

func TestSignerMismatchInstallsNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.microg.rewrite(func(_ string, v *rawVersion) { v.Manifest.Signer.SHA256 = []string{strings.Repeat("ab", 32)} })
	id := e.device(true)
	e.request(id, MicroG, WantInstall, 1)
	st := e.status(id, MicroG)
	if st.State != StateAbsent || st.Error != "signer" {
		t.Fatalf("%+v", st)
	}
	dev := e.state(id)
	if dev.System.Staged != 0 || dev.System.Signatures.Enabled || slices.ContainsFunc(e.microg.paths(), func(p string) bool { return strings.HasSuffix(p, ".apk") }) {
		t.Fatal("nothing may be downloaded or installed", e.microg.paths())
	}
}

func TestRetryAfterFailureReachesInstalled(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := e.device(true)
	e.s.o.Fleet = failingSignatures{e.m, e.p}
	e.request(id, MicroG, WantInstall, 1)
	st := e.status(id, MicroG)
	if st.Error != "signatures" || st.State != StateBroken || !slices.Contains(st.Problems, "signatureOff") {
		t.Fatalf("%+v", st)
	}
	e.s.o.Fleet = e.m
	if err := e.s.restart(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	e.request(id, MicroG, WantInstall, 1)
	st = e.status(id, MicroG)
	if st.State != StateInstalled || st.Error != "" {
		t.Fatalf("%+v", st)
	}
	if dev := e.state(id); dev.System.Staged != 2 {
		t.Fatal("the packages must not be staged again", dev.System.Staged)
	}
}

type failingSignatures struct {
	*fleet.Manager
	p *fake.Provider
}

func (f failingSignatures) Restart(ctx context.Context, id string) error {
	if err := f.Manager.Restart(ctx, id); err != nil {
		return err
	}
	if srv := f.p.Device(id); srv != nil {
		srv.Handle("signatures.set", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "internal"} })
	}
	return nil
}

func TestRemoveMicroG(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := e.device(true)
	e.request(id, MicroG, WantInstall, 1)
	e.request(id, MicroG, WantRemove, 0)
	st := e.status(id, MicroG)
	if st.State != StateAbsent || st.Error != "" {
		t.Fatalf("%+v", st)
	}
	dev := e.state(id)
	if len(dev.System.Packages) != 0 || dev.System.Signatures.Enabled || dev.System.Signatures.Active {
		t.Fatalf("%+v", dev.System)
	}
	if len(e.audit.rows) != 1 {
		t.Fatal("removing needs no consent row", e.audit.rows)
	}
}

func TestAuroraInstallAndUpdate(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := e.device(true)
	e.request(id, Aurora, WantInstall, 1)
	st := e.status(id, Aurora)
	if st.State != StateInstalled || st.VersionCode != 77 || st.Update != nil {
		t.Fatalf("%+v", st)
	}
	if e.state(id).System.Staged != 0 {
		t.Fatal("aurora is a normal app")
	}
	e.aurora.add("com.aurora.store", 80, strings.Repeat("ab", 32))
	e.aurora.add("com.aurora.store", 79, Catalog()[1].Signer)
	e.p.Device(id).Update(func(st *deviceapitest.State) {
		maps.Copy(st.System.APKs, e.aurora.apks)
	})
	e.s.mu.Lock()
	e.s.latest[Aurora].at = time.Time{}
	e.s.mu.Unlock()
	e.status(id, Aurora)
	st = e.status(id, Aurora)
	if st.Update == nil || st.Update.VersionCode != 79 {
		t.Fatalf("only the pinned signer's newest version: %+v", st)
	}
	e.request(id, Aurora, WantUpdate, 1)
	if st = e.status(id, Aurora); st.VersionCode != 79 || st.Update != nil || st.State != StateInstalled {
		t.Fatalf("%+v", st)
	}
}

func TestPendingUntilTheDeviceRuns(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := e.device(false)
	e.request(id, Aurora, WantInstall, 1)
	if st := e.status(id, Aurora); st.State != StatePending || st.Want != WantInstall {
		t.Fatalf("%+v", st)
	}
	if err := e.m.Start(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if err := e.s.waitReady(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	e.s.resume(t.Context())
	if st := e.status(id, Aurora); st.State != StateInstalled || st.Want != "" {
		t.Fatalf("%+v", st)
	}
}

func TestDescribeProblems(t *testing.T) {
	t.Parallel()
	x, _ := Lookup(MicroG)
	active := func(p string, priv bool) deviceapi.SystemPackage {
		return deviceapi.SystemPackage{Package: p, State: "active", Privileged: priv}
	}
	pkgs := map[string]deviceapi.Package{"com.google.android.gms": {Package: "com.google.android.gms", VersionCode: 5, System: true}, "com.android.vending": {Package: "com.android.vending", VersionCode: 3, System: true}}
	granted := deviceapi.SignatureState{Available: true, Enabled: true, Active: true, Packages: []deviceapi.SignaturePackage{{Package: "com.google.android.gms", Granted: true, Chosen: true}, {Package: "com.android.vending", Granted: true, Chosen: true}}}
	cases := []struct {
		name     string
		f        facts
		state    string
		problems []string
	}{
		{"installed", facts{pkgs: pkgs, sys: deviceapi.SystemPackages{Packages: []deviceapi.SystemPackage{active("com.google.android.gms", true), active("com.android.vending", true)}}, sig: granted}, StateInstalled, nil},
		{"user app", facts{pkgs: pkgs, sig: granted}, StateBroken, []string{"notSystem"}},
		{"override off", facts{pkgs: pkgs, sys: deviceapi.SystemPackages{Packages: []deviceapi.SystemPackage{active("com.google.android.gms", true), active("com.android.vending", true)}}, sig: deviceapi.SignatureState{Available: true}}, StateBroken, []string{"signatureOff"}},
		{"not privileged", facts{pkgs: pkgs, sys: deviceapi.SystemPackages{Packages: []deviceapi.SystemPackage{active("com.google.android.gms", false), active("com.android.vending", true)}}, sig: granted}, StateBroken, []string{"notPrivileged"}},
		{"staged", facts{pkgs: map[string]deviceapi.Package{}, sys: deviceapi.SystemPackages{Packages: []deviceapi.SystemPackage{{Package: "com.google.android.gms", State: "pending-install"}, {Package: "com.android.vending", State: "pending-install"}}}}, StateNeedsRestart, []string{"signatureOff"}},
		{"half", facts{pkgs: map[string]deviceapi.Package{"com.android.vending": pkgs["com.android.vending"]}, sys: deviceapi.SystemPackages{Packages: []deviceapi.SystemPackage{active("com.android.vending", true)}}, sig: granted}, StateBroken, []string{"missing", "notSystem"}},
		{"absent", facts{pkgs: map[string]deviceapi.Package{}}, StateAbsent, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := Status{Packages: []PackageState{}, Problems: []string{}}
			describe(&st, x, c.f)
			if st.State != c.state || strings.Join(st.Problems, ",") != strings.Join(c.problems, ",") {
				t.Fatalf("%s %v", st.State, st.Problems)
			}
		})
	}
	a, _ := Lookup(Aurora)
	st := Status{}
	describe(&st, a, facts{pkgs: map[string]deviceapi.Package{"com.aurora.store": {Package: "com.aurora.store", VersionCode: 77, Signers: []string{strings.Repeat("cd", 32)}}}})
	if st.State != StateBroken || !slices.Equal(st.Problems, []string{"signer"}) {
		t.Fatalf("%+v", st)
	}
}
