package places

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

const (
	dirAreas   = "areas"
	dirKeys    = "keys"
	maxKeyFile = 16 << 10
)

var (
	areaForm = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	idForm   = regexp.MustCompile(`^[0-9a-f]{8,64}$`)
)

// GuardKeys keeps copies of the key files of an area in a folder: exactly those of ids, after every change of its keys.
// The files are encrypted by their passwords.
func (b *Book) GuardKeys(a engine.Area, ids []string) error {
	from, to, err := b.guarded(a)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if !idForm.MatchString(id) {
			return engine.ErrInvalid
		}
	}
	files, err := os.ReadDir(from)
	if err != nil {
		return engine.ErrPlaceGone
	}
	keep := map[string][]byte{}
	for _, f := range files {
		if slices.ContainsFunc(ids, func(id string) bool { return strings.HasPrefix(f.Name(), id) }) {
			if raw, ok := keyFile(from, f.Name()); ok {
				keep[f.Name()] = raw
			}
		}
	}
	for _, id := range ids {
		if !slices.ContainsFunc(files, func(f fs.DirEntry) bool { return strings.HasPrefix(f.Name(), id) && keep[f.Name()] != nil }) {
			return engine.ErrKey
		}
	}
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	for name, raw := range keep {
		if err := put(filepath.Join(to, name), raw, 0o600); err != nil {
			return err
		}
	}
	old, err := os.ReadDir(to)
	if err != nil {
		return err
	}
	for _, f := range old {
		if keep[f.Name()] == nil {
			if err := os.Remove(filepath.Join(to, f.Name())); err != nil {
				return err
			}
		}
	}
	return syncDir(to)
}

// MendKeys puts back guarded key files that are missing or broken in the area and answers their ids.
func (b *Book) MendKeys(a engine.Area) ([]string, error) {
	to, from, err := b.guarded(a)
	if err != nil {
		return nil, err
	}
	files, err := os.ReadDir(from)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var back []string
	for _, f := range files {
		raw, ok := keyFile(from, f.Name())
		if !ok {
			continue
		}
		if _, ok := keyFile(to, f.Name()); ok {
			continue
		}
		if len(back) == 0 {
			if err := os.Mkdir(to, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
				return nil, refused(err)
			}
		}
		if err := put(filepath.Join(to, f.Name()), raw, 0o400); err != nil {
			return back, refused(err)
		}
		back = append(back, f.Name())
	}
	return back, nil
}

// DropKeys forgets the copies of an area that is given up.
func (b *Book) DropKeys(area string) error {
	if !areaForm.MatchString(area) {
		return engine.ErrInvalid
	}
	return os.RemoveAll(filepath.Join(b.o.Keys, dirAreas, area))
}

// guarded answers the key folder of an area that is still there, and that of its copies.
func (b *Book) guarded(a engine.Area) (there, here string, err error) {
	if a.Check() != nil || a.Reach.Folder == "" {
		return "", "", engine.ErrInvalid
	}
	if st, err := os.Lstat(filepath.Join(a.Reach.Folder, "config")); err != nil || !st.Mode().IsRegular() {
		return "", "", engine.ErrNoArea
	}
	there = filepath.Join(a.Reach.Folder, dirKeys)
	if st, err := os.Lstat(there); err == nil && !st.IsDir() {
		return "", "", engine.ErrKey
	}
	return there, filepath.Join(b.o.Keys, dirAreas, a.Name), nil
}

// keyFile reads a key file that is whole: restic names each by the hash of its content.
func keyFile(dir, name string) ([]byte, bool) {
	at := filepath.Join(dir, name)
	if st, err := os.Lstat(at); err != nil || !st.Mode().IsRegular() {
		return nil, false
	}
	raw, err := readSmall(at, maxKeyFile)
	sum := sha256.Sum256(raw)
	return raw, err == nil && hex.EncodeToString(sum[:]) == name
}
