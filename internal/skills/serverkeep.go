package skills

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"

	"github.com/popcan-app/popcan/internal/workspace"
)

// KeepServerFiles gives the workspace in dir the server/ of the one in from, with every version a plan names. A restore
// leaves the apps on the server as they are, so their files stay too.
func KeepServerFiles(from, dir string, now func() time.Time) error {
	if _, err := os.Stat(filepath.Join(from, git.GitDirName)); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	was, err := OpenRepo(from, now)
	if err != nil {
		return err
	}
	is, err := OpenRepo(dir, now)
	if err != nil {
		return err
	}
	before, err := was.main()
	if err != nil {
		return err
	}
	after, err := is.main()
	if err != nil {
		return err
	}
	other := func(p string, _ workspace.Blob) bool { return !inServer(p) }
	mine, theirs := maps.Clone(before), maps.Clone(after)
	maps.DeleteFunc(mine, other)
	maps.DeleteFunc(theirs, other)
	if len(mine) == 0 && len(theirs) == 0 {
		return nil
	}
	if err := addObjects(filepath.Join(from, git.GitDirName, "objects"), filepath.Join(dir, git.GitDirName, "objects")); err != nil {
		return err
	}
	if maps.Equal(mine, theirs) {
		return nil
	}
	if is, err = OpenRepo(dir, now); err != nil {
		return err
	}
	_, err = is.change("server", "Keep the files of the server apps after a restore", "Popcan", func(t workspace.Tree) error {
		maps.DeleteFunc(t, func(p string, _ workspace.Blob) bool { return inServer(p) })
		maps.Copy(t, mine)
		return nil
	})
	return err
}

// DropServerFiles removes the files of every app from main, so that no app of the next owner begins with them.
func (s *Service) DropServerFiles() error {
	s.repo.mu.Lock()
	defer s.repo.mu.Unlock()
	_, err := s.repo.change("server", "Delete the files of the server apps", "Popcan", func(t workspace.Tree) error {
		maps.DeleteFunc(t, func(p string, _ workspace.Blob) bool { return inServer(p) })
		return nil
	})
	return err
}

// addObjects brings along what the other repository lacks. The name of an object is the hash of what is in it.
func addObjects(from, to string) error {
	return filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		name, err := filepath.Rel(from, p)
		if err != nil || strings.HasPrefix(name, "info") || strings.HasPrefix(d.Name(), "tmp") {
			return err
		}
		at := filepath.Join(to, name)
		if _, err := os.Lstat(at); err == nil {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
			return err
		}
		return os.Link(p, at)
	})
}
