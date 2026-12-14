package extras

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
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
	mu      sync.Mutex
	doc     map[string]any
	files   map[string][]byte
	apks    map[string]deviceapi.Package
	gets    []string
	down    bool
	ghBase  string
	ghTag   string
	gmsCode int64
}

const (
	microgSpoofedSigner = "f0fd6c5b410f25cb25c3b53346c8972fae30f8ee7411df910480ad6b2d60db83"
	microgAndroidSigner = "4871ef537b081d9d6eae6aec353d7eac91df3a75c8485b3a3b6ffa49ce06c334"
)

func onDevice(signers []string) []string {
	return slices.Clone(signers)
}

func loadGitHubServicesRepo(t *testing.T, baseURL string) *repo {
	t.Helper()
	r := &repo{
		files:   map[string][]byte{},
		apks:    map[string]deviceapi.Package{},
		ghBase:  baseURL,
		ghTag:   "0.3.18.252432",
		gmsCode: 252432036,
	}
	r.rebuildGitHub()
	return r
}

func (r *repo) rebuildGitHub() {
	gms := apkBytes("com.google.android.gms", r.gmsCode)
	vending := apkBytes("com.android.vending", 84022636)
	r.apks[digest(gms)] = deviceapi.Package{Package: "com.google.android.gms", VersionCode: r.gmsCode, VersionName: r.ghTag, Signers: []string{microgAndroidSigner}}
	r.apks[digest(vending)] = deviceapi.Package{Package: "com.android.vending", VersionCode: 84022636, VersionName: "0.3.18.40226", Signers: []string{microgAndroidSigner}}
	metaBytes, _ := json.Marshal(map[string]any{
		"version": r.ghTag,
		"arch":    "x86_64",
		"packages": []map[string]any{
			{"package": "com.google.android.gms", "file": "gms-" + r.ghTag + "-x86_64.apk", "versionCode": r.gmsCode, "versionName": r.ghTag, "size": len(gms), "sha256": digest(gms)},
			{"package": "com.android.vending", "file": "vending-" + r.ghTag + "-x86_64.apk", "versionCode": 84022636, "versionName": "0.3.18.40226", "size": len(vending), "sha256": digest(vending)},
		},
	})
	sums := digest(gms) + "  gms-" + r.ghTag + "-x86_64.apk\n" +
		digest(vending) + "  vending-" + r.ghTag + "-x86_64.apk\n" +
		digest(metaBytes) + "  metadata-x86_64.json\n"
	r.files["/SHA256SUMS-x86_64.txt"] = []byte(sums)
	r.files["/metadata-x86_64.json"] = metaBytes
	r.files["/gms-"+r.ghTag+"-x86_64.apk"] = gms
	r.files["/vending-"+r.ghTag+"-x86_64.apk"] = vending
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
			r.apks[digest(body)] = deviceapi.Package{Package: name, VersionCode: v.Manifest.VersionCode, VersionName: v.Manifest.VersionName, Signers: onDevice(v.Manifest.Signer.SHA256)}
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
	r.apks[digest(body)] = deviceapi.Package{Package: pkg, VersionCode: code, VersionName: "v" + strconv.FormatInt(code, 10), Signers: onDevice([]string{signer})}
}

func (r *repo) count(path string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, p := range r.gets {
		if p == path {
			n++
		}
	}
	return n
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
	if r.down {
		http.Error(w, "down", http.StatusServiceUnavailable)
		return
	}
	index, _ := json.Marshal(r.doc)
	switch req.URL.Path {
	case "/repos/popcan-app/services/releases":
		if r.ghTag == "" {
			http.NotFound(w, req)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"tag_name": r.ghTag,
			"assets": []map[string]any{
				{"name": "SHA256SUMS-x86_64.txt", "size": len(r.files["/SHA256SUMS-x86_64.txt"]), "browser_download_url": r.ghBase + "/dl/SHA256SUMS-x86_64.txt"},
				{"name": "metadata-x86_64.json", "size": len(r.files["/metadata-x86_64.json"]), "browser_download_url": r.ghBase + "/dl/metadata-x86_64.json"},
				{"name": "gms-" + r.ghTag + "-x86_64.apk", "size": len(r.files["/gms-"+r.ghTag+"-x86_64.apk"]), "browser_download_url": r.ghBase + "/dl/gms-" + r.ghTag + "-x86_64.apk"},
				{"name": "vending-" + r.ghTag + "-x86_64.apk", "size": len(r.files["/vending-"+r.ghTag+"-x86_64.apk"]), "browser_download_url": r.ghBase + "/dl/vending-" + r.ghTag + "-x86_64.apk"},
			},
		}})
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
	skew   atomic.Int64

	mu      sync.Mutex
	backups []string
}

