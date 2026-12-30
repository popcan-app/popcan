package webui

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

func packedPanel(t *testing.T) (http.Handler, string, string) {
	t.Helper()
	script := strings.Repeat("export const a = 1;\n", 100)
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	_, _ = z.Write([]byte(script))
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return handler(fstest.MapFS{
		"index.html":           {Data: []byte("<!doctype html>")},
		"assets/index-a.js.gz": {Data: b.Bytes()},
		"assets/index-a.js.br": {Data: []byte("brotli")},
		"assets/face-a.woff2":  {Data: []byte("font")},
	}, func(*http.Request) string { return "" }), script, b.String()
}

func TestAssetsGoOutCompressedAsTheClientTakesThem(t *testing.T) {
	t.Parallel()
	h, script, gz := packedPanel(t)
	for _, tc := range []struct{ accept, encoding, body string }{
		{"gzip, deflate, br, zstd", "br", "brotli"},
		{"gzip, deflate", "gzip", gz},
		{"br;q=0, gzip;q=0.5", "gzip", gz},
		{"BR ; q=1.0", "br", "brotli"},
		{"*", "br", "brotli"},
		{"*;q=0", "", script},
		{"br;q=x", "", script},
		{"brotli", "", script},
		{"identity", "", script},
		{"", "", script},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/assets/index-a.js", nil)
		req.Header.Set("Accept-Encoding", tc.accept)
		h.ServeHTTP(rec, req)
		got := rec.Header()
		if rec.Code != http.StatusOK || rec.Body.String() != tc.body || got.Get("Content-Encoding") != tc.encoding {
			t.Errorf("%q: %d %q, %d bytes", tc.accept, rec.Code, got.Get("Content-Encoding"), rec.Body.Len())
		}
		if !strings.HasPrefix(got.Get("Content-Type"), "text/javascript") || got.Get("Vary") != "Accept-Encoding" || got.Get("Cache-Control") != immutable || got.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%q: %v", tc.accept, got)
		}
		if tc.encoding != "" && got.Get("Content-Length") != strconv.Itoa(len(tc.body)) {
			t.Errorf("%q: length %s", tc.accept, got.Get("Content-Length"))
		}
	}
}

func TestOtherFilesAreServedAsTheyAre(t *testing.T) {
	t.Parallel()
	h, _, _ := packedPanel(t)
	for path, want := range map[string]struct {
		code int
		body string
	}{
		"/assets/face-a.woff2": {http.StatusOK, "font"},
		"/assets/missing.js":   {http.StatusNotFound, "404 page not found\n"},
		"/agent/chat_1":        {http.StatusOK, "<!doctype html>"},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Accept-Encoding", "gzip, br")
		h.ServeHTTP(rec, req)
		if rec.Code != want.code || rec.Body.String() != want.body || rec.Header().Get("Content-Encoding") != "" {
			t.Errorf("%s: %d %q", path, rec.Code, rec.Body)
		}
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodHead, "/assets/index-a.js", nil)
	req.Header.Set("Accept-Encoding", "br")
	h.ServeHTTP(rec, req)
	if b, _ := io.ReadAll(rec.Body); rec.Code != http.StatusOK || len(b) != 0 || rec.Header().Get("Content-Encoding") != "br" {
		t.Error(rec.Code, len(b), rec.Header())
	}
}
