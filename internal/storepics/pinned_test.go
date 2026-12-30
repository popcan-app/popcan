package storepics

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image/color"
	"net/http"
	"net/url"
	"sync/atomic"
	"testing"
	"time"
)

func TestAPinnedPictureIsTheOneThatWasSeen(t *testing.T) {
	var hits atomic.Int32
	good := append(pic(300, 200, color.NRGBA{10, 200, 10, 255}), []byte("<script>alert(1)</script>")...)
	s, base, now := setup(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/moved.png":
			http.Redirect(w, r, "/good.png", http.StatusFound)
		case "/other.png":
			_, _ = w.Write(pic(3, 3, color.Black))
		case "/drawing.svg":
			_, _ = w.Write([]byte("<svg xmlns=\"http://www.w3.org/2000/svg\"/>"))
		default:
			_, _ = w.Write(good)
		}
	})
	sumOf := func(b []byte) string {
		is := sha256.Sum256(b)
		return hex.EncodeToString(is[:])
	}
	sum := sumOf(good)
	for _, x := range []struct {
		path, sum string
		want      error
	}{
		{"/moved.png", sum, ErrRefused},
		{"/other.png", sum, ErrRefused},
		{"/drawing.svg", sumOf([]byte("<svg xmlns=\"http://www.w3.org/2000/svg\"/>")), ErrRefused},
		{"/good.png", "", ErrNotFound},
		{"/good.png", "../" + sum, ErrNotFound},
	} {
		if _, err := s.Pinned(t.Context(), base+x.path, x.sum); !errors.Is(err, x.want) {
			t.Errorf("%s: %v", x.path, err)
		}
		*now = now.Add(2 * time.Minute)
	}
	hits.Store(0)
	for range 3 {
		p, err := s.Pinned(t.Context(), base+"/good.png", sum)
		if err != nil || p.Type != "image/jpeg" || bytes.Contains(p.Data, []byte("script")) {
			t.Fatal(p.Type, err)
		}
	}
	if again, err := New(s.dir, s.now); err != nil {
		t.Fatal(err)
	} else if _, err := again.Pinned(t.Context(), base+"/good.png", sum); err != nil {
		t.Error("it is not found after a restart", err)
	}
	if hits.Load() != 1 {
		t.Errorf("fetched %d times", hits.Load())
	}
	if _, err := s.Pinned(t.Context(), (&url.URL{Scheme: "http", Host: "example.org", Path: "/a.png"}).String(), sumOf(nil)); err == nil {
		t.Error("a picture came without https")
	}
}
