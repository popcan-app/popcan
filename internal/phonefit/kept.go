package phonefit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
)

const keptList = "list.json"

// saved is an app whose files were put aside. File n of it is named by its place in the list and n.
type saved struct {
	Package string      `json:"package"`
	Code    int64       `json:"code"`
	Signers []string    `json:"signers"`
	Files   []savedFile `json:"files"`
}

type savedFile struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
}

func keptName(app, file int) string { return strconv.Itoa(app) + "-" + strconv.Itoa(file) + ".apk" }

// save writes the list last, so files without one are of a job that was cut off.
func (t *tree) save(apps []installed) error {
	to, err := os.OpenRoot(t.kept)
	if err != nil {
		return err
	}
	defer func() { _ = to.Close() }()
	if err := to.Remove(keptList); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	list := []saved{}
	for _, a := range apps {
		if a.Fate != Runs || len(a.apks) == 0 || len(a.Signers) == 0 || !slices.Contains(t.job.Kept, a.Package) {
			continue
		}
		s := saved{Package: a.Package, Code: a.Code, Signers: a.Signers}
		for i, n := range a.apks {
			sum, err := t.aside(path.Join(a.dir, n), to, keptName(len(list), i))
			if err != nil {
				return err
			}
			s.Files = append(s.Files, savedFile{n, sum})
		}
		list = append(list, s)
	}
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	f, err := to.Create(keptList)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	return errors.Join(err, syncAll(f), f.Close())
}

func (t *tree) aside(apk string, to *os.Root, name string) (string, error) {
	from, err := t.Open(apk)
	if err != nil {
		return "", err
	}
	defer func() { _ = from.Close() }()
	f, err := to.Create(name)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), from)
	return hex.EncodeToString(h.Sum(nil)), errors.Join(err, f.Close())
}

// readKept is empty when nothing whole lies there.
func readKept(dir string) []saved {
	b, err := os.ReadFile(path.Join(dir, keptList))
	var list []saved
	if err != nil || json.Unmarshal(b, &list) != nil {
		return nil
	}
	return list
}

func (t *tree) saved(a installed) []string {
	if !slices.Contains(t.job.Kept, a.Package) {
		return nil
	}
	i := slices.IndexFunc(t.had, func(s saved) bool {
		return s.Package == a.Package && s.Code == a.Code && len(a.Signers) > 0 && slices.Equal(s.Signers, a.Signers)
	})
	if i < 0 {
		return nil
	}
	out := []string{}
	for _, f := range t.had[i].Files {
		if f.Name != path.Base(f.Name) || !strings.HasSuffix(f.Name, ".apk") {
			return nil
		}
		out = append(out, f.Name)
	}
	return out
}

// restore puts the files of an app that were put aside in place of those it has.
func (t *tree) restore(a installed) ([]string, error) {
	files := t.saved(a)
	i := slices.IndexFunc(t.had, func(s saved) bool { return s.Package == a.Package })
	if len(files) == 0 || i < 0 {
		return nil, ErrSwap
	}
	from, err := os.OpenRoot(t.kept)
	if err != nil {
		return nil, err
	}
	defer func() { _ = from.Close() }()
	like := a.dir
	if len(a.apks) > 0 {
		like = path.Join(a.dir, a.apks[0])
	}
	st, err := t.Lstat(like)
	if err != nil {
		return nil, err
	}
	for n, name := range files {
		if err := t.back(from, keptName(i, n), path.Join(a.dir, name)+".new", st, t.had[i].Files[n].SHA256); err != nil {
			return nil, err
		}
	}
	for _, n := range a.apks {
		if err := t.Remove(path.Join(a.dir, n)); err != nil {
			return nil, err
		}
	}
	for _, name := range files {
		if err := t.Rename(path.Join(a.dir, name)+".new", path.Join(a.dir, name)); err != nil {
			return nil, err
		}
	}
	return files, nil
}

func (t *tree) back(from *os.Root, name, to string, like fs.FileInfo, sum string) error {
	f, err := from.Open(name)
	if err != nil {
		return errors.Join(ErrSwap, err)
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if err := t.write(to, io.TeeReader(f, h), like, like.Mode().Perm()&0o666); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != sum {
		return errors.Join(ErrSwap, t.Remove(to))
	}
	return nil
}
