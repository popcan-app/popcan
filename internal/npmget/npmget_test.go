package npmget_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/npmget"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

var now = time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)

type version struct {
	manifest map[string]any
	files    map[string]string
	links    map[string]string
	age      time.Duration
	tamper   bool
}

type registry struct {
	t    *testing.T
	srv  *httptest.Server
	mu   sync.Mutex
	pkgs map[string]map[string]*version
	hits []string
	down bool
	as   map[string]string
}

func newRegistry(t *testing.T) *registry {
	r := &registry{t: t, pkgs: map[string]map[string]*version{}, as: map[string]string{}}
	r.srv = httptest.NewTLSServer(http.HandlerFunc(r.serve))
	t.Cleanup(r.srv.Close)
	return r
}

func (r *registry) add(name, ver string, deps map[string]string, change ...func(*version)) *version {
	v := &version{manifest: map[string]any{"license": "MIT"}, files: map[string]string{"package.json": fmt.Sprintf(`{"name":%q,"version":%q,"main":"index.js"}`, name, ver), "index.js": "module.exports = " + strconvQuote(name+"@"+ver)}, age: 30 * 24 * time.Hour}
	if len(deps) > 0 {
		v.manifest["dependencies"] = deps
	}
	for _, c := range change {
		c(v)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pkgs[name] == nil {
		r.pkgs[name] = map[string]*version{}
	}
	r.pkgs[name][ver] = v
	return v
}

func strconvQuote(s string) string { b, _ := json.Marshal(s); return string(b) }

func (r *registry) tarball(name string, v *version) []byte {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for _, p := range slices.Sorted(maps.Keys(v.files)) {
		_ = tw.WriteHeader(&tar.Header{Name: "package/" + p, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(v.files[p]))})
		_, _ = tw.Write([]byte(v.files[p]))
	}
	for p, to := range v.links {
		_ = tw.WriteHeader(&tar.Header{Name: "package/" + p, Typeflag: tar.TypeSymlink, Linkname: to})
	}
	_ = tw.Close()
	_ = zw.Close()
	return buf.Bytes()
}

func base(name string) string { return name[strings.LastIndexByte(name, '/')+1:] }

func (r *registry) serve(w http.ResponseWriter, q *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hits = append(r.hits, q.URL.EscapedPath())
	if r.down {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	p := strings.Replace(strings.TrimPrefix(q.URL.EscapedPath(), "/"), "%2f", "/", 1)
	if name, file, ok := strings.Cut(p, "/-/"); ok {
		for ver, v := range r.pkgs[name] {
			if file == base(name)+"-"+ver+".tgz" {
				b := r.tarball(name, v)
				if v.tamper {
					b = append(b, 0)
				}
				_, _ = w.Write(b)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
		return
	}
	vs, ok := r.pkgs[p]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	doc := map[string]any{"name": p, "readme": "a long readme", "versions": map[string]any{}, "time": map[string]string{"created": "2020-01-01T00:00:00Z"}}
	if as, ok := r.as[p]; ok {
		doc["name"] = as
	}
	for ver, v := range vs {
		sum := sha512.Sum512(r.tarball(p, v))
		m := map[string]any{"name": p, "version": ver, "dist": map[string]any{"tarball": r.srv.URL + "/" + p + "/-/" + base(p) + "-" + ver + ".tgz", "integrity": "sha512-" + base64.StdEncoding.EncodeToString(sum[:])}}
		maps.Copy(m, v.manifest)
		doc["versions"].(map[string]any)[ver] = m
		doc["time"].(map[string]string)[ver] = now.Add(-v.age).Format(time.RFC3339)
	}
	_ = json.NewEncoder(w).Encode(doc)
}

func (r *registry) taken() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.hits
	r.hits = nil
	return out
}

type bundler struct {
	mu    sync.Mutex
	calls []map[string][]byte
	err   error
}

func (b *bundler) Bundle(_ context.Context, imports []string, files map[string][]byte) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, files)
	if b.err != nil {
		return "", b.err
	}
	return "export default " + strconvQuote(strings.Join(imports, ",")+":"+strings.Join(slices.Sorted(maps.Keys(files)), ",")), nil
}

type env struct {
	reg *registry
	b   *bundler
	svc *npmget.Service
	dir string
	q   *db.Queries
}

