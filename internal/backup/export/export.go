// Package export packs areas into one file for another server, a plain tar, and takes such a file apart again.
package export

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	// Ending of the files, and Areas the folder in them. Each area lies in it under the name of its thing.
	Ending = ".popcan"
	Areas  = "areas"

	block    = 512
	trailer  = 2 * block
	maxFiles = 2_000_000
)

var (
	// ErrOther is a file that is no backup of Popcan.
	ErrOther = errors.New("export: not a backup of Popcan")
	// ErrCut is one whose end is missing.
	ErrCut = errors.New("export: the end of the file is missing")

	fileForm  = regexp.MustCompile(`^areas/([a-z0-9][a-z0-9-]{0,62})/(config|(keys|snapshots|index)/[0-9a-f]{64}|data/[0-9a-f]{2}/[0-9a-f]{64})$`)
	dirForm   = regexp.MustCompile(`^areas(/[a-z0-9][a-z0-9-]{0,62}(/(keys|snapshots|index|locks|data(/[0-9a-f]{2})?))?)?/?$`)
	thingForm = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
)

// NameOf is the name of a file made at that time.
func NameOf(at time.Time) string { return "popcan-" + at.Format(time.DateOnly) + Ending }

// Valid says whether a name can be that of a file for moving.
func Valid(name string) bool {
	return strings.HasSuffix(name, Ending) && len(name) > len(Ending) && len(name) <= 200 && name[0] != '.' && !strings.ContainsAny(name, "/\\\x00") && name == filepath.Base(name)
}

type piece struct {
	at   int64
	size int64
	head []byte
	file string
}

// File is the tar of areas as if it lay on the disk. Reading it anywhere, and again after a line that broke, needs no
// room. The areas must not change meanwhile.
type File struct {
	pieces []piece
	size   int64
}

func (f *File) Size() int64 { return f.size }

