package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"net"
	"os"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/skillfiles"
)

const (
	maxAppFile      = 256 << 20
	appFileWait     = 5 * time.Minute
	appRestoreEvery = 10 * time.Second
	appRestoreMax   = 10 * time.Minute
)

var sqliteMagic = []byte("SQLite format 3\x00")

// sqliteSides are the files SQLite keeps next to a database. One left from another copy of the database would damage it.
var sqliteSides = []string{"-wal", "-shm", "-journal"}

type appDataPhone interface {
	Do(ctx context.Context, f func(*deviceapi.Client) error) error
	Socket(ctx context.Context, name string) (net.Conn, error)
}

// backupFiles puts the databases, stored files and app files that skills declared into a backup.
type backupFiles struct {
	inForce func(ctx context.Context) (map[string]declare.Declared, error)
	data    *agentdata.Store
	storage *skillfiles.Store
	phone   appDataPhone
}

func (a *App) backupPhone() appDataPhone {
	if a.Fleet == nil {
		return nil
	}
	return a.Fleet
}

func (b *backupFiles) Collect(ctx context.Context, p backup.Pack) error {
	all, err := b.inForce(ctx)
	if err != nil {
		return err
	}
	if err := b.databases(ctx, p, all); err != nil {
		return err
	}
	phone := &phoneFiles{phone: b.phone, dir: p.Dir()}
	for _, slug := range slices.Sorted(maps.Keys(all)) {
		d := all[slug].Backup
		if d == nil {
			continue
		}
		owner := "skill:" + slug
		for _, glob := range d.Storage {
			if err := b.stored(p, slug, glob); err != nil {
				return err
			}
		}
		for _, a := range d.Apps {
			for _, f := range a.Paths {
				c := backup.BackupContent{Kind: backup.ContentApp, Owner: owner, App: a.App, Path: f}
				if err := phone.take(ctx, p, &c); err != nil {
					return err
				}
				p.List(c)
			}
		}
		for _, s := range d.BrowserSlots {
			p.List(backup.BackupContent{Kind: backup.ContentBrowser, Owner: owner, Path: s, Missing: backup.MissingImage})
		}
	}
	return nil
}

func (b *backupFiles) databases(ctx context.Context, p backup.Pack, all map[string]declare.Declared) error {
	owners, err := b.data.Owners()
	if err != nil {
		return err
	}
	for _, o := range owners {
		if d := all[o.Owner.ID].Backup; o.Owner.Kind == "skill" && d != nil && d.NoDatabases {
			continue
		}
		for _, f := range o.Files {
			c := backup.BackupContent{Kind: backup.ContentDatabase, Owner: o.Owner.String(), Path: f.Name}
			snap, err := b.data.Export(ctx, o.Owner, f.Name)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				c.Missing = backup.MissingFailed
				p.List(c)
				continue
			}
			err = errors.Join(sized(&c, snap), p.Database(o.Owner, f.Name, snap))
			_ = snap.Close()
			if err != nil {
				return err
			}
			p.List(c)
		}
	}
	return nil
}

func sized(c *backup.BackupContent, f *os.File) error {
	st, err := f.Stat()
	if err != nil {
		return err
	}
	c.Files++
	c.Bytes += st.Size()
	return nil
}

func (b *backupFiles) stored(p backup.Pack, slug, glob string) error {
	c := backup.BackupContent{Kind: backup.ContentStorage, Owner: "skill:" + slug, Path: glob}
	files, err := b.storage.Matching(slug, []string{glob})
	if err != nil && !errors.Is(err, skillfiles.ErrNotFound) {
		c.Missing = backup.MissingFailed
		p.List(c)
		return nil
	}
	for _, f := range files {
		r, _, err := b.storage.Open(slug, f.Path)
		if err != nil {
			continue
		}
		err = errors.Join(sized(&c, r), p.Storage(slug, f.Path, r))
		_ = r.Close()
		if err != nil {
			return err
		}
	}
	p.List(c)
	return nil
}