func newEnv(t *testing.T, cache int64) env {
	t.Helper()
	st, err := store.Open(t.Context(), storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	reg := newRegistry(t)
	b := &bundler{}
	dir := filepath.Join(t.TempDir(), "npm")
	var clock sync.Mutex
	tick := now
	svc := npmget.New(npmget.Options{
		Dir: dir, Q: st.Q, Bundler: b, Client: reg.srv.Client(), Cache: cache,
		Now: func() time.Time {
			clock.Lock()
			defer clock.Unlock()
			tick = tick.Add(time.Second)
			return tick
		},
		Registry: func(context.Context) string { return reg.srv.URL },
	})
	return env{reg: reg, b: b, svc: svc, dir: dir, q: st.Q}
}

func TestPackagesNeedNoSwitch(t *testing.T) {
	e := newEnv(t, 0)
	e.reg.add("a", "1.0.0", nil)
	if _, err := e.svc.Get(t.Context(), npmget.Pins{"a": "1.0.0"}); err != nil {
		t.Fatal(err)
	}
}

func TestCachedNeverReachesTheRegistryOrTheBundler(t *testing.T) {
	e := newEnv(t, 0)
	e.reg.add("a", "1.0.0", nil)
	pins := npmget.Pins{"a": "1.0.0"}
	if _, err := e.svc.Cached(t.Context(), pins); !errors.Is(err, npmget.ErrNotReady) || !errors.Is(err, scripthost.ErrUnavailable) {
		t.Fatalf("a bundle never made: %v", err)
	}
	if hits := e.reg.taken(); len(hits) != 0 || len(e.b.calls) != 0 {
		t.Fatalf("Cached reached out: %v, %d bundles", hits, len(e.b.calls))
	}
	made, err := e.svc.Get(t.Context(), pins)
	if err != nil {
		t.Fatal(err)
	}
	e.reg.taken()
	got, err := e.svc.Cached(t.Context(), pins)
	if err != nil || got.Code != made.Code || got.SHA256 != made.SHA256 {
		t.Fatalf("a kept bundle: %v", err)
	}
	if err := os.Remove(filepath.Join(e.dir, made.SHA256+".js")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Cached(t.Context(), pins); !errors.Is(err, npmget.ErrNotReady) {
		t.Fatalf("a dropped bundle: %v", err)
	}
	if hits := e.reg.taken(); len(hits) != 0 || len(e.b.calls) != 1 {
		t.Fatalf("Cached made a dropped bundle again: %v, %d bundles", hits, len(e.b.calls))
	}
}

func TestAKeptBundleIsReadFromMemoryAndItsUseWrittenSeldom(t *testing.T) {
	e := newEnv(t, 0)
	e.reg.add("a", "1.0.0", nil)
	pins := npmget.Pins{"a": "1.0.0"}
	made, err := e.svc.Get(t.Context(), pins)
	if err != nil {
		t.Fatal(err)
	}
	row, err := e.q.GetNpmLock(t.Context(), pins.Key())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.dir, made.SHA256+".js"), []byte(strings.Repeat("x", len(made.Code))), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		got, err := e.svc.Cached(t.Context(), pins)
		if err != nil || got.Code != made.Code {
			t.Fatalf("the bundle was not read from memory: %v", err)
		}
	}
	again, err := e.q.GetNpmLock(t.Context(), pins.Key())
	if err != nil || again.UsedAt != row.UsedAt {
		t.Fatalf("a use within the hour was written: %v, %d -> %d", err, row.UsedAt, again.UsedAt)
	}
}