// Pack lists the areas below dir, one folder for each thing.
func Pack(dir string, things ...string) (*File, error) {
	f := &File{}
	for _, thing := range append([]string{""}, things...) {
		if thing != "" && !thingForm.MatchString(thing) {
			return nil, fs.ErrInvalid
		}
		if thing == "" {
			if err := f.add(Areas, dir, true); err != nil {
				return nil, err
			}
			continue
		}
		root := filepath.Join(dir, thing)
		if err := filepath.WalkDir(root, func(at string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(dir, at)
			if err != nil {
				return err
			}
			name := path.Join(Areas, filepath.ToSlash(rel))
			switch {
			case d.IsDir() && dirForm.MatchString(name), d.Type().IsRegular() && fileForm.MatchString(name):
				return f.add(name, at, d.IsDir())
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	f.pieces = append(f.pieces, piece{at: f.size, size: trailer, head: make([]byte, trailer)})
	f.size += trailer
	return f, nil
}

func (f *File) add(name, at string, dir bool) error {
	st, err := os.Lstat(at)
	if err != nil {
		return err
	}
	h := &tar.Header{Name: name, Mode: 0o600, Size: st.Size(), ModTime: st.ModTime().Truncate(time.Second), Typeflag: tar.TypeReg, Format: tar.FormatPAX}
	if dir {
		h.Name, h.Mode, h.Size, h.Typeflag = name+"/", 0o700, 0, tar.TypeDir
	}
	var b bytes.Buffer
	if err := tar.NewWriter(&b).WriteHeader(h); err != nil {
		return err
	}
	f.pieces = append(f.pieces, piece{at: f.size, size: int64(b.Len()), head: b.Bytes()})
	f.size += int64(b.Len())
	if h.Size == 0 {
		return nil
	}
	f.pieces = append(f.pieces, piece{at: f.size, size: h.Size, file: at})
	f.size += h.Size
	if rest := h.Size % block; rest != 0 {
		f.pieces = append(f.pieces, piece{at: f.size, size: block - rest, head: make([]byte, block-rest)})
		f.size += block - rest
	}
	return nil
}

func (f *File) ReadAt(b []byte, off int64) (int, error) {
	if off < 0 {
		return 0, fs.ErrInvalid
	}
	i, _ := slices.BinarySearchFunc(f.pieces, off, func(p piece, off int64) int {
		switch {
		case p.at+p.size <= off:
			return -1
		case p.at > off:
			return 1
		}
		return 0
	})
	n := 0
	for ; n < len(b) && i < len(f.pieces); i++ {
		p := f.pieces[i]
		from := off + int64(n) - p.at
		want := b[n:min(int64(len(b)), int64(n)+p.size-from)]
		if p.file == "" {
			n += copy(want, p.head[from:])
			continue
		}
		got, err := readFile(p.file, want, from)
		n += got
		if err != nil {
			return n, err
		}
	}
	if n < len(b) {
		return n, io.EOF
	}
	return n, nil
}

func readFile(name string, b []byte, from int64) (int, error) {
	r, err := os.Open(name)
	if err != nil {
		return 0, err
	}
	defer r.Close()
	n, err := r.ReadAt(b, from)
	if n == len(b) {
		return n, nil
	}
	return n, errors.Join(io.ErrUnexpectedEOF, err)
}

// Looks says whether a file that begins with head can be a file for moving. It wants the first 512 bytes.
func Looks(head []byte) bool {
	if len(head) < block || string(head[257:262]) != "ustar" {
		return false
	}
	name, _, _ := bytes.Cut(head[:100], []byte{0})
	return dirForm.Match(name)
}

type counted struct {
	ctx  context.Context //nolint:containedctx // it stops one unpacking
	r    io.Reader
	n    int64
	said func(int64)
}

func (c *counted) Read(b []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := c.r.Read(b)
	c.n += int64(n)
	if c.said != nil {
		c.said(c.n)
	}
	return n, err
}

// Unpack writes the areas of a file into dir, which must not be there yet, and answers the things they are of. Names
// restic does not give are refused, and nothing in the file says who owns what is written.
func Unpack(ctx context.Context, src *os.File, dir string, said func(int64)) ([]string, error) {
	st, err := src.Stat()
	if err != nil {
		return nil, err
	}
	head := make([]byte, block)
	if n, err := src.ReadAt(head, 0); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	} else if n < block || !Looks(head) {
		return nil, ErrOther
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return nil, err
	}
	in := &counted{ctx: ctx, r: io.NewSectionReader(src, 0, st.Size()), said: said}
	t := tar.NewReader(in)
	var things []string
	for files := 0; ; files++ {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, broken(ctx, err)
		}
		if files > maxFiles {
			return nil, ErrOther
		}
		thing, err := unpack(dir, h, t)
		if err != nil {
			return nil, broken(ctx, err)
		}
		if thing != "" && !slices.Contains(things, thing) {
			things = append(things, thing)
		}
	}
	if !ends(src, st.Size()) {
		return nil, ErrCut
	}
	if len(things) == 0 {
		return nil, ErrOther
	}
	return things, nil
}

func broken(ctx context.Context, err error) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, io.ErrUnexpectedEOF):
		return ErrCut
	case errors.Is(err, tar.ErrHeader):
		return ErrOther
	}
	return err
}

// ends finds the two empty blocks a whole tar ends with.
func ends(src io.ReaderAt, size int64) bool {
	b := make([]byte, trailer)
	if size < trailer {
		return false
	}
	_, err := src.ReadAt(b, size-trailer)
	return (err == nil || errors.Is(err, io.EOF)) && bytes.Count(b, []byte{0}) == trailer
}

// sparse finds a file whose holes would fill the disk with more than what came.
func sparse(h *tar.Header) bool {
	for k := range h.PAXRecords {
		if strings.HasPrefix(k, "GNU.sparse.") {
			return true
		}
	}
	return false
}

func unpack(dir string, h *tar.Header, r io.Reader) (string, error) {
	rel, _ := strings.CutPrefix(path.Clean(h.Name), Areas)
	at := filepath.Join(dir, filepath.FromSlash(rel))
	if h.Typeflag == tar.TypeDir && dirForm.MatchString(h.Name) {
		return "", os.MkdirAll(at, 0o700)
	}
	m := fileForm.FindStringSubmatch(h.Name)
	if h.Typeflag != tar.TypeReg || m == nil || sparse(h) {
		return "", fmt.Errorf("%w: a file no area has", ErrOther)
	}
	if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
		return "", err
	}
	f, err := os.OpenFile(at, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(f, r)
	if err = errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	if m[2] == "config" {
		return m[1], nil
	}
	return "", nil
}
