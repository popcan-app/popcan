package export

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func hash(c byte) string { return strings.Repeat(string(c), 64) }

func areas(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, size := range map[string]int{
		"popcan/config": 155, "popcan/keys/" + hash('a'): 512, "popcan/data/bb/" + hash('b'): 100_000, "popcan/index/" + hash('c'): 0,
		"popcan/locks/" + hash('d'): 9, "phone/config": 155,
	} {
		at := filepath.Join(dir, name)
		must(t, os.MkdirAll(filepath.Dir(at), 0o700))
		must(t, os.WriteFile(at, bytes.Repeat([]byte("x"), size), 0o400))
	}
	return dir
}

func onDisk(t *testing.T, b []byte) *os.File {
	t.Helper()
	at := filepath.Join(t.TempDir(), "file")
	must(t, os.WriteFile(at, b, 0o600))
	f, err := os.Open(at)
	must(t, err)
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func packed(t *testing.T, things ...string) []byte {
	t.Helper()
	f, err := Pack(areas(t), things...)
	must(t, err)
	b, err := io.ReadAll(io.NewSectionReader(f, 0, f.Size()))
	must(t, err)
	if int64(len(b)) != f.Size() || !Looks(b) {
		t.Fatal(len(b), f.Size())
	}
	for range 200 {
		from := rand.Int64N(f.Size())
		part := make([]byte, rand.Int64N(f.Size()-from)+1)
		if n, err := f.ReadAt(part, from); err != nil || !bytes.Equal(part[:n], b[from:from+int64(n)]) || n != len(part) {
			t.Fatal(from, len(part), n, err)
		}
	}
	return b
}

func TestAFileGoesThereAndBack(t *testing.T) {
	t.Parallel()
	to := filepath.Join(t.TempDir(), "in")
	b := packed(t, "popcan", "phone")
	last := int64(0)
	got, err := Unpack(t.Context(), onDisk(t, b), to, func(n int64) { last = n })
	if err != nil || !slices.Equal(got, []string{"popcan", "phone"}) || last == 0 {
		t.Fatal(got, err, last)
	}
	if x, err := os.ReadFile(filepath.Join(to, "popcan", "data", "bb", hash('b'))); err != nil || len(x) != 100_000 {
		t.Fatal(len(x), err)
	}
	if _, err := os.Stat(filepath.Join(to, "popcan", "locks", hash('d'))); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a lock went along")
	}
	if got, err := Unpack(t.Context(), onDisk(t, packed(t, "popcan")), filepath.Join(t.TempDir(), "in"), nil); err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}
}

func TestACutFileIsKnownAnywhere(t *testing.T) {
	t.Parallel()
	b := packed(t, "popcan", "phone")
	for at := block; at < len(b)-trailer; at += block {
		if _, err := Unpack(t.Context(), onDisk(t, b[:at]), filepath.Join(t.TempDir(), "in"), nil); !errors.Is(err, ErrCut) {
			t.Fatal(at, err)
		}
	}
	for _, x := range [][]byte{nil, b[:100], bytes.Repeat([]byte("PK"), 4000)} {
		if _, err := Unpack(t.Context(), onDisk(t, x), filepath.Join(t.TempDir(), "in"), nil); !errors.Is(err, ErrOther) {
			t.Fatal(err)
		}
	}
}

func evil(t testing.TB, h tar.Header) []byte {
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, x := range []tar.Header{{Name: "areas/", Typeflag: tar.TypeDir}, h, {Name: "areas/popcan/config", Typeflag: tar.TypeReg}} {
		if err := w.WriteHeader(&x); err != nil {
			t.Fatal(err)
		}
	}
	_ = w.Close()
	return b.Bytes()
}

func TestAFileFromElsewhereWritesNothingOutside(t *testing.T) {
	t.Parallel()
	for _, h := range []tar.Header{
		{Name: "areas/../../out", Typeflag: tar.TypeReg},
		{Name: "/areas/popcan/config", Typeflag: tar.TypeReg},
		{Name: "areas/popcan/data", Typeflag: tar.TypeSymlink, Linkname: "/"},
		{Name: "areas/popcan/keys/" + hash('a'), Typeflag: tar.TypeLink, Linkname: "areas/popcan/config"},
		{Name: "areas/popcan/hooks", Typeflag: tar.TypeReg},
		{Name: "areas/popcan/pipe", Typeflag: tar.TypeFifo},
	} {
		if _, err := Unpack(t.Context(), onDisk(t, evil(t, h)), filepath.Join(t.TempDir(), "in"), nil); !errors.Is(err, ErrOther) {
			t.Fatal(h.Name, err)
		}
	}
	if _, err := Unpack(t.Context(), onDisk(t, evil(t, tar.Header{Name: "areas/popcan/config", Typeflag: tar.TypeReg})), filepath.Join(t.TempDir(), "in"), nil); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
}

func TestASparseFileFillsNoDisk(t *testing.T) {
	t.Parallel()
	const name = "areas/popcan/config"
	var all strings.Builder
	for _, r := range []string{"GNU.sparse.numblocks=1", "GNU.sparse.map=1073741824,0", "GNU.sparse.size=1073741824"} {
		fmt.Fprintf(&all, "%d %s\n", len(r)+4, r)
	}
	records := all.String()
	b := evil(t, tar.Header{Name: "areas/popcan/", Typeflag: tar.TypeDir})[:2*block]
	b = append(b, header("pax", 'x', len(records))...)
	b = append(b, records...)
	b = append(b, make([]byte, block-len(records))...)
	b = append(b, header(name, '0', 0)...)
	b = append(b, make([]byte, trailer)...)
	if h, err := last(b); err != nil || h.Name != name || h.Size != 1<<30 {
		t.Fatalf("not a sparse file: %+v %v", h, err)
	}
	if _, err := Unpack(t.Context(), onDisk(t, b), filepath.Join(t.TempDir(), "in"), nil); !errors.Is(err, ErrOther) {
		t.Fatal(err)
	}
}

func last(b []byte) (*tar.Header, error) {
	r := tar.NewReader(bytes.NewReader(b))
	var out *tar.Header
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out = h
	}
}

func header(name string, kind byte, size int) []byte {
	h := make([]byte, block)
	copy(h, name)
	copy(h[100:], fmt.Sprintf("%07o\x00%07o\x00%07o\x00%011o\x00%011o\x00        ", 0o600, 0, 0, size, 0))
	h[156] = kind
	copy(h[257:], "ustar\x0000")
	sum := 0
	for _, c := range h {
		sum += int(c)
	}
	copy(h[148:], fmt.Sprintf("%06o\x00 ", sum))
	return h
}

func TestNames(t *testing.T) {
	t.Parallel()
	if n := NameOf(time.Date(2026, 12, 25, 1, 0, 0, 0, time.UTC)); n != "popcan-2026-12-25.popcan" || !Valid(n) {
		t.Fatal(n)
	}
	for _, n := range []string{"", ".popcan", "a/b.popcan", "../x.popcan", "x.tar", ".x.popcan", strings.Repeat("x", 300) + Ending} {
		if Valid(n) {
			t.Fatal(n)
		}
	}
}

func FuzzUnpack(f *testing.F) {
	f.Add(evil(f, tar.Header{Name: "areas/popcan/", Typeflag: tar.TypeDir}))
	f.Fuzz(func(t *testing.T, b []byte) {
		root := t.TempDir()
		_, _ = Unpack(t.Context(), onDisk(t, b), filepath.Join(root, "in"), nil)
		if all, _ := os.ReadDir(root); len(all) > 1 {
			t.Fatal("something was written beside the folder")
		}
	})
}