func TestPinsResolveToAVettedLockAndOneBundle(t *testing.T) {
	e := newEnv(t, 0)
	e.reg.add("weather", "1.0.0", map[string]string{"units": "^2.0.0"}, func(v *version) {
		v.manifest["peerDependencies"] = map[string]string{"@x/peer": "^1", "skipped": "1"}
		v.manifest["peerDependenciesMeta"] = map[string]any{"skipped": map[string]bool{"optional": true}}
		v.manifest["optionalDependencies"] = map[string]string{"opt": "1.0.0"}
		v.files["index.d.ts"] = "export {}"
		v.files["README.md"] = "hi"
	})
	e.reg.add("units", "2.0.0", nil)
	e.reg.add("units", "2.1.0", nil)
	e.reg.add("units", "2.2.0", nil, func(v *version) { v.age = 24 * time.Hour })
	e.reg.add("units", "3.0.0", nil)
	e.reg.add("@x/peer", "1.4.0", nil, func(v *version) { v.manifest["license"] = "(MIT OR GPL-3.0)" })
	b, err := e.svc.Get(t.Context(), npmget.Pins{"weather": "1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(b.Lock.Versions(), " ")
	if got != "@x/peer@1.4.0 units@2.1.0 weather@1.0.0" {
		t.Fatalf("versions %s", got)
	}
	if strings.Join(b.Lock.Imports, ",") != "weather" || b.Lock.Packages[2].Dependencies["units"] != "2.1.0" {
		t.Fatalf("lock %+v", b.Lock)
	}
	files := slices.Sorted(maps.Keys(e.b.calls[0]))
	want := []string{"node_modules/@x/peer/index.js", "node_modules/@x/peer/package.json", "node_modules/units/index.js", "node_modules/units/package.json", "node_modules/weather/index.js", "node_modules/weather/package.json"}
	if !slices.Equal(files, want) {
		t.Fatalf("the bundler got %v", files)
	}
	for _, h := range e.reg.taken() {
		if strings.Contains(h, "opt") || strings.Contains(h, "skipped") {
			t.Fatalf("an optional package was fetched: %s", h)
		}
	}
	if kept, err := os.ReadFile(filepath.Join(e.dir, b.SHA256+".js")); err != nil || string(kept) != b.Code {
		t.Fatalf("the bundle is not kept: %v", err)
	}
}

func TestALockIsMadeOnceAndKeptBundlesNeedNoRegistry(t *testing.T) {
	e := newEnv(t, 0)
	e.reg.add("a", "1.0.0", map[string]string{"b": "^1"})
	e.reg.add("b", "1.0.0", nil)
	pins := npmget.Pins{"a": "1.0.0"}
	first, err := e.svc.Get(t.Context(), pins)
	if err != nil {
		t.Fatal(err)
	}
	e.reg.taken()
	e.reg.down = true
	again, err := e.svc.Get(t.Context(), pins)
	if err != nil || again.Code != first.Code || len(e.reg.taken()) != 0 || len(e.b.calls) != 1 {
		t.Fatalf("a kept bundle went to the registry or the bundler: %v", err)
	}
	e.reg.down = false
	e.reg.add("b", "1.5.0", nil)
	if err := os.Remove(filepath.Join(e.dir, first.SHA256+".js")); err != nil {
		t.Fatal(err)
	}
	made, err := e.svc.Get(t.Context(), pins)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(made.Lock.Versions(), " ") != "a@1.0.0 b@1.0.0" || len(e.b.calls) != 2 {
		t.Fatalf("the lock changed when its bundle was made again: %v", made.Lock.Versions())
	}
	for _, h := range e.reg.taken() {
		if !strings.HasSuffix(h, ".tgz") {
			t.Fatalf("making a bundle again resolved anew: %s", h)
		}
	}
}

func TestEveryVetRuleRefuses(t *testing.T) {
	cases := map[string]struct {
		setup func(r *registry)
		want  error
	}{
		"postinstall": {func(r *registry) {
			r.add("a", "1.0.0", nil, func(v *version) { v.manifest["scripts"] = map[string]string{"postinstall": "node x"} })
		}, npmget.ErrScripts},
		"preinstall": {func(r *registry) {
			r.add("a", "1.0.0", nil, func(v *version) { v.manifest["scripts"] = map[string]string{"preinstall": "x", "test": "y"} })
		}, npmget.ErrScripts},
		"install script mark": {func(r *registry) {
			r.add("a", "1.0.0", nil, func(v *version) { v.manifest["hasInstallScript"] = true })
		}, npmget.ErrScripts},
		"gypfile": {func(r *registry) { r.add("a", "1.0.0", nil, func(v *version) { v.manifest["gypfile"] = true }) }, npmget.ErrNative},
		"pre-gyp binary": {func(r *registry) {
			r.add("a", "1.0.0", nil, func(v *version) { v.manifest["binary"] = map[string]string{"module_name": "x"} })
		}, npmget.ErrNative},
		"bundled": {func(r *registry) {
			r.add("a", "1.0.0", nil, func(v *version) { v.manifest["bundledDependencies"] = []string{"b"} })
		}, npmget.ErrNative},
		"native helper": {func(r *registry) {
			r.add("a", "1.0.0", map[string]string{"node-gyp-build": "^4"})
			r.add("node-gyp-build", "4.0.0", nil)
		}, npmget.ErrNative},
		"addon file": {func(r *registry) {
			r.add("a", "1.0.0", nil, func(v *version) { v.files["build/Release/a.node"] = "\x7fELF" })
		}, npmget.ErrNative},
		"binding.gyp": {func(r *registry) { r.add("a", "1.0.0", nil, func(v *version) { v.files["binding.gyp"] = "{}" }) }, npmget.ErrNative},
		"big wasm": {func(r *registry) {
			r.add("a", "1.0.0", nil, func(v *version) { v.files["a.wasm"] = strings.Repeat("\x00", npmget.MaxWasm+1) })
		}, npmget.ErrTooLarge},
		"gpl": {func(r *registry) {
			r.add("a", "1.0.0", nil, func(v *version) { v.manifest["license"] = "GPL-3.0-only" })
		}, npmget.ErrLicence},
		"no licence": {func(r *registry) {
			r.add("a", "1.0.0", nil, func(v *version) { delete(v.manifest, "license") })
		}, npmget.ErrLicence},
		"dependency licence": {func(r *registry) {
			r.add("a", "1.0.0", map[string]string{"b": "1.0.0"})
			r.add("b", "1.0.0", nil, func(v *version) { v.manifest["license"] = "AGPL-3.0" })
		}, npmget.ErrLicence},
		"sha1 only": {func(r *registry) {
			r.add("a", "1.0.0", nil, func(v *version) {
				v.manifest["dist"] = map[string]string{"tarball": "", "integrity": "sha1-AAAA", "shasum": "00"}
			})
		}, npmget.ErrIntegrity},
		"tampered":  {func(r *registry) { r.add("a", "1.0.0", nil, func(v *version) { v.tamper = true }) }, npmget.ErrIntegrity},
		"young pin": {func(r *registry) { r.add("a", "1.0.0", nil, func(v *version) { v.age = 6 * 24 * time.Hour }) }, npmget.ErrYoung},
		"young dependency": {func(r *registry) {
			r.add("a", "1.0.0", map[string]string{"b": "^1"})
			r.add("b", "1.0.0", nil, func(v *version) { v.age = time.Hour })
		}, npmget.ErrConflict},
		"symlink": {func(r *registry) {
			r.add("a", "1.0.0", nil, func(v *version) { v.links = map[string]string{"x.js": "/etc/passwd"} })
		}, npmget.ErrTarball},
		"traversal":       {func(r *registry) { r.add("a", "1.0.0", nil, func(v *version) { v.files["../../x.js"] = "x" }) }, npmget.ErrTarball},
		"another name":    {func(r *registry) { r.add("a", "1.0.0", nil); r.as["a"] = "b" }, npmget.ErrRefused},
		"manifest name":   {func(r *registry) { r.add("a", "1.0.0", nil, func(v *version) { v.manifest["name"] = "evil" }) }, npmget.ErrRefused},
		"tag range":       {func(r *registry) { r.add("a", "1.0.0", map[string]string{"b": "latest"}) }, npmget.ErrRefused},
		"git dependency":  {func(r *registry) { r.add("a", "1.0.0", map[string]string{"b": "github:x/b"}) }, npmget.ErrRefused},
		"missing version": {func(r *registry) { r.add("a", "0.9.0", nil) }, npmget.ErrNotFound},
		"missing package": {func(*registry) {}, npmget.ErrNotFound},
		"pinned conflict": {func(r *registry) {
			r.add("a", "1.0.0", map[string]string{"b": "^1"})
			r.add("b", "1.0.0", nil)
			r.add("b", "2.0.0", nil)
		}, npmget.ErrConflict},
		"too many packages": {func(r *registry) {
			for i := range npmget.MaxPackages + 1 {
				deps := map[string]string{}
				if i < npmget.MaxPackages {
					deps[fmt.Sprintf("p%d", i+1)] = "1.0.0"
				}
				name := fmt.Sprintf("p%d", i)
				if i == 0 {
					name = "a"
				}
				r.add(name, "1.0.0", deps)
			}
		}, npmget.ErrTooLarge},
		"too large": {func(r *registry) {
			r.add("a", "1.0.0", map[string]string{"b": "1.0.0"}, func(v *version) { v.files["big.js"] = strings.Repeat("a", 11<<20) })
			r.add("b", "1.0.0", nil, func(v *version) { v.files["big.js"] = strings.Repeat("b", 10<<20) })
		}, npmget.ErrTooLarge},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, 0)
			pins := npmget.Pins{"a": "1.0.0"}
			if name == "pinned conflict" {
				pins["b"] = "2.0.0"
			}
			c.setup(e.reg)
			_, err := e.svc.Get(t.Context(), pins)
			if !errors.Is(err, c.want) {
				t.Fatalf("got %v", err)
			}
			if len(e.b.calls) != 0 {
				t.Fatal("a refused package reached the bundler")
			}
		})
	}
}

