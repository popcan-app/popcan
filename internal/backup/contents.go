package backup

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/skillfiles"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	ContentDatabase = "database"
	ContentStorage  = "storage"
	ContentApp      = "app"
	ContentBrowser  = "browser"

	MissingFile     = "missing"
	MissingPhone    = "phone-off"
	MissingApp      = "app-missing"
	MissingTooLarge = "too-large"
	MissingImage    = "newer-image"
	MissingFailed   = "failed"

	dirData     = "agentdata"
	dirStorage  = "storage"
	dirApps     = "appfiles"
	appsFile    = "appfiles.json"
	waitingApps = "restore.apps"
	maxContents = 1000
	maxApps     = 500
)

// BackupContent is one thing a backup holds besides the server's own database, key and skills, or could not take.
type BackupContent struct {
	Kind    string `json:"kind" enum:"database,storage,app,browser"`
	Owner   string `json:"owner" doc:"Whose it is: skill:<slug>, task:<id>, agent:<id> or upload:<id>"`
	App     string `json:"app,omitempty"`
	Path    string `json:"path" doc:"The database, the storage pattern, the file of the app or the browser slot"`
	Files   int    `json:"files"`
	Bytes   int64  `json:"bytes"`
	Missing string `json:"missing,omitempty" enum:"missing,phone-off,app-missing,too-large,newer-image,failed" doc:"Why it is not in the backup"`
}

// BackupApp says who signed an app whose files are in the backup, so they go back into the same app only.
type BackupApp struct {
	Package string   `json:"package"`
	Signers []string `json:"signers,omitempty"`
}

// Pack takes the files of one backup.
type Pack interface {
	// Dir is a private folder for files that have to be copied first; it is gone when the backup ends.
	Dir() string
	Database(o agentdata.Owner, file string, f *os.File) error
	Storage(slug, p string, f *os.File) error
	App(pkg, p string, f *os.File) error
	Signed(a BackupApp)
	List(c BackupContent)
}

// Source puts what the skills declared into a backup. An error ends the backup; a thing that is not there is listed as missing.
type Source interface {
	Collect(ctx context.Context, p Pack) error
}

type pack struct {
	w        *writer
	dir      string
	seen     map[string]bool
	dirs     map[string]bool
	apps     []BackupApp
	contents []BackupContent
}

func (p *pack) Dir() string { return p.dir }

// add takes a name once. A file that changed into a folder while the backup was made is taken as what it was first.
func (p *pack) add(name string, f *os.File) error {
	c, ok := cleanName(name)
	if !ok || c != name {
		return ErrInvalid
	}
	if p.seen[name] || p.dirs[name] {
		return nil
	}
	var above []string
	for d := path.Dir(name); d != "."; d = path.Dir(d) {
		if p.seen[d] {
			return nil
		}
		above = append(above, d)
	}
	for _, d := range above {
		p.dirs[d] = true
	}
	p.seen[name] = true
	return p.w.addOpen(name, f)
}

func (p *pack) Database(o agentdata.Owner, file string, f *os.File) error {
	return p.add(path.Join(dirData, o.Kind, o.ID, file+".db"), f)
}

func (p *pack) Storage(slug, name string, f *os.File) error {
	return p.add(dirStorage+"/"+slug+"/"+name, f)
}

func (p *pack) App(pkg, name string, f *os.File) error {
	return p.add(dirApps+"/"+pkg+"/"+name, f)
}

func (p *pack) Signed(a BackupApp) {
	if len(p.apps) < maxApps && !slices.ContainsFunc(p.apps, func(x BackupApp) bool { return x.Package == a.Package }) {
		p.apps = append(p.apps, a)
	}
}

func (p *pack) List(c BackupContent) {
	if len(p.contents) < maxContents {
		p.contents = append(p.contents, c)
	}
}

func decodeContents(s string) []BackupContent {
	var out []BackupContent
	if json.Unmarshal([]byte(s), &out) != nil || out == nil {
		return []BackupContent{}
	}
	return out
}

// declaredName reports whether a name belongs to one of the folders of format 2, checked by the rules of its folder.
func declaredName(c string) bool {
	root, rest, _ := strings.Cut(c, "/")
	owner, file, ok := strings.Cut(rest, "/")
	if !ok {
		return false
	}
	switch root {
	case dirData:
		id, name, ok := strings.Cut(file, "/")
		base, db := strings.CutSuffix(name, ".db")
		return ok && db && agentdata.Owner{Kind: owner, ID: id}.Valid() && agentdata.ValidFile(base)
	case dirStorage:
		return skillfiles.ValidSlug(owner) && declare.ValidPath(file)
	case dirApps:
		return deviceapi.ValidPackage(owner) && deviceapi.ValidAppDataPath(file)
	}
	return false
}

func cleanApps(in []BackupApp) []BackupApp {
	var out []BackupApp
	for _, a := range in {
		if len(out) < maxApps && deviceapi.ValidPackage(a.Package) {
			out = append(out, a)
		}
	}
	return out
}

func filesUnder(root *os.Root, dir string) ([]string, error) {
	var out []string
	err := fs.WalkDir(root.FS(), dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && p == dir {
				return nil
			}
			return err
		}
		if d.Type().IsRegular() {
			out = append(out, p)
		}
		return nil
	})
	return out, err
}

func shift(root *os.Root, from, to string) error {
	if _, err := root.Lstat(from); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err := root.MkdirAll(path.Dir(to), 0o700); err != nil {
		return err
	}
	return root.Rename(from, to)
}

