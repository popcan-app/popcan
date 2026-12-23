package host

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func tarOf(t testing.TB, hs ...tar.Header) []byte {
	t.Helper()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, h := range hs {
		body := strings.Repeat("x", int(h.Size))
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(tw, body)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func plain(t testing.TB, b []byte) (files []string) {
	t.Helper()
	dirs := map[string]bool{".": true}
	for tr := tar.NewReader(bytes.NewReader(b)); ; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return files
		}
		if err != nil {
			t.Fatal(err)
		}
		name := strings.TrimSuffix(h.Name, "/")
		if h.Linkname != "" || h.Uid != 0 || h.Gid != 0 || h.Uname != "" || path.Clean(name) != name || path.IsAbs(name) || strings.HasPrefix(name, "..") || !dirs[path.Dir(name)] {
			t.Fatalf("%+v", h)
		}
		switch {
		case h.Typeflag == tar.TypeDir && h.Mode == 0o755:
			dirs[name] = true
		case h.Typeflag == tar.TypeReg && h.Mode == 0o444 && !dirs[name] && !slices.Contains(files, name):
			files = append(files, name)
		default:
			t.Fatalf("%+v", h)
		}
	}
}

func reg(name string, size int64) tar.Header {
	return tar.Header{Typeflag: tar.TypeReg, Name: name, Size: size, Mode: 0o4777, Uid: 1000, Gid: 1000, Uname: "bun"}
}

func link(kind byte, name, to string) tar.Header {
	return tar.Header{Typeflag: kind, Name: name, Linkname: to, Mode: 0o777}
}

func TestPackagesArePlainText(t *testing.T) {
	b := tarOf(t,
		reg("./node_modules/zod/index.d.ts", 3), reg("widgets/w/node_modules/a/README.MD", 3),
		reg("node_modules/zod/index.d.ts", 9),
		reg("node_modules/zod/native.node", 3), reg("node_modules/zod/LICENSE", 3), reg("node_modules/big.js", maxPackageFile+1),
		reg("../node_modules/up.js", 1), reg("/node_modules/abs.js", 1), reg("node_modules/../../up.js", 1), reg("node_modules/a/../b.js", 1), reg("shared/a.ts", 1), reg("node_modules/a\nb.js", 1),
		reg("node_modules/"+strings.Repeat("a/", 600)+"deep.js", 1),
		link(tar.TypeSymlink, "node_modules/evil.js", "/home/x/.credentials.json"), link(tar.TypeLink, "node_modules/hard.js", "/home/x/.credentials.json"),
		link(tar.TypeSymlink, "node_modules/dir", "/home/x"), reg("node_modules/dir/index.js", 1),
		tar.Header{Typeflag: tar.TypeFifo, Name: "node_modules/pipe.js"}, tar.Header{Typeflag: tar.TypeChar, Name: "node_modules/dev.js", Devmajor: 1, Devminor: 3},
		reg("node_modules/file.js", 1), reg("node_modules/file.js/index.js", 1), reg("node_modules/zod.js/x.js", 1), reg("node_modules/zod.js", 1),
	)
	var out bytes.Buffer
	n, cut, err := copyPackages(bytes.NewReader(b), &out)
	want := []string{"node_modules/zod/index.d.ts", "widgets/w/node_modules/a/README.MD", "node_modules/dir/index.js", "node_modules/file.js", "node_modules/zod.js/x.js"}
	if got := plain(t, out.Bytes()); err != nil || cut || n != len(want) || !slices.Equal(got, want) {
		t.Fatal(n, cut, err, got)
	}
}

func TestPackagesHaveACap(t *testing.T) {
	var many, large []tar.Header
	for i := range maxPackageFiles + 1 {
		many = append(many, reg("node_modules/a/"+strconv.Itoa(i)+".js", 0))
	}
	for i := range maxPackageBytes/maxPackageFile + 1 {
		large = append(large, reg("node_modules/a/"+strconv.Itoa(i)+".js", maxPackageFile))
	}
	for want, hs := range map[int][]tar.Header{maxPackageFiles: many, maxPackageBytes / maxPackageFile: large} {
		var out bytes.Buffer
		if n, cut, err := copyPackages(bytes.NewReader(tarOf(t, hs...)), &out); err != nil || !cut || n != want {
			t.Error(n, cut, err)
		}
	}
}

func TestPackagesThatEndEarly(t *testing.T) {
	b := tarOf(t, reg("node_modules/a.js", 2000))
	if _, _, err := copyPackages(bytes.NewReader(b[:1000]), io.Discard); err == nil {
		t.Fatal("half a file is no error")
	}
	if _, _, err := copyPackages(strings.NewReader(strings.Repeat("x", 1024)), io.Discard); err == nil {
		t.Fatal("no archive is no error")
	}
}

func FuzzCopyPackages(f *testing.F) {
	f.Add(tarOf(f, reg("node_modules/a.js", 3), link(tar.TypeSymlink, "node_modules/b", "/"), reg("node_modules/b/c.js", 1)))
	f.Add([]byte("x"))
	f.Fuzz(func(t *testing.T, b []byte) {
		var out bytes.Buffer
		if _, _, err := copyPackages(bytes.NewReader(b), &out); err == nil {
			plain(t, out.Bytes())
		}
	})
}
