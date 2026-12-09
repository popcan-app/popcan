package decode

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"strings"
	"testing"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
)

func gz(b []byte) []byte {
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	_, _ = w.Write(b)
	_ = w.Close()
	return buf.Bytes()
}

func zl(b []byte) []byte {
	var buf bytes.Buffer
	w := zlib.NewWriter(&buf)
	_, _ = w.Write(b)
	_ = w.Close()
	return buf.Bytes()
}

func raw(b []byte) []byte {
	var buf bytes.Buffer
	w, _ := flate.NewWriter(&buf, 5)
	_, _ = w.Write(b)
	_ = w.Close()
	return buf.Bytes()
}

func br(b []byte) []byte {
	var buf bytes.Buffer
	w := brotli.NewWriter(&buf)
	_, _ = w.Write(b)
	_ = w.Close()
	return buf.Bytes()
}

func zs(b []byte) []byte {
	var buf bytes.Buffer
	w, _ := zstd.NewWriter(&buf, zstd.WithWindowSize(1<<20))
	_, _ = w.Write(b)
	_ = w.Close()
	return buf.Bytes()
}

func TestBody(t *testing.T) {
	plain := []byte(strings.Repeat(`{"items":[{"id":1,"title":"coffee"}]}`, 200))
	cases := []struct {
		name, enc string
		body      []byte
	}{
		{"identity", "", plain},
		{"gzip", "gzip", gz(plain)},
		{"deflate zlib", "deflate", zl(plain)},
		{"deflate raw", "deflate", raw(plain)},
		{"br", "br", br(plain)},
		{"zstd", "zstd", zs(plain)},
		{"chained", "gzip, br", br(gz(plain))},
		{"upper case", "GZIP", gz(plain)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, err := Body(c.body, c.enc, false)
			if err != nil || !bytes.Equal(r.Body, plain) || r.Truncated {
				t.Fatalf("got %d bytes truncated=%v err=%v", len(r.Body), r.Truncated, err)
			}
		})
	}
}

func TestTruncatedInput(t *testing.T) {
	plain := bytes.Repeat([]byte("abcdefghij0123456789"), 5000)
	for _, enc := range []string{"gzip", "br", "zstd"} {
		var full []byte
		switch enc {
		case "gzip":
			full = gz(plain)
		case "br":
			full = br(plain)
		case "zstd":
			full = zs(plain)
		}
		r, err := Body(full[:len(full)*2/3], enc, true)
		if err != nil && len(r.Body) == 0 && enc != "zstd" {
			t.Fatalf("%s: %v", enc, err)
		}
		if !r.Truncated || !bytes.HasPrefix(plain, r.Body) {
			t.Fatalf("%s: truncated=%v prefix=%v", enc, r.Truncated, bytes.HasPrefix(plain, r.Body))
		}
	}
}

func TestBombIsCapped(t *testing.T) {
	big := make([]byte, MaxOut*3)
	for _, c := range []struct {
		enc string
		b   []byte
	}{{"gzip", gz(big)}, {"br", br(big)}, {"zstd", zs(big)}} {
		r, err := Body(c.b, c.enc, false)
		if err != nil || len(r.Body) != MaxOut || !r.Truncated {
			t.Fatalf("%s: %d bytes truncated=%v err=%v", c.enc, len(r.Body), r.Truncated, err)
		}
	}
}

func TestRefused(t *testing.T) {
	for _, enc := range []string{"compress", "gzip, gzip, gzip", "snappy"} {
		if _, err := Body([]byte("x"), enc, false); err == nil {
			t.Fatalf("%s accepted", enc)
		}
	}
	if _, err := Body([]byte("not gzip"), "gzip", false); err == nil {
		t.Fatal("garbage accepted")
	}
}

func FuzzBody(f *testing.F) {
	p := []byte(`{"a":[1,2,3],"b":"text"}`)
	f.Add(gz(p), "gzip")
	f.Add(zl(p), "deflate")
	f.Add(raw(p), "deflate")
	f.Add(br(p), "br")
	f.Add(zs(p), "zstd")
	f.Add(p, "")
	f.Fuzz(func(t *testing.T, b []byte, enc string) {
		r, err := Body(b, enc, false)
		if err == nil && len(r.Body) > MaxOut {
			t.Fatalf("output %d over the cap", len(r.Body))
		}
	})
}
