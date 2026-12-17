package storepics

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func pic(w, h int, c color.Color) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		for y := range h {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// bomb claims a huge picture in a few bytes.
func bomb(w, h uint32) []byte {
	b := pic(1, 1, color.Black)
	binary.BigEndian.PutUint32(b[16:], w)
	binary.BigEndian.PutUint32(b[20:], h)
	binary.BigEndian.PutUint32(b[29:], crc32.ChecksumIEEE(b[12:29]))
	return b
}

func setup(t *testing.T, h http.HandlerFunc) (*Service, string, *time.Time) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	now := time.Unix(1_800_000_000, 0)
	s, err := New(t.TempDir(), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	s.allow = func(netip.Addr) bool { return true }
	s.client.Transport.(*http.Transport).TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig
	return s, srv.URL, &now
}

func TestPicturesAreFetchedOnceAndEncodedAgain(t *testing.T) {
	var hits atomic.Int32
	marked := append(pic(800, 400, color.NRGBA{200, 10, 10, 255}), []byte("<script>alert(1)</script>")...)
	s, base, _ := setup(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Cookie") != "" || r.Header.Get("Referer") != "" || r.UserAgent() != "Popcan" {
			t.Error(r.Header)
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write(marked)
	})
	ref := s.Ref(base + "/a.png")
	if ref == "" || ref != s.Ref(base+"/a.png") || strings.Contains(base, ref) {
		t.Fatal(ref)
	}
	for range 3 {
		p, err := s.Get(t.Context(), ref, Small)
		if err != nil || p.Type != "image/jpeg" || bytes.Contains(p.Data, []byte("script")) {
			t.Fatal(p.Type, err)
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(p.Data))
		if err != nil || cfg.Width != Small || cfg.Height != Small/2 {
			t.Fatal(cfg, err)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("fetched %d times", hits.Load())
	}
	again, err := New(s.dir, s.now)
	if err != nil || len(again.files) != 1 || again.total != s.total {
		t.Fatal("the cache was not found after a restart", err)
	}
	if _, err := again.Get(t.Context(), ref, Small); !errors.Is(err, ErrNotFound) {
		t.Fatal("a reference of another process was taken", err)
	}
}

func TestOnlyIssuedReferencesOfPublicHTTPS(t *testing.T) {
	s, base, _ := setup(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(pic(2, 2, color.Black)) })
	for _, ref := range []string{"", "x", strings.Repeat("a", refLen), base + "/a.png", "../../etc/passwd"} {
		if _, err := s.Get(t.Context(), ref, Small); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q: %v", ref, err)
		}
	}
	for _, u := range []string{"http://example.com/a.png", "file:///etc/passwd", "https://user:pw@example.com/a.png", "https:///a", "javascript:x", "https://example.com/" + strings.Repeat("a", 3000)} {
		if ref := s.Ref(u); ref != "" {
			t.Errorf("%.40q got a reference", u)
		}
	}
	real, err := New(t.TempDir(), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{base + "/a.png", "https://127.0.0.1/a", "https://169.254.169.254/latest", "https://[::1]/a", "https://10.0.0.1/a", "https://localhost/a"} {
		if _, err := real.Get(t.Context(), real.Ref(u), Small); !errors.Is(err, ErrRefused) {
			t.Errorf("%q: %v", u, err)
		}
	}
}

func TestHostileAnswers(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"html": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) },
		"svg": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="x()"/>`))
		},
		"gif": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"))
		},
		"a bomb": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(bomb(30000, 30000)) },
		"too large": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(append(pic(2, 2, color.Black), make([]byte, maxBytes)...))
		},
		"to http": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://example.com/a.png", http.StatusFound)
		},
		"a loop":    func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, r.URL.Path+"x", http.StatusFound) },
		"not there": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) },
	} {
		t.Run(name, func(t *testing.T) {
			var hits atomic.Int32
			s, base, now := setup(t, func(w http.ResponseWriter, r *http.Request) { hits.Add(1); h(w, r) })
			ref := s.Ref(base + "/a")
			if _, err := s.Get(t.Context(), ref, Large); !errors.Is(err, ErrRefused) && !errors.Is(err, ErrUnavailable) {
				t.Fatal(err)
			}
			n := hits.Load()
			if _, err := s.Get(t.Context(), ref, Large); err == nil || hits.Load() != n {
				t.Fatal("a failure was asked again at once")
			}
			*now = now.Add(2 * failFor)
			if _, err := s.Get(t.Context(), ref, Large); err == nil || hits.Load() == n {
				t.Fatal("a failure was never tried again")
			}
			if left, _ := os.ReadDir(s.dir); len(left) != 0 {
				t.Fatal("kept")
			}
		})
	}
}

func TestTheCacheIsBounded(t *testing.T) {
	s, _, now := setup(t, func(http.ResponseWriter, *http.Request) {})
	for i := range maxFiles + 10 {
		*now = now.Add(time.Second)
		s.mu.Lock()
		name := time.Unix(int64(i), 0).UTC().Format("150405") + "x"
		s.files[name] = &file{name: name, size: 1, used: *now}
		s.total++
		s.trim()
		s.mu.Unlock()
	}
	if len(s.files) > maxFiles || int64(len(s.files)) != s.total {
		t.Fatal(len(s.files), s.total)
	}
	for i := range maxRefs + 5 {
		s.Ref("https://example.com/" + time.Unix(int64(i), 0).UTC().Format("20060102150405"))
	}
	if len(s.refs) > maxRefs || len(s.refs) != len(s.order) {
		t.Fatal(len(s.refs), len(s.order))
	}
}

func TestLeavingDoesNotBreakTheFetchOfOthers(t *testing.T) {
	gate := make(chan struct{})
	s, base, _ := setup(t, func(w http.ResponseWriter, _ *http.Request) { <-gate; _, _ = w.Write(pic(2, 2, color.Transparent)) })
	ref := s.Ref(base + "/a")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Get(ctx, ref, Small); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	close(gate)
	if p, err := s.Get(t.Context(), ref, Small); err != nil || p.Type != "image/png" {
		t.Fatal(p.Type, err)
	}
}

func FuzzRender(f *testing.F) {
	f.Add(pic(3, 2, color.White))
	f.Add(bomb(9000, 9000))
	f.Add([]byte("RIFF\x00\x00\x00\x00WEBPVP8 "))
	f.Fuzz(func(t *testing.T, data []byte) {
		p, err := Render(data, Small)
		if err != nil {
			return
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(p.Data))
		if err != nil || max(cfg.Width, cfg.Height) > Small {
			t.Fatal(cfg, err)
		}
	})
}