func deviceState(apks ...map[string]deviceapi.Package) deviceapitest.State {
	st := deviceapitest.Default()
	st.Features = append(st.Features, deviceapi.FeatureSystemPackages, deviceapi.FeatureSignatures, deviceapi.FeatureAppAccess, deviceapi.FeaturePackageSigners,
		deviceapi.FeaturePermissionPolicy, deviceapi.FeatureLinkSelection)
	off := false
	st.Access = map[string]deviceapi.AppAccess{"com.aurora.store": {
		Package: "com.aurora.store", Battery: "optimized", BackgroundData: true, OpenLinks: true, InstallUnknownRequested: true,
		AllFiles: &off, AllFilesRequested: true, VerifiedDomains: []string{}, Domains: []string{"market.android.com", "play.google.com"},
	}}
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
	e := &env{t: t, aurora: loadRepo(t, "fdroid-index-v2.json"), audit: &recorder{}}
	mux := http.NewServeMux()
	srv := httptest.NewTLSServer(mux)
	e.microg = loadGitHubServicesRepo(t, srv.URL+"/microg")
	mux.Handle("/repos/", http.HandlerFunc(e.microg.serve))
	mux.Handle("/microg/dl/", http.StripPrefix("/microg/dl", http.HandlerFunc(e.microg.serve)))
	mux.Handle("/fdroid/", http.StripPrefix("/fdroid", http.HandlerFunc(e.aurora.serve)))
	e.p = fake.New(func() time.Time { return time.Unix(1_700_000_000, 0) })
	e.p.SetInitial(func() deviceapitest.State { return deviceState(e.microg.apks, e.aurora.apks) })
	e.m = fleet.New(fleet.Options{Provider: e.p, Queries: st.Q, Now: func() time.Time { return time.Now().Add(time.Duration(e.skew.Load())) }})
	repos := appupdates.New(st.Q, srv.Client(), time.Now, func(context.Context) ([]deviceapi.Package, error) { return nil, nil })
	repos.Arch = "x86_64"
	e.s = New(Options{Fleet: e.m, Repos: repos, Queries: st.Q, Audit: e.audit, ReadyWait: 10 * time.Second, ReadyPoll: 10 * time.Millisecond, BeforeUpdate: func(_ context.Context, what string) error {
		e.mu.Lock()
		e.backups = append(e.backups, what)
		e.mu.Unlock()
		return nil
	}})
	for i := range e.s.cat {
		switch e.s.cat[i].Name {
		case MicroG:
			e.s.cat[i].Repo = srv.URL + "/github/popcan-app/services"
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

func (e *env) device(start bool) {
	e.t.Helper()
	if _, err := e.m.Get(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
	if start {
		if err := e.m.Start(e.t.Context()); err != nil {
			e.t.Fatal(err)
		}
		if err := e.s.waitReady(e.t.Context()); err != nil {
			e.t.Fatal(err)
		}
	}
}

func (e *env) state() deviceapitest.State {
	e.t.Helper()
	srv := e.p.Device(fleet.PhoneID)
	if srv == nil {
		e.t.Fatal("device not running")
	}
	return srv.State()
}

func (e *env) status(name string) Status {
	e.t.Helper()
	e.s.wg.Wait()
	list, err := e.s.Statuses(e.t.Context())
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

func (e *env) request(name, want string, consent int) {
	e.t.Helper()
	if err := e.s.Request(e.t.Context(), name, want, consent, "owner"); err != nil {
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
	f, err := os.Open("testdata/fdroid-index-v2.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	x, _ := Lookup(Aurora)
	idx, err := appupdates.DecodeIndex(f, map[string]bool{x.Packages[0]: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := pick(idx[x.Packages[0]], x); !ok {
		t.Fatalf("%s: no version by the pinned signer", x.Packages[0])
	}
}

func TestInstallMicroG(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.device(true)
	if st := e.status(MicroG); st.State != StateAbsent {
		t.Fatalf("%+v", st)
	}
	e.request(MicroG, WantInstall, 1)
	st := e.status(MicroG)
	if st.State != StateInstalled || st.VersionCode != 252432036 || len(st.Problems) != 0 || st.Error != "" || st.Want != "" || st.Consent != 1 {
		t.Fatalf("%+v", st)
	}
	dev := e.state()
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
	if len(e.audit.rows) != 1 || e.audit.rows[0] != "owner extras-consent.microg.v1 "+fleet.PhoneID {
		t.Fatal(e.audit.rows)
	}
	boots := dev.System.Boots
	e.request(MicroG, WantInstall, 1)
	if dev := e.state(); dev.System.Staged != 2 || dev.System.Boots != boots {
		t.Fatal("a second install must change nothing", dev.System.Staged, dev.System.Boots)
	}
}

func TestConsent(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.device(true)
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
			if err := e.s.Request(t.Context(), name, c.want, c.consent, "owner"); !errors.Is(err, c.err) {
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
	if len(e.audit.rows) != 0 || e.state().System.Staged != 0 {
		t.Fatal(e.audit.rows)
	}
}

func TestSignerMismatchInstallsNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.aurora.rewrite(func(_ string, v *rawVersion) { v.Manifest.Signer.SHA256 = []string{strings.Repeat("ab", 32)} })
	e.device(true)
	e.request(Aurora, WantInstall, 1)
	st := e.status(Aurora)
	if st.State != StateAbsent || st.Error != "sourceSigner" {
		t.Fatalf("%+v", st)
	}
	dev := e.state()
	if slices.ContainsFunc(e.aurora.paths(), func(p string) bool { return strings.HasSuffix(p, ".apk") }) ||
		slices.ContainsFunc(dev.Packages, func(p deviceapi.Package) bool { return p.Package == "com.aurora.store" }) {
		t.Fatal("nothing may be downloaded or installed", e.aurora.paths())
	}
}

func TestRetryAfterFailureReachesInstalled(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.device(true)
	e.s.o.Fleet = failingSignatures{e.m, e.p}
	e.request(MicroG, WantInstall, 1)
	st := e.status(MicroG)
	if st.Error != "signatures" || st.State != StateBroken || !slices.Contains(st.Problems, "signatureOff") {
		t.Fatalf("%+v", st)
	}
	e.s.o.Fleet = e.m
	if err := e.s.restart(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.request(MicroG, WantInstall, 1)
	st = e.status(MicroG)
	if st.State != StateInstalled || st.Error != "" {
		t.Fatalf("%+v", st)
	}
	if dev := e.state(); dev.System.Staged != 2 {
		t.Fatal("the packages must not be staged again", dev.System.Staged)
	}
}

type failingSignatures struct {
	*fleet.Manager
	p *fake.Provider
}

func (f failingSignatures) Restart(ctx context.Context) error {
	if err := f.Manager.Restart(ctx); err != nil {
		return err
	}
	if srv := f.p.Device(fleet.PhoneID); srv != nil {
		srv.Handle("signatures.set", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "internal"} })
	}
	return nil
}

func TestRemoveMicroG(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.device(true)
	e.request(MicroG, WantInstall, 1)
	e.request(MicroG, WantRemove, 0)
	st := e.status(MicroG)
	if st.State != StateAbsent || st.Error != "" {
		t.Fatalf("%+v", st)
	}
	dev := e.state()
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
	e.device(true)
	e.request(Aurora, WantInstall, 1)
	st := e.status(Aurora)
	if st.State != StateInstalled || st.VersionCode != 77 || st.Update != nil {
		t.Fatalf("%+v", st)
	}
	if e.state().System.Staged != 0 {
		t.Fatal("aurora is a normal app")
	}
	e.aurora.add("com.aurora.store", 80, strings.Repeat("ab", 32))
	e.aurora.add("com.aurora.store", 79, Catalog()[1].Signer)
	e.p.Device(fleet.PhoneID).Update(func(st *deviceapitest.State) {
		maps.Copy(st.System.APKs, e.aurora.apks)
	})
	e.s.mu.Lock()
	e.s.latest[Aurora].at = time.Time{}
	e.s.mu.Unlock()
	e.status(Aurora)
	st = e.status(Aurora)
	if st.Update == nil || st.Update.VersionCode != 79 {
		t.Fatalf("only the pinned signer's newest version: %+v", st)
	}
	fetched := e.aurora.count("/entry.json")
	e.request(Aurora, WantUpdate, 1)
	if st = e.status(Aurora); st.VersionCode != 79 || st.Update != nil || st.State != StateInstalled {
		t.Fatalf("%+v", st)
	}
	if e.aurora.count("/entry.json") != fetched {
		t.Fatal("an update within the index's freshness reuses the checked index")
	}
	if !slices.Equal(e.backups, []string{"app:com.aurora.store"}) {
		t.Fatal("an update over the installed app backs up first", e.backups)
	}
}

func TestBackupFailureUpdatesNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.device(true)
	e.request(Aurora, WantInstall, 1)
	if len(e.backups) != 0 {
		t.Fatal("a first install needs no backup", e.backups)
	}
	e.aurora.add("com.aurora.store", 79, Catalog()[1].Signer)
	e.p.Device(fleet.PhoneID).Update(func(st *deviceapitest.State) { maps.Copy(st.System.APKs, e.aurora.apks) })
	e.s.forget(Aurora)
	e.s.o.BeforeUpdate = func(context.Context, string) error { return errors.New("disk full") }
	e.request(Aurora, WantUpdate, 1)
	if st := e.status(Aurora); st.VersionCode != 77 || st.Error != "backup" {
		t.Fatalf("%+v", st)
	}
}

func TestApkSignerIsChecked(t *testing.T) {
	t.Parallel()
	other := strings.Repeat("ef", 32)
	cases := []struct {
		name, extra, pkg, signer string
		features                 bool
		code                     string
	}{
		{"microg", MicroG, "com.google.android.gms", other, true, "signer"},
		{"microg by the spoofed signer", MicroG, "com.google.android.gms", microgSpoofedSigner, true, "signer"},
		{"aurora", Aurora, "com.aurora.store", other, true, "signer"},
		{"no signers on the device", Aurora, "com.aurora.store", other, false, "unsupported"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			log := &lockedBuffer{}
			e.s.o.Log = slog.New(slog.NewTextHandler(log, nil))
			for _, r := range []*repo{e.microg, e.aurora} {
				for sum, p := range r.apks {
					if p.Package == c.pkg {
						p.Signers = []string{c.signer}
						r.apks[sum] = p
					}
				}
			}
			if !c.features {
				e.p.SetInitial(func() deviceapitest.State {
					st := deviceState(e.microg.apks, e.aurora.apks)
					st.Features = slices.DeleteFunc(st.Features, func(f string) bool { return f == deviceapi.FeaturePackageSigners })
					return st
				})
			}
			e.device(true)
			e.request(c.extra, WantInstall, 1)
			if st := e.status(c.extra); st.Error != c.code || st.State != StateAbsent {
				t.Fatalf("%+v", st)
			}
			dev := e.state()
			if dev.System.Staged != 0 || dev.System.Signatures.Enabled || slices.ContainsFunc(dev.Packages, func(p deviceapi.Package) bool { return p.Package == c.pkg }) {
				t.Fatal("nothing may be installed")
			}
			if c.features {
				if ups, err := e.uploads(); err != nil || len(ups) != 0 {
					t.Fatal("the refused upload is discarded", ups, err)
				}
				if l := log.String(); !strings.Contains(l, "code=signer") || !strings.Contains(l, c.signer) {
					t.Fatal("the log names the signer the device saw:", l)
				}
			}
		})
	}
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestMicroGReleaseAndSpoofedSignersDiffer(t *testing.T) {
	t.Parallel()
	x, _ := Lookup(MicroG)
	if x.Signer != microgAndroidSigner || x.Spoofed != microgSpoofedSigner || x.Repo != "https://github.com/popcan-app/services" {
		t.Fatalf("%+v", x)
	}
	e := newEnv(t)
	for _, p := range e.microg.apks {
		if slices.Contains(x.Packages, p.Package) && !slices.Equal(p.Signers, []string{microgAndroidSigner}) {
			t.Fatalf("the device must report the certificate's own digest: %+v", p)
		}
	}
	e.device(true)
	e.request(MicroG, WantInstall, 1)
	st := e.status(MicroG)
	if st.State != StateInstalled || st.Error != "" || len(st.Problems) != 0 {
		t.Fatalf("%+v", st)
	}
}

func TestPickAcceptsPopcanServicesRelease(t *testing.T) {
	t.Parallel()
	x, _ := Lookup(MicroG)
	vs := []appupdates.Version{
		{VersionCode: 252432036},
	}
	if v, ok := pick(vs, x); !ok || v.VersionCode != 252432036 {
		t.Fatal(v, ok)
	}
}

func (e *env) uploads() ([]deviceapi.UploadEntry, error) {
	var out []deviceapi.UploadEntry
	err := e.m.Do(e.t.Context(), func(c *deviceapi.Client) error {
		var err error
		out, err = c.Uploads(e.t.Context())
		return err
	})
	return out, err
}

type blockingUpload struct {
	*fleet.Manager
	started chan struct{}
	release chan struct{}
}

func (b blockingUpload) Upload(ctx context.Context, h deviceapi.UploadHeader, body io.Reader) (deviceapi.UploadResult, error) {
	select {
	case b.started <- struct{}{}:
	default:
	}
	<-b.release
	return b.Manager.Upload(ctx, h, body)
}

func TestRequestDuringAJobIsKept(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.device(true)
	b := blockingUpload{e.m, make(chan struct{}, 1), make(chan struct{})}
	e.s.o.Fleet = b
	if err := e.s.Request(t.Context(), MicroG, WantInstall, 1, "owner"); err != nil {
		t.Fatal(err)
	}
	<-b.started
	if err := e.s.Request(t.Context(), MicroG, WantRemove, 0, "owner"); err != nil {
		t.Fatal(err)
	}
	close(b.release)
	e.s.wg.Wait()
	st := e.status(MicroG)
	if st.State != StateAbsent || st.Want != "" || st.Error != "" {
		t.Fatalf("the remove asked during the install must run: %+v", st)
	}
	if dev := e.state(); dev.System.Staged != 2 || len(dev.System.Packages) != 0 || dev.System.Signatures.Enabled {
		t.Fatalf("%+v", dev.System)
	}
}

func TestWakeWindowWaitsForAJob(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	e.device(true)
	if err := e.m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.SetPrefs(ctx, fleet.PrefsPatch{Mode: new(fleet.ModeEco), WakeForPush: new(fleet.WakeEvery15), WakeMinutes: new(1)}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Get(ctx); err != nil {
		t.Fatal(err)
	}
	e.m.WakeForPush(ctx, nil)
	e.skew.Add(int64(16 * time.Minute))
	e.m.WakeForPush(ctx, nil)
	if err := e.s.waitReady(ctx); err != nil {
		t.Fatal(err)
	}
	e.m.WakeForPush(ctx, nil)
	if !e.m.WakeStatus().Active {
		t.Fatal("no wake window")
	}
	b := blockingUpload{e.m, make(chan struct{}, 1), make(chan struct{})}
	e.s.o.Fleet = b
	if err := e.s.Request(ctx, MicroG, WantInstall, 1, "owner"); err != nil {
		t.Fatal(err)
	}
	<-b.started
	e.skew.Add(int64(5 * time.Minute))
	e.m.WakeForPush(ctx, nil)
	if d, err := e.m.Get(ctx); err != nil || d.State != devices.Running {
		t.Fatalf("the wake window stopped the device during a job: %+v %v", d, err)
	}
	close(b.release)
	e.s.wg.Wait()
	if st := e.status(MicroG); st.State != StateInstalled || st.Want != "" {
		t.Fatalf("%+v", st)
	}
	e.m.WakeForPush(ctx, nil)
	if d, err := e.m.Get(ctx); err != nil || d.State != devices.Stopped {
		t.Fatalf("the window must close once the job ends: %+v %v", d, err)
	}
}

func TestStaleChosenPackages(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	stale := deviceapi.SignaturePackage{Package: "com.example.gone", Requested: true, Declared: true, Chosen: true, Granted: true}
	e.p.SetInitial(func() deviceapitest.State {
		st := deviceState(e.microg.apks, e.aurora.apks)
		st.System.Signatures.Packages = []deviceapi.SignaturePackage{stale}
		return st
	})
	e.device(true)
	e.request(MicroG, WantInstall, 1)
	if st := e.status(MicroG); st.State != StateInstalled || st.Error != "" {
		t.Fatalf("an uninstalled app chosen before must not block the override: %+v", st)
	}
	e.request(MicroG, WantRemove, 0)
	if st := e.status(MicroG); st.State != StateAbsent || st.Error != "" {
		t.Fatalf("%+v", st)
	}
	if sig := e.state().System.Signatures; sig.Enabled {
		t.Fatal("only uninstalled apps were left, so the override goes off", sig)
	}
}

func TestDeviceErrorsEndTheRequest(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.device(true)
	e.p.Device(fleet.PhoneID).Handle("packages.system.list", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "internal"} })
	e.request(MicroG, WantInstall, 1)
	if st := e.status(MicroG); st.Error != "failed" || st.Want != "" {
		t.Fatalf("%+v", st)
	}
	if n := e.microg.count("/repos/popcan-app/services/releases"); n > 1 {
		t.Fatal("the index is fetched at most once, by the status check", n)
	}
}

type failingAudit struct{}

func (failingAudit) Record(context.Context, string, string, string, int) error {
	return errors.New("audit down")
}

func TestConsentNotRecordedKeepsNoRequest(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.device(false)
	e.s.o.Audit = failingAudit{}
	if err := e.s.Request(t.Context(), Aurora, WantInstall, 1, "owner"); err == nil {
		t.Fatal("want an error")
	}
	if st := e.status(Aurora); st.Want != "" || st.State == StatePending {
		t.Fatalf("%+v", st)
	}
}

func TestPendingUntilTheDeviceRuns(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.device(false)
	e.request(Aurora, WantInstall, 1)
	if st := e.status(Aurora); st.State != StatePending || st.Want != WantInstall {
		t.Fatalf("%+v", st)
	}
	if err := e.m.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := e.s.waitReady(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.s.resume(t.Context())
	if st := e.status(Aurora); st.State != StateInstalled || st.Want != "" {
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
	signed := func(signer string) map[string]deviceapi.Package {
		out := map[string]deviceapi.Package{}
		for k, p := range pkgs {
			p.Signers = []string{signer}
			out[k] = p
		}
		return out
	}
	granted := deviceapi.SignatureState{Available: true, Enabled: true, Active: true, Packages: []deviceapi.SignaturePackage{{Package: "com.google.android.gms", Granted: true, Chosen: true}, {Package: "com.android.vending", Granted: true, Chosen: true}}}
	inactive := granted
	inactive.Active, inactive.RestartRequired = false, true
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
		{"android signer", facts{pkgs: signed(x.Signer), sys: deviceapi.SystemPackages{Packages: []deviceapi.SystemPackage{active("com.google.android.gms", true), active("com.android.vending", true)}}, sig: granted}, StateInstalled, nil},
		{"spoofed signer while overridden", facts{pkgs: signed(microgSpoofedSigner), sys: deviceapi.SystemPackages{Packages: []deviceapi.SystemPackage{active("com.google.android.gms", true), active("com.android.vending", true)}}, sig: granted}, StateInstalled, nil},
		{"spoofed signer not overridden", facts{pkgs: signed(microgSpoofedSigner), sys: deviceapi.SystemPackages{Packages: []deviceapi.SystemPackage{active("com.google.android.gms", true), active("com.android.vending", true)}}, sig: inactive}, StateNeedsRestart, []string{"signer"}},
		{"another signer while overridden", facts{pkgs: signed(strings.Repeat("ab", 32)), sys: deviceapi.SystemPackages{Packages: []deviceapi.SystemPackage{active("com.google.android.gms", true), active("com.android.vending", true)}}, sig: granted}, StateBroken, []string{"signer"}},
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
	st = Status{}
	auroraSpoofed := deviceapi.SignatureState{Available: true, Enabled: true, Active: true, Packages: []deviceapi.SignaturePackage{{Package: "com.aurora.store", Granted: true, Chosen: true}}}
	describe(&st, a, facts{pkgs: map[string]deviceapi.Package{"com.aurora.store": {Package: "com.aurora.store", VersionCode: 77, Signers: []string{microgSpoofedSigner}}}, sig: auroraSpoofed})
	if st.State != StateBroken || !slices.Equal(st.Problems, []string{"signer"}) {
		t.Fatalf("aurora accepted microG's spoofed signer: %+v", st)
	}
	st = Status{}
	describe(&st, a, facts{pkgs: map[string]deviceapi.Package{"com.aurora.store": {Package: "com.aurora.store", VersionCode: 77, Signers: []string{a.Signer}}}})
	if st.State != StateInstalled || len(st.Problems) != 0 {
		t.Fatalf("%+v", st)
	}
}

func TestSigners(t *testing.T) {
	t.Parallel()
	other := strings.Repeat("ab", 32)
	for _, c := range []struct {
		pkg        string
		reported   []string
		overridden bool
		want       []string
	}{
		{"com.google.android.gms", []string{microgSpoofedSigner}, true, []string{microgAndroidSigner}},
		{"com.android.vending", []string{microgSpoofedSigner}, true, []string{microgAndroidSigner}},
		{"com.google.android.gms", []string{microgAndroidSigner}, true, []string{microgAndroidSigner}},
		{"com.google.android.gms", []string{microgAndroidSigner, microgSpoofedSigner}, true, []string{microgAndroidSigner}},
		{"com.google.android.gms", []string{microgSpoofedSigner}, false, []string{microgSpoofedSigner}},
		{"com.google.android.gms", []string{microgAndroidSigner}, false, []string{microgAndroidSigner}},
		{"com.google.android.gms", []string{other}, true, []string{other}},
		{"com.google.android.gms", nil, true, nil},
		{"com.aurora.store", []string{microgSpoofedSigner}, true, []string{microgSpoofedSigner}},
		{"com.example.app", []string{microgSpoofedSigner}, true, []string{microgSpoofedSigner}},
	} {
		if got := Signers(c.pkg, c.reported, c.overridden); !slices.Equal(got, c.want) {
			t.Errorf("%s %v overridden=%v: %v, want %v", c.pkg, c.reported, c.overridden, got, c.want)
		}
	}
	if !Spoofs("com.google.android.gms") || !Spoofs("com.android.vending") || Spoofs("com.aurora.store") {
		t.Fatal("Spoofs")
	}
}

func TestAuroraAccess(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.device(true)
	e.request(Aurora, WantInstall, 1)
	granted := func() deviceapi.AppAccess {
		t.Helper()
		a := e.state().Access["com.aurora.store"]
		if !a.InstallUnknown || a.AllFiles == nil || !*a.AllFiles || a.Links == nil || !*a.Links || !slices.Equal(a.SelectedDomains, []string{"market.android.com", "play.google.com"}) {
			t.Fatalf("access %+v", a)
		}
		return a
	}
	if st := e.status(Aurora); st.State != StateInstalled || len(st.Problems) != 0 {
		t.Fatalf("%+v", st)
	}
	granted()

	off := false
	e.p.Device(fleet.PhoneID).Update(func(st *deviceapitest.State) {
		a := st.Access["com.aurora.store"]
		a.AllFiles, a.SelectedDomains, a.Links = &off, []string{}, &off
		st.Access["com.aurora.store"] = a
	})
	if st := e.status(Aurora); st.State != StateBroken || !slices.Equal(st.Problems, []string{"access"}) {
		t.Fatalf("lost access: %+v", st)
	}
	e.aurora.mu.Lock()
	e.aurora.down = true
	e.aurora.mu.Unlock()
	e.s.forget(Aurora)
	e.request(Aurora, WantInstall, 1)
	if st := e.status(Aurora); st.State != StateInstalled || len(st.Problems) != 0 || st.Error != "" {
		t.Fatalf("repaired without the index: %+v", st)
	}
	granted()

	for _, name := range []string{"allFiles", "openLinks"} {
		if err := e.s.o.Queries.AppAccessChoiceSet(t.Context(), db.AppAccessChoiceSetParams{DeviceID: fleet.PhoneID, Package: "com.aurora.store", Name: name, Value: "false", At: 1}); err != nil {
			t.Fatal(err)
		}
	}
	e.p.Device(fleet.PhoneID).Update(func(st *deviceapitest.State) {
		a := st.Access["com.aurora.store"]
		a.AllFiles, a.SelectedDomains, a.OpenLinks, a.Links = &off, []string{}, false, &off
		st.Access["com.aurora.store"] = a
	})
	if st := e.status(Aurora); st.State != StateInstalled || len(st.Problems) != 0 {
		t.Fatalf("the owner's choices: %+v", st)
	}
	e.request(Aurora, WantInstall, 1)
	if a := e.state().Access["com.aurora.store"]; *a.AllFiles || a.OpenLinks || len(a.SelectedDomains) != 0 {
		t.Fatalf("the owner's choices were overridden: %+v", a)
	}
}

func TestMissingAccess(t *testing.T) {
	t.Parallel()
	on, off := true, false
	aurora := Access{InstallUnknown: true, AllFiles: true, Links: true}
	base := deviceapi.AppAccess{Battery: "optimized", InstallUnknownRequested: true, AllFiles: &off, AllFilesRequested: true, Links: &off, Domains: []string{"play.google.com"}}
	all := []deviceapi.AppAccessSet{{InstallUnknown: &on}, {AllFiles: &on}, {Links: &on}}
	old := base
	old.AllFiles, old.Links, old.Domains = nil, nil, nil
	done := base
	done.InstallUnknown, done.AllFiles, done.Links = true, &on, &on
	unrequested := base
	unrequested.InstallUnknownRequested, unrequested.AllFilesRequested, unrequested.Domains = false, false, nil
	for _, c := range []struct {
		name   string
		want   Access
		a      deviceapi.AppAccess
		chosen map[string]string
		out    []deviceapi.AppAccessSet
	}{
		{"everything", aurora, base, nil, all},
		{"granted", aurora, done, nil, nil},
		{"image without the features", aurora, old, nil, []deviceapi.AppAccessSet{{InstallUnknown: &on}}},
		{"not requested", aurora, unrequested, nil, nil},
		{"owner's choices", aurora, base, map[string]string{"installUnknown": "false", "allFiles": "true", "links": "true"}, nil},
		{"links off by the owner", aurora, base, map[string]string{"openLinks": "false"}, all[:2]},
		{"battery", Access{Battery: "unrestricted"}, base, nil, []deviceapi.AppAccessSet{{Battery: "unrestricted"}}},
		{"battery chosen", Access{Battery: "unrestricted"}, base, map[string]string{"battery": "optimized"}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, _ := json.Marshal(missing(c.want, c.a, c.chosen))
			want, _ := json.Marshal(c.out)
			if string(got) != string(want) {
				t.Fatalf("%s, want %s", got, want)
			}
		})
	}
}
