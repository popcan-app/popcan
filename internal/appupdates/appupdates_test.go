package appupdates

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store"
)

var (
	signer = strings.Repeat("ab", 32)
	other  = strings.Repeat("cd", 32)
	apk    = []byte("PK\x03\x04 pretend apk")
)

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func version(code int64, file, hash string, size int64, signers ...string) map[string]any {
	return map[string]any{
		"file": map[string]any{"name": file, "sha256": hash, "size": size},
		"manifest": map[string]any{
			"versionName": "v" + string(rune('0'+code%10)), "versionCode": code,
			"usesSdk":        map[string]any{"minSdkVersion": 26},
			"signer":         map[string]any{"sha256": signers},
			"usesPermission": []map[string]string{{"name": "android.permission.INTERNET"}, {"name": "bad name"}, {"name": "android.permission.CAMERA"}},
		},
	}
}

func indexDoc() []byte {
	b, _ := json.Marshal(map[string]any{
		"repo": map[string]any{"name": map[string]string{"en-US": "Example"}, "nested": []any{1, []any{2, map[string]any{"x": nil}}}},
		"packages": map[string]any{
			"com.example.notes": map[string]any{"versions": map[string]any{
				strings.Repeat("1", 64): version(130, "/com.example.notes_130.apk", sum(apk), int64(len(apk)), signer),
				strings.Repeat("2", 64): version(140, "/com.example.notes_140.apk", sum(apk), int64(len(apk)), other),
				strings.Repeat("3", 64): version(150, "/../etc/passwd", sum(apk), int64(len(apk)), signer),
				strings.Repeat("4", 64): version(160, "/x.apk", "zz", 1, signer),
			}},
			"com.example.other": map[string]any{"versions": map[string]any{
				strings.Repeat("6", 64): version(140, "/com.example.other_140.apk", sum(apk), int64(len(apk)), other),
			}},
			"com.example.unwanted": map[string]any{"versions": map[string]any{strings.Repeat("5", 64): version(9, "/u.apk", sum(apk), 3, signer)}},
		},
	})
	return b
}

type repo struct {
	mu      sync.Mutex
	index   []byte
	apk     []byte
	entryOK bool
}

func (r *repo) handler(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch req.URL.Path {
	case "/repo/entry.json":
		h := sum(r.index)
		if !r.entryOK {
			h = strings.Repeat("0", 64)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"index": map[string]any{"name": "/index-v2.json", "sha256": h, "size": len(r.index)}})
	case "/repo/index-v2.json":
		_, _ = w.Write(r.index)
	case "/repo/com.example.notes_130.apk":
		_, _ = w.Write(r.apk)
	case "/repo/redirect.apk":
		http.Redirect(w, req, "http://example.com/x.apk", http.StatusFound)
	default:
		http.NotFound(w, req)
	}
}

func newService(t *testing.T, srv *httptest.Server) *Service {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	installed := func(context.Context) ([]deviceapi.Package, error) {
		return []deviceapi.Package{
			{Package: "com.example.notes", VersionCode: 120, Signers: []string{signer}},
			{Package: "com.example.other", VersionCode: 130},
			{Package: "android", VersionCode: 1, System: true},
		}, nil
	}
	return New(st.Q, srv.Client(), func() time.Time { return time.Unix(1_700_000_000, 0) }, installed)
}