// fileInTheWay moves a file away that stands where name needs a folder.
func fileInTheWay(root *os.Root, name string) error {
	segs := strings.Split(name, "/")
	for i := 1; i < len(segs); i++ {
		p := strings.Join(segs[:i], "/")
		st, err := root.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if st.Mode().IsRegular() {
			return shift(root, p, "restore.previous/"+p)
		}
	}
	return nil
}

// applyDeclared puts each database and stored file of the backup in the place of the one there now, which goes to
// restore.previous. What the backup does not hold stays as it is.
func applyDeclared(dataDir string) error {
	root, err := os.OpenRoot(dataDir)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, dir := range []string{dirData, dirStorage} {
		files, err := filesUnder(root, "restore/"+dir)
		if err != nil {
			return err
		}
		for _, f := range files {
			name := strings.TrimPrefix(f, "restore/")
			if err := fileInTheWay(root, name); err != nil {
				return err
			}
			old := []string{name}
			if dir == dirData {
				for _, side := range agentdata.Sides {
					old = append(old, name+side)
				}
			}
			for _, o := range old {
				if err := shift(root, o, "restore.previous/"+o); err != nil {
					return err
				}
			}
			if err := shift(root, f, name); err != nil {
				return err
			}
		}
	}
	pictures, err := filesUnder(root, "restore/"+dirPictures)
	if err != nil {
		return err
	}
	for _, f := range pictures {
		if err := shift(root, f, strings.TrimPrefix(f, "restore/")); err != nil {
			return err
		}
	}
	if err := shift(root, "restore/"+dirApps, waitingApps+"/files"); err != nil {
		return err
	}
	return shift(root, "restore/"+appsFile, waitingApps+"/apps.json")
}

// AppRestorer writes restored files back into an app on the phone. ErrAppWaits means later: the phone is off or the app is
// not installed.
type AppRestorer interface {
	RestoreApp(ctx context.Context, a BackupApp, root *os.Root, files []string) error
}

var ErrAppWaits = errors.New("backup: the app is not there yet")

func (s *Service) waitingApps() map[string][]string {
	root, err := os.OpenRoot(filepath.Join(s.data, waitingApps, "files"))
	if err != nil {
		return nil
	}
	defer root.Close()
	files, err := filesUnder(root, ".")
	if err != nil {
		return nil
	}
	out := map[string][]string{}
	for _, f := range files {
		if pkg, rest, ok := strings.Cut(f, "/"); ok && declaredName(dirApps+"/"+f) {
			out[pkg] = append(out[pkg], rest)
		}
	}
	return out
}

// FilesWaiting counts the restored files of apps that are not back on the phone yet.
func (s *Service) FilesWaiting() int {
	n := 0
	for _, f := range s.waitingApps() {
		n += len(f)
	}
	return n
}

// RestoreApps writes the waiting files back, app by app, and forgets those that are done. It answers how many files still wait.
func (s *Service) RestoreApps(ctx context.Context, r AppRestorer) (int, error) {
	if _, err := s.begin(); err != nil {
		return s.FilesWaiting(), nil
	}
	defer s.end()
	dir := filepath.Join(s.data, waitingApps)
	var signed []BackupApp
	if b, err := os.ReadFile(filepath.Join(dir, "apps.json")); err == nil {
		_ = json.Unmarshal(b, &signed)
	}
	var errs []error
	for pkg, files := range s.waitingApps() {
		a := BackupApp{Package: pkg}
		if i := slices.IndexFunc(signed, func(x BackupApp) bool { return x.Package == pkg }); i >= 0 {
			a = signed[i]
		}
		if err := s.restoreApp(ctx, r, a, filepath.Join(dir, "files", pkg), files); err != nil {
			errs = append(errs, err)
		}
	}
	left := s.FilesWaiting()
	if left == 0 {
		errs = append(errs, os.RemoveAll(dir))
	}
	return left, errors.Join(errs...)
}

func (s *Service) restoreApp(ctx context.Context, r AppRestorer, a BackupApp, dir string, files []string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := r.RestoreApp(ctx, a, root, files); err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

func (s *Service) SetSource(src Source) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.source = src
}

func (s *Service) collect(ctx context.Context, id string, w *writer) (*pack, error) {
	p := &pack{w: w, seen: map[string]bool{}, dirs: map[string]bool{}, contents: []BackupContent{}}
	s.mu.Lock()
	src := s.source
	s.mu.Unlock()
	if src == nil {
		return p, nil
	}
	p.dir = filepath.Join(s.dir(), id+".work")
	if err := os.MkdirAll(p.dir, 0o700); err != nil {
		return nil, err
	}
	defer os.RemoveAll(p.dir)
	if err := src.Collect(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *pack) parts() []string {
	var out []string
	for _, x := range []struct{ dir, part string }{{dirData, "agent-data"}, {dirStorage, "storage"}, {dirApps, "app-files"}} {
		for name := range p.seen {
			if strings.HasPrefix(name, x.dir+"/") {
				out = append(out, x.part)
				break
			}
		}
	}
	return out
}

func finish(m Manifest, size, at int64) db.BackupFinishParams {
	parts, _ := json.Marshal(m.Parts)
	devs, _ := json.Marshal(m.Devices)
	contents, _ := json.Marshal(m.Contents)
	return db.BackupFinishParams{FinishedAt: at, Size: size, Parts: string(parts), Devices: string(devs), Contents: string(contents), ID: m.ID}
}