func TestTwoRangesSettleOnAVersionBothAllow(t *testing.T) {
	e := newEnv(t, 0)
	e.reg.add("a", "1.0.0", map[string]string{"x": "^1.0.0"})
	e.reg.add("b", "1.0.0", map[string]string{"x": "~1.2.0"})
	e.reg.add("x", "1.2.5", nil)
	e.reg.add("x", "1.9.0", nil)
	b, err := e.svc.Get(t.Context(), npmget.Pins{"a": "1.0.0", "b": "1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(b.Lock.Versions(), "x@1.2.5") {
		t.Fatalf("got %v", b.Lock.Versions())
	}
}

func TestOutagesAreUnavailableAndRefusalsAreNot(t *testing.T) {
	e := newEnv(t, 0)
	e.reg.add("a", "1.0.0", nil)
	e.reg.down = true
	if _, err := e.svc.Get(t.Context(), npmget.Pins{"a": "1.0.0"}); !errors.Is(err, scripthost.ErrUnavailable) || errors.Is(err, npmget.ErrRefused) {
		t.Fatalf("got %v", err)
	}
	e.reg.srv.Close()
	if _, err := e.svc.Get(t.Context(), npmget.Pins{"a": "1.0.0"}); !errors.Is(err, scripthost.ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
}

func TestTarballsComeFromTheRegistryOnly(t *testing.T) {
	other := newRegistry(t)
	e := newEnv(t, 0)
	e.reg.add("a", "1.0.0", nil, func(v *version) {
		v.manifest["dist"] = nil
	})
	e.reg.mu.Lock()
	v := e.reg.pkgs["a"]["1.0.0"]
	sum := sha512.Sum512(e.reg.tarball("a", v))
	v.manifest["dist"] = map[string]string{"tarball": other.srv.URL + "/a/-/a-1.0.0.tgz", "integrity": "sha512-" + base64.StdEncoding.EncodeToString(sum[:])}
	e.reg.mu.Unlock()
	if _, err := e.svc.Get(t.Context(), npmget.Pins{"a": "1.0.0"}); err != nil {
		t.Fatal(err)
	}
	if hits := other.taken(); len(hits) != 0 {
		t.Fatalf("a tarball came from another host: %v", hits)
	}
}

func TestTheRegistryMustBeHTTPS(t *testing.T) {
	for _, s := range []string{"http://registry.example", "ftp://x", "https://u:p@registry.example", "https://registry.example?x=1", "registry.example", "https://:8443", "https:///npm"} {
		if npmget.CheckRegistry(s) == nil {
			t.Errorf("%s passes", s)
		}
		if h, err := npmget.RegistryHost(s); err == nil || h != "" {
			t.Errorf("%s has the host %q", s, h)
		}
	}
	if err := npmget.CheckRegistry(npmget.DefaultRegistry); err != nil {
		t.Fatal(err)
	}
}

func TestTheHostOfARegistry(t *testing.T) {
	for s, want := range map[string]string{
		npmget.DefaultRegistry:                   "registry.npmjs.org",
		"https://NPM.Example.com./a/b/":          "npm.example.com",
		"https://npm.example.com:443":            "npm.example.com",
		"https://npm.example.com:8443/artifacts": "npm.example.com:8443",
		"https://[2001:db8::1]:8443/":            "[2001:db8::1]:8443",
	} {
		if got, err := npmget.RegistryHost(s); err != nil || got != want {
			t.Errorf("%s: %q %v", s, got, err)
		}
	}
}

func TestTheLeastRecentlyUsedBundlesGoFirst(t *testing.T) {
	e := newEnv(t, 100)
	e.reg.add("a", "1.0.0", nil)
	e.reg.add("b", "1.0.0", nil)
	first, err := e.svc.Get(t.Context(), npmget.Pins{"a": "1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Get(t.Context(), npmget.Pins{"b": "1.0.0"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, first.SHA256+".js")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the older bundle stays: %v", err)
	}
	again, err := e.svc.Get(t.Context(), npmget.Pins{"a": "1.0.0"})
	if err != nil || again.Code != first.Code || len(e.b.calls) != 3 {
		t.Fatalf("an evicted bundle is not made again: %v, %d calls", err, len(e.b.calls))
	}
}

func TestABundlerRefusalReachesTheCaller(t *testing.T) {
	e := newEnv(t, 0)
	e.reg.add("a", "1.0.0", nil)
	e.b.err = errors.New("a imports fs, which a package may not use")
	if _, err := e.svc.Get(t.Context(), npmget.Pins{"a": "1.0.0"}); err == nil || !strings.Contains(err.Error(), "fs") {
		t.Fatalf("got %v", err)
	}
}
