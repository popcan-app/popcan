package host

import (
	"archive/tar"
	"errors"
	"io"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	maxPackageFile  = 1 << 20
	maxPackageBytes = 96 << 20
	maxPackageFiles = 20_000
	maxPackagePath  = 1024
)

var readable = []string{".ts", ".mts", ".cts", ".tsx", ".js", ".mjs", ".cjs", ".jsx", ".json", ".md", ".mdx", ".css", ".txt"}

// packagePath is where an entry of the shell's archive goes, "" when it is not a file of a package an agent reads.
func packagePath(name string) string {
	p := strings.TrimPrefix(name, "./")
	if p == "" || len(p) > maxPackagePath || path.Clean(p) != p || path.IsAbs(p) || p == ".." || strings.HasPrefix(p, "../") ||
		!utf8.ValidString(p) || strings.ContainsFunc(p, unicode.IsControl) {
		return ""
	}
	if !slices.Contains(strings.Split(path.Dir(p), "/"), workspace.NodeModules) || !slices.Contains(readable, strings.ToLower(path.Ext(p))) {
		return ""
	}
	return p
}

// copyPackages reads the shell's tar of its node_modules, which is untrusted, and writes one of plain text files that
// belong to root. Links, devices and all else are left out, so nothing in the copy leads out of it. cut says that it
// reached a limit.
func copyPackages(r io.Reader, w io.Writer) (n int, cut bool, err error) {
	tr, tw := tar.NewReader(r), tar.NewWriter(w)
	dirs, files := map[string]bool{".": true}, map[string]bool{}
	var mkdir func(dir string) (bool, error)
	mkdir = func(dir string) (bool, error) {
		if dirs[dir] || files[dir] {
			return dirs[dir], nil
		}
		if ok, err := mkdir(path.Dir(dir)); !ok || err != nil {
			return false, err
		}
		dirs[dir] = true
		return true, tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: dir + "/", Mode: 0o755, ModTime: time.Unix(0, 0)})
	}
	var total int64
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return n, false, tw.Close()
		}
		if err != nil {
			return n, false, err
		}
		p := packagePath(h.Name)
		if p == "" || h.Typeflag != tar.TypeReg || h.Size > maxPackageFile || files[p] || dirs[p] {
			continue
		}
		if total += h.Size; n == maxPackageFiles || total > maxPackageBytes {
			return n, true, tw.Close()
		}
		if ok, err := mkdir(path.Dir(p)); err != nil {
			return n, false, err
		} else if !ok {
			continue
		}
		files[p] = true
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: p, Mode: 0o444, Size: h.Size, ModTime: time.Unix(0, 0)}); err != nil {
			return n, false, err
		}
		if _, err := io.CopyN(tw, tr, h.Size); err != nil {
			return n, false, err
		}
		n++
	}
}
