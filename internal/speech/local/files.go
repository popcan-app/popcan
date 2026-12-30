package local

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

const (
	cardEnd = ".voice.json"

	dirFiles   = "files"
	dirParts   = "parts"
	dirSets    = "sets"
	dirSmall   = "small"
	dirSockets = "run"
	dirTrial   = "run-trial"
	dirBrowser = "browser"
)

// folders is what lies on the disk. Every file of a model lies once in files under its checksum. A set is what one version of the
// program sees: hard links to them under the names of its list, and the cards of the voices in use.
type folders struct{ root string }

func (d folders) at(name ...string) string {
	return filepath.Join(append([]string{d.root}, name...)...)
}

func (d folders) set(version string) string { return d.at(dirSets, version) }

var ownFolders = []string{dirFiles, dirParts, dirSets, dirSmall, dirSockets, dirTrial, dirBrowser}

// strays removes what is not of this package.
func (d folders) strays() error {
	found, err := os.ReadDir(d.root)
	for _, e := range found {
		if !slices.Contains(ownFolders, e.Name()) {
			err = errors.Join(err, os.RemoveAll(d.at(e.Name())))
		}
	}
	return err
}

func (d folders) make() error {
	for _, name := range ownFolders {
		if err := os.MkdirAll(d.at(name), 0o755); err != nil {
			return err
		}
	}
	return nil
}

func (d folders) has(f file) bool {
	st, err := os.Stat(d.at(dirFiles, f.SHA256))
	return err == nil && st.Mode().IsRegular() && st.Size() == f.Bytes
}

func (d folders) hasModel(m *model) bool {
	return !slices.ContainsFunc(m.Files, func(f file) bool { return !d.has(f) })
}

// link shows the files of a model to a version.
func (d folders) link(version string, m *model) error {
	for _, f := range m.Files {
		from, to := d.at(dirFiles, f.SHA256), filepath.Join(d.set(version), filepath.FromSlash(f.File))
		if a, err := os.Stat(from); err != nil {
			return err
		} else if b, err := os.Stat(to); err == nil && os.SameFile(a, b) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		part := d.at(dirParts, "link-"+f.SHA256)
		if err := os.Remove(part); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := errors.Join(os.Link(from, part), os.Rename(part, to)); err != nil {
			return err
		}
	}
	return nil
}

// cards leaves the cards of these voices and no others: the program speaks a language with the first one it finds.
func (d folders) cards(version string, voices []*listVoice) error {
	dir := d.set(version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	found, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range found {
		id, card := strings.CutSuffix(e.Name(), cardEnd)
		if card && !slices.ContainsFunc(voices, func(v *listVoice) bool { return v.ID == id }) {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
	}
	for _, v := range voices {
		if err := d.write(filepath.Join(dir, v.ID+cardEnd), v.Card); err != nil {
			return err
		}
	}
	return nil
}

func (d folders) write(to string, b []byte) error {
	part := d.at(dirParts, filepath.Base(to))
	return errors.Join(os.WriteFile(part, b, 0o644), os.Rename(part, to))
}

// drop takes files away that no model of keep has, first from the set of a version and then from the disk.
func (d folders) drop(version string, gone []*model, keep []*model) error {
	kept := map[string]bool{}
	for _, m := range keep {
		for _, f := range m.Files {
			kept[f.SHA256] = true
		}
	}
	var errs []error
	remove := func(path string) {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	for _, m := range gone {
		for _, f := range m.Files {
			if kept[f.SHA256] {
				continue
			}
			at := filepath.Join(d.set(version), filepath.FromSlash(f.File))
			remove(at)
			if dir := filepath.Dir(at); dir != d.set(version) {
				_ = os.Remove(dir)
			}
			remove(d.at(dirFiles, f.SHA256))
			_, sum := f.arrives()
			remove(d.at(dirParts, sum))
		}
	}
	return errors.Join(errs...)
}

// tidy leaves the set of one version and the files its list knows, and forgets downloads nobody goes on with.
func (d folders) tidy(l *List) error {
	known := map[string]bool{}
	for _, m := range l.Models {
		for _, f := range m.Files {
			known[f.SHA256] = true
		}
	}
	var errs []error
	clear := func(dir string, keep func(string) bool) {
		found, err := os.ReadDir(d.at(dir))
		errs = append(errs, err)
		for _, e := range found {
			if !keep(e.Name()) {
				errs = append(errs, os.RemoveAll(d.at(dir, e.Name())))
			}
		}
	}
	clear(dirSets, func(n string) bool { return n == l.Version })
	clear(dirBrowser, func(n string) bool { return n == l.Version })
	clear(dirFiles, func(n string) bool { return known[n] })
	clear(dirParts, func(string) bool { return false })
	return errors.Join(errs...)
}

func (d folders) free() int64 {
	var st syscall.Statfs_t
	if syscall.Statfs(d.root, &st) != nil {
		return 0
	}
	return int64(min(st.Bavail*uint64(st.Bsize), 1<<62))
}
