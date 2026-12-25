//go:build linux || darwin

package volcopy

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func onDisk(t *testing.T, path string) int64 {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Sys().(*syscall.Stat_t).Blocks * 512
}

func sparseFile(t *testing.T, path string, size int64, at map[int64][]byte) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	for off, b := range at {
		if _, err := f.WriteAt(b, off); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Sync(); err != nil {
		t.Fatal(err)
	}
}

func TestHolesStayHoles(t *testing.T) {
	const block, size = 1 << 20, 2 << 30
	some := bytes.Repeat([]byte("row "), block/4)
	for name, c := range map[string]struct {
		size int64
		at   map[int64][]byte
	}{
		"data between holes":  {size, map[int64][]byte{256 << 20: some, 1 << 30: some}},
		"data at both ends":   {size, map[int64][]byte{0: some, size - block: some}},
		"a hole and no data":  {size, nil},
		"no hole":             {block, map[int64][]byte{0: some}},
		"nothing":             {0, nil},
		"an end in the block": {block + 5, map[int64][]byte{block: []byte("tail!")}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
			sparseFile(t, src, c.size, c.at)
			if c.size == size && onDisk(t, src) > size/2 {
				t.Skip("the file system here keeps no holes")
			}
			in, err := os.Open(src)
			if err != nil {
				t.Fatal(err)
			}
			defer in.Close()
			out, err := os.Create(dst)
			if err != nil {
				t.Fatal(err)
			}
			defer out.Close()
			n, err := copySparse(out, in)
			if err != nil {
				t.Fatal(err)
			}
			if fi, err := out.Stat(); err != nil || fi.Size() != c.size {
				t.Fatal(fi.Size(), err)
			}
			if c.size == size && n > 16*block {
				t.Fatalf("%d bytes copied", n)
			}
			if err := out.Sync(); err != nil {
				t.Fatal(err)
			}
			if got := onDisk(t, dst); c.size == size && got > 16*block {
				t.Fatalf("the copy takes %d bytes", got)
			}
			for off, want := range c.at {
				got := make([]byte, len(want))
				if _, err := out.ReadAt(got, off); err != nil && err != io.EOF || !bytes.Equal(got, want) {
					t.Fatalf("other data at %d: %v", off, err)
				}
			}
			edge := make([]byte, 4096)
			for off := range c.at {
				if off < int64(len(edge)) {
					continue
				}
				if _, err := out.ReadAt(edge, off-int64(len(edge))); err != nil || !bytes.Equal(edge, make([]byte, len(edge))) {
					t.Fatalf("data in the hole before %d: %v", off, err)
				}
			}
		})
	}
}