// phoneFiles copies files of apps off the phone. The app is frozen while a file is copied, so a database and its log fit together.
type phoneFiles struct {
	phone  appDataPhone
	dir    string
	asked  bool
	listed map[string][]string
	off    bool
	old    bool
}

func (f *phoneFiles) packages(ctx context.Context) {
	if f.asked {
		return
	}
	f.asked = true
	if f.phone == nil {
		f.off = true
		return
	}
	signers, err := installedSigners(ctx, f.phone)
	f.listed, f.off = signers, err != nil
	if !f.off {
		f.off = f.phone.Do(ctx, func(c *deviceapi.Client) error {
			f.old = !c.Hello().Has("appdata") || !c.Hello().Has(deviceapi.FeatureAppFreeze)
			return nil
		}) != nil
	}
}

func installedSigners(ctx context.Context, phone appDataPhone) (map[string][]string, error) {
	out := map[string][]string{}
	err := phone.Do(ctx, func(c *deviceapi.Client) error {
		ps, err := c.Packages(ctx, true)
		for _, p := range ps {
			out[p.Package] = p.Signers
		}
		return err
	})
	return out, err
}

func (f *phoneFiles) take(ctx context.Context, p backup.Pack, c *backup.BackupContent) error {
	f.packages(ctx)
	signers, installed := f.listed[c.App]
	switch {
	case f.off:
		c.Missing = backup.MissingPhone
		return nil
	case !installed:
		c.Missing = backup.MissingApp
		return nil
	case f.old || len(signers) == 0:
		c.Missing = backup.MissingImage
		return nil
	}
	thaw, err := freeze(ctx, f.phone, c.App)
	defer thaw()
	if err != nil {
		c.Missing = backup.MissingFailed
		return nil
	}
	file, missing, err := f.copy(ctx, c.App, c.Path)
	if err != nil || missing != "" {
		c.Missing = missing
		return err
	}
	defer file.Close()
	files, names := []*os.File{file}, []string{c.Path}
	if isSQLite(file) {
		for _, side := range []string{"-wal", "-journal"} {
			log, missing, err := f.copy(ctx, c.App, c.Path+side)
			switch {
			case err != nil:
				return err
			case missing == "":
				defer log.Close()
				files, names = append(files, log), append(names, c.Path+side)
			case missing != backup.MissingFile:
				c.Missing = missing
				return nil
			}
		}
	}
	p.Signed(backup.BackupApp{Package: c.App, Signers: signers})
	for i, x := range files {
		if err := errors.Join(sized(c, x), p.App(c.App, names[i], x)); err != nil {
			return err
		}
	}
	return nil
}

func freeze(ctx context.Context, phone appDataPhone, pkg string) (thaw func(), err error) {
	set := func(ctx context.Context, on bool) error {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		return phone.Do(ctx, func(c *deviceapi.Client) error {
			_, err := c.FreezeApp(ctx, pkg, 0, on)
			return err
		})
	}
	err = set(ctx, true)
	return func() { _ = set(context.WithoutCancel(ctx), false) }, err
}

func isSQLite(f *os.File) bool {
	head := make([]byte, len(sqliteMagic))
	_, err := f.ReadAt(head, 0)
	return err == nil && bytes.Equal(head, sqliteMagic)
}

