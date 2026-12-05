package assets

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func item(n int, size int) (string, []byte) {
	raw := []byte(strings.Repeat(strconv.Itoa(n%10), size-1) + "x")
	raw = append(raw[:0:0], raw...)
	raw[0] = byte(n)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), raw
}

type tick struct{ t time.Time }

func (c *tick) now() time.Time { c.t = c.t.Add(time.Second); return c.t }

func TestPutGetAndLRU(t *testing.T) {
	clk := &tick{t: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)}
	dir := t.TempDir()
	c, err := Open(Options{Dir: dir, Cap: 300, MaxItem: 100, MaxN: 10, Now: clk.now})
	if err != nil {
		t.Fatal(err)
	}
	var shas []string
	for i := range 3 {
		sha, raw := item(i, 100)
		if err := c.Put(sha, raw); err != nil {
			t.Fatal(err)
		}
		shas = append(shas, sha)
	}
	if _, err := c.Get(shas[0]); err != nil {
		t.Fatal(err)
	}
	sha, raw := item(3, 100)
	if err := c.Put(sha, raw); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(shas[1]); !errors.Is(err, ErrMissing) {
		t.Fatal("least recently used item not evicted")
	}
	if n, b := c.Usage(); n != 3 || b != 300 {
		t.Fatalf("usage %d %d", n, b)
	}
	re, err := Open(Options{Dir: dir, Cap: 300, MaxItem: 100, Now: clk.now})
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := re.Usage(); n != 3 {
		t.Fatalf("reopened with %d", n)
	}
}

func TestRefusals(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(Options{Dir: dir, Cap: 1000, MaxItem: 100, MaxN: 2})
	if err != nil {
		t.Fatal(err)
	}
	sha, raw := item(1, 50)
	other, _ := item(2, 50)
	tests := []struct {
		name string
		sha  string
		data []byte
		want error
	}{
		{"wrong hash", other, raw, ErrHash},
		{"upper case", strings.ToUpper(sha), raw, ErrHash},
		{"path traversal", "../" + sha[3:], raw, ErrHash},
		{"empty", sha, nil, ErrHash},
		{"too large", sha, make([]byte, 101), ErrTooLarge},
	}
	for _, tc := range tests {
		if err := c.Put(tc.sha, tc.data); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	for i := range 5 {
		s, r := item(i+10, 10)
		if err := c.Put(s, r); err != nil {
			t.Fatal(err)
		}
	}
	if n, _ := c.Usage(); n != 2 {
		t.Fatalf("count cap ignored: %d", n)
	}

	if err := c.Put(sha, raw); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, sha+suffix), []byte("tampered on disk......................................"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(sha); !errors.Is(err, ErrMissing) {
		t.Fatalf("tampered file served: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "junk"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(Options{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "junk")); !os.IsNotExist(err) {
		t.Fatal("stray file kept")
	}
	c.Clear()
	if n, b := c.Usage(); n != 0 || b != 0 {
		t.Fatalf("clear left %d %d", n, b)
	}
}

func FuzzValidHash(f *testing.F) {
	f.Add(strings.Repeat("a", 64))
	f.Add("../x")
	f.Fuzz(func(t *testing.T, s string) {
		if ValidHash(s) && (len(s) != 64 || strings.ContainsAny(s, "./\\")) {
			t.Fatal("accepted a non-hash")
		}
	})
}