func TestCheckAndOpen(t *testing.T) {
	r := &repo{index: indexDoc(), apk: apk, entryOK: true}
	srv := httptest.NewTLSServer(http.HandlerFunc(r.handler))
	defer srv.Close()
	s := newService(t, srv)
	ctx := t.Context()
	src, err := s.AddSource(ctx, "Example", srv.URL+"/repo/")
	if err != nil || src.URL != srv.URL+"/repo" {
		t.Fatal(src, err)
	}
	if err := s.Check(ctx); err != nil {
		t.Fatal(err)
	}
	ups := s.Updates()
	if len(ups) != 2 {
		t.Fatalf("%+v", ups)
	}
	if ups[0].Package != "com.example.notes" || ups[0].Version.VersionCode != 130 {
		t.Fatalf("signer must pick 130 for notes: %+v", ups[0])
	}
	if ups[1].Package != "com.example.other" || ups[1].Version.VersionCode != 140 {
		t.Fatalf("unknown signer takes the newest valid version: %+v", ups[1])
	}
	if strings.Join(ups[0].Version.Permissions, ",") != "android.permission.CAMERA,android.permission.INTERNET" {
		t.Fatal(ups[0].Version.Permissions)
	}
	u, body, err := s.Open(ctx, "com.example.notes")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(body)
	_ = body.Close()
	if string(got) != string(apk) || u.Version.SHA256 != sum(apk) {
		t.Fatal("apk body")
	}
	if _, _, err := s.Open(ctx, "com.example.other"); !errors.Is(err, ErrFetch) {
		t.Fatalf("missing file: %v", err)
	}
	if _, _, err := s.Open(ctx, "com.example.missing"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	r.mu.Lock()
	r.apk = append(r.apk, 'x')
	r.mu.Unlock()
	if _, _, err := s.Open(ctx, "com.example.notes"); !errors.Is(err, ErrFetch) {
		t.Fatalf("grown apk accepted: %v", err)
	}
	s.Done("com.example.notes")
	if _, ok := s.Find("com.example.notes"); ok {
		t.Fatal("done update still listed")
	}

	r.mu.Lock()
	r.entryOK = false
	r.mu.Unlock()
	if err := s.Check(ctx); err != nil {
		t.Fatal(err)
	}
	srcs, _ := s.Sources(ctx)
	if len(s.Updates()) != 0 || srcs[0].Error != "bad_index" || srcs[0].CheckedAt == 0 {
		t.Fatalf("tampered index trusted: %+v %+v", s.Updates(), srcs)
	}
	if err := s.DeleteSource(ctx, src.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSource(ctx, src.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestSourceValidation(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	s := newService(t, srv)
	for _, bad := range []string{"http://example.com/repo", "ftp://example.com", "https://user:pw@example.com/repo", "https://example.com/repo?x=1", "https://example.com/#a", "not a url", ""} {
		if _, err := s.AddSource(t.Context(), "x", bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if _, err := s.AddSource(t.Context(), "\u202e", "https://example.com/repo"); !errors.Is(err, ErrInvalid) {
		t.Fatal("empty name after cleaning accepted")
	}
	for i := range maxSources {
		if _, err := s.AddSource(t.Context(), "r", "https://example.com/repo"+string(rune('a'+i%26))+strings.Repeat("x", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.AddSource(t.Context(), "r", "https://example.org/one-more"); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
}

func TestRedirectToPlainHTTPRefused(t *testing.T) {
	r := &repo{index: indexDoc(), entryOK: true}
	srv := httptest.NewTLSServer(http.HandlerFunc(r.handler))
	defer srv.Close()
	s := newService(t, srv)
	if _, _, err := s.get(t.Context(), srv.URL+"/repo", "/redirect.apk", 100); !errors.Is(err, ErrFetch) {
		t.Fatal(err)
	}
}

func TestDecodeIndexHostile(t *testing.T) {
	want := map[string]bool{"com.example.notes": true}
	for _, doc := range []string{"", "[]", `{"packages":[]}`, `{"packages":{"com.example.notes":5}}`, `{"packages":{`, `{"packages":{}}x`, strings.Repeat("[", 10000)} {
		if out, err := decodeIndex(strings.NewReader(doc), want); err == nil && len(out) > 0 {
			t.Fatalf("%q decoded to %v", doc, out)
		}
	}
	for _, e := range []string{`{"index":{"name":"index-v2.json","sha256":"` + strings.Repeat("a", 64) + `","size":1}}`, `{"index":{"name":"/a/../b","sha256":"` + strings.Repeat("a", 64) + `","size":1}}`, `{"index":{"name":"/i","sha256":"aa","size":1}}`, `{"index":{"name":"/i","sha256":"` + strings.Repeat("a", 64) + `","size":999999999999}}`} {
		if _, err := DecodeEntry(strings.NewReader(e)); !errors.Is(err, ErrIndex) {
			t.Fatalf("%s accepted", e)
		}
	}
}

func FuzzDecodeIndex(f *testing.F) {
	f.Add(indexDoc())
	f.Add([]byte(`{"packages":{"com.example.notes":{"versions":{}}}}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		out, err := decodeIndex(strings.NewReader(string(b)), map[string]bool{"com.example.notes": true})
		if err != nil {
			return
		}
		for _, vs := range out {
			for _, v := range vs {
				if !validFile(v.File) || !validHash(v.SHA256) || v.Size <= 0 || v.Size > MaxAPKBytes || len(v.Signers) > maxSigners {
					t.Fatalf("%+v", v)
				}
			}
		}
	})
}

func FuzzDecodeEntry(f *testing.F) {
	f.Add([]byte(`{"index":{"name":"/index-v2.json","sha256":"` + strings.Repeat("a", 64) + `","size":10}}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		e, err := DecodeEntry(strings.NewReader(string(b)))
		if err == nil && (!validFile(e.Index.Name) || e.Index.Size <= 0 || e.Index.Size > MaxIndexBytes) {
			t.Fatalf("%+v", e)
		}
	})
}

func decodeIndex(r io.Reader, wanted map[string]bool) (map[string][]Version, error) {
	out := map[string][]Version{}
	err := WalkIndex(r, versionSink(wanted, out))
	if err != nil {
		return nil, err
	}
	return out, nil
}