// copy brings one file over. A file that can't be had is named by why; only trouble on the server is an error.
func (f *phoneFiles) copy(ctx context.Context, pkg, path string) (*os.File, string, error) {
	ctx, cancel := context.WithTimeout(ctx, appFileWait)
	defer cancel()
	conn, err := f.phone.Socket(ctx, "appdata")
	if err != nil {
		return nil, backup.MissingFailed, nil
	}
	defer conn.Close()
	info, r, err := deviceapi.ReadAppDataFile(ctx, conn, deviceapi.AppDataRead{Package: pkg, Path: path})
	switch {
	case deviceapi.Code(err) == "not_found":
		return nil, backup.MissingFile, nil
	case err != nil:
		return nil, backup.MissingFailed, nil
	case info.Size > maxAppFile:
		return nil, backup.MissingTooLarge, nil
	}
	out, err := os.CreateTemp(f.dir, "app-")
	if err != nil {
		return nil, "", err
	}
	_ = os.Remove(out.Name())
	if _, err := io.Copy(out, r); err != nil {
		_ = out.Close()
		return nil, backup.MissingFailed, nil
	}
	if _, err := out.Seek(0, io.SeekStart); err != nil {
		_ = out.Close()
		return nil, "", err
	}
	return out, "", nil
}

// appFilesBack writes restored files into the app they came from. The app is stopped for it.
type appFilesBack struct {
	phone appDataPhone
	// installing says that an app is being installed right now.
	installing func(pkg string) bool
}

var errOtherSigner = errors.New("the installed app is signed by someone else, so its files stay on the server")

func (b appFilesBack) RestoreApp(ctx context.Context, a backup.BackupApp, root *os.Root, files []string) error {
	if b.installing != nil && b.installing(a.Package) {
		return backup.ErrAppWaits
	}
	listed, err := installedSigners(ctx, b.phone)
	if err != nil {
		return backup.ErrAppWaits
	}
	signers, ok := listed[a.Package]
	if !ok {
		return backup.ErrAppWaits
	}
	if !slices.ContainsFunc(a.Signers, func(s string) bool { return slices.Contains(signers, s) }) {
		return errOtherSigner
	}
	ctx, cancel := context.WithTimeout(ctx, appFileWait)
	defer cancel()
	if err := b.phone.Do(ctx, func(c *deviceapi.Client) error { return c.StopApp(ctx, a.Package) }); err != nil {
		return err
	}
	for _, f := range files {
		if err := b.write(ctx, a.Package, root, f); err != nil {
			return err
		}
	}
	return nil
}

func (b appFilesBack) write(ctx context.Context, pkg string, root *os.Root, name string) error {
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if isSQLite(f) {
		err := b.phone.Do(ctx, func(c *deviceapi.Client) error {
			for _, side := range sqliteSides {
				if _, kept := root.Lstat(name + side); kept == nil {
					continue
				}
				if err := c.DeleteAppDataFile(ctx, pkg, name+side); err != nil && deviceapi.Code(err) != "not_found" {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	conn, err := b.phone.Socket(ctx, "appdata")
	if err != nil {
		return err
	}
	defer conn.Close()
	return deviceapi.WriteAppDataFile(ctx, conn, pkg, name, st.Size(), f)
}

// onlyWaits is true when nothing worse happened than an app that is not there yet.
func onlyWaits(err error) bool {
	if all, ok := err.(interface{ Unwrap() []error }); ok {
		return !slices.ContainsFunc(all.Unwrap(), func(e error) bool { return !onlyWaits(e) })
	}
	return err == nil || errors.Is(err, backup.ErrAppWaits)
}

// nextRestoreTry waits longer after each failure: a try stops the app.
func nextRestoreTry(last time.Duration, err error) time.Duration {
	if onlyWaits(err) {
		return appRestoreEvery
	}
	return min(last*2, appRestoreMax)
}

func (a *App) restoreAppFiles(ctx context.Context) {
	phone := a.backupPhone()
	if phone == nil {
		return
	}
	wait, said := appRestoreEvery, ""
	for {
		left, err := a.Surfaces.Backups.RestoreApps(ctx, appFilesBack{phone, a.Installs.Installing})
		if left == 0 {
			return
		}
		if !onlyWaits(err) && err.Error() != said {
			said = err.Error()
			a.Log.Warn("restored files of an app could not be put back on the phone yet", "err", err)
		}
		wait = nextRestoreTry(wait, err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
