package shelf

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/backup/places"
)

var ErrNotEmpty = errors.New("shelf: this folder is not empty")

// Export writes the shelf into an empty folder, as a disk of another server has its backups. With deleted, what was put
// aside comes along, and the oldest of two files wins: whoever deleted one may have put another in its place.
func (s *Server) Export(ctx context.Context, to string, deleted bool) (files int, err error) {
	if err := os.MkdirAll(to, 0o700); err != nil {
		return 0, err
	}
	if list, err := os.ReadDir(to); err != nil || len(list) > 0 {
		return 0, errors.Join(err, ErrNotEmpty)
	}
	from := []string{}
	if deleted {
		days, err := os.ReadDir(s.at(gone))
		if ignore(err) != nil {
			return 0, err
		}
		for _, d := range days {
			from = append(from, s.at(gone, d.Name()))
		}
		slices.Sort(from)
	}
	for _, root := range append(from, s.at(areas)) {
		err := filepath.WalkDir(root, func(at string, d fs.DirEntry, err error) error {
			if err = errors.Join(ignore(err), ctx.Err()); err != nil || d == nil || !d.Type().IsRegular() {
				return err
			}
			name, err := filepath.Rel(root, at)
			if err != nil {
				return err
			}
			if area, inside, ok := cut(filepath.ToSlash(name)); !ok || area == "" || strings.HasPrefix(inside, "locks/") {
				return nil
			}
			wrote, err := copied(at, filepath.Join(to, name))
			if wrote {
				files++
			}
			return err
		})
		if err != nil {
			return files, err
		}
	}
	servers, err := os.ReadDir(to)
	if err != nil {
		return files, err
	}
	for _, d := range servers {
		if err := places.Marked(filepath.Join(to, d.Name())); err != nil {
			return files, err
		}
	}
	return files, nil
}

func copied(from, to string) (wrote bool, err error) {
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return false, err
	}
	in, err := os.Open(from)
	if err != nil {
		return false, ignore(err)
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = io.Copy(out, in)
	return true, errors.Join(err, out.Sync(), out.Close())
}
