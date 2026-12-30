package backup

import (
	"archive/tar"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	appList    = engine.VolumeFolder + "/system/packages.xml"
	maxAppList = 32 << 20
	keptApp    = "app.tar"
	factsFile  = "app.json"

	// appMost is how long the phone may take for the data of one app.
	appMost     = time.Hour
	mostEntries = 500000
	mostDepth   = 64
	roomEvery   = 64 << 20
	tarBlock    = 512
	tarEnd      = 2 * tarBlock
)

// ErrPhoneAway answers a phone that is off or out of reach.
var ErrPhoneAway = errPhoneAway

// AppFacts is an app on the phone. Lineage has the certificates its signer used before.
type AppFacts struct {
	Version          int64
	Signers, Lineage []string
}

// AppMover carries the private data of one app from and to the phone. The app is stopped for it, nothing else is.
type AppMover interface {
	// Installed answers ErrPhoneAway, or ErrOldImage for a phone that cannot do this.
	Installed(ctx context.Context) (map[string]AppFacts, error)
	// Export writes the data of an app and the keys Android keeps for it. An archive that was cut is an error.
	Export(ctx context.Context, pkg string, w io.Writer) error
	// Import puts an archive in place of the data, and with keys of the keys too.
	Import(ctx context.Context, pkg string, size int64, keys bool, r io.Reader) error
}

func (p *Popcan) savedApps(ctx context.Context, a engine.Area, snapshot string) (map[string]savedApp, error) {
	b, err := p.eng.Read(ctx, a, snapshot, appList, maxAppList)
	if err != nil {
		return nil, err
	}
	return appsIn(b)
}

// blockedApp says why the data of an app cannot go to the one that is here now.
func blockedApp(saved savedApp, now AppFacts, there bool) error {
	switch {
	case !there:
		return errNotInstalled
	case !signedAlike(saved, now):
		return errOtherSigner
	case now.Version < saved.Version:
		return errOlderApp
	}
	return nil
}

func signedAlike(saved savedApp, now AppFacts) bool {
	return len(saved.Signers) > 0 && !slices.ContainsFunc(saved.Signers, func(s string) bool {
		return !slices.Contains(now.Signers, s) && !slices.Contains(now.Lineage, s)
	})
}

func (p *Popcan) appParts(ctx context.Context, saved map[string]savedApp) []BackupPart {
	var here map[string]AppFacts
	away := errPhoneAway
	if m := p.mover(); m != nil {
		here, away = m.Installed(ctx)
	}
	out := make([]BackupPart, 0, len(saved))
	for pkg, s := range saved {
		x := BackupPart{Kind: partApp, What: pkg, Notes: []string{"no-keys", "sign-in", "shared-files"}}
		now, there := here[pkg]
		err := away
		if err == nil {
			x.Gone = !there
			err = blockedApp(s, now, there)
		}
		switch {
		case err == nil:
		case errors.Is(err, errNotInstalled):
			x.Blocked = "not-installed"
		case errors.Is(err, errOtherSigner):
			x.Blocked = "signer"
		case errors.Is(err, errOlderApp):
			x.Blocked = "older"
		case errors.Is(err, ErrOldImage):
			x.Blocked = "image"
		default:
			x.Blocked = "phone-off"
		}
		out = append(out, x)
	}
	slices.SortFunc(out, func(a, b BackupPart) int { return strings.Compare(a.What, b.What) })
	return out
}

// appWork puts the data of one app back. The app must be on the phone, by the same signer and no older.
type appWork struct {
	p    *Popcan
	id   string
	pkg  string
	m    AppMover
	it   db.BackupItem
	spot db.BackupSpotsOfRow
	now  AppFacts
	// saved is the app in the backup.
	saved savedApp
}

func (a *appWork) look(ctx context.Context) error {
	here, err := a.m.Installed(ctx)
	if err != nil {
		return err
	}
	to := func(part string) string { return a.p.partDir(a.id, fetchedPre, part) }
	return a.p.reads(ctx, a.spot, func(ar engine.Area) error {
		all, err := a.p.savedApps(ctx, ar, a.spot.Snapshot)
		if err != nil {
			return err
		}
		saved, ok := all[a.pkg]
		if !ok {
			return engine.ErrNotFound
		}
		now, there := here[a.pkg]
		if err := blockedApp(saved, now, there); err != nil {
			return err
		}
		a.now, a.saved = now, saved
		const top = engine.VolumeFolder
		there, err = a.p.fetchPart(ctx, ar, a.spot.Snapshot, path.Join(top, "data", a.pkg), to(deviceapi.AppPartData))
		if err == nil && !there {
			there, err = a.p.fetchPart(ctx, ar, a.spot.Snapshot, path.Join(top, "user", "0", a.pkg), to(deviceapi.AppPartData))
		}
		if err == nil && !there {
			err = engine.ErrNotFound
		}
		if err == nil {
			_, err = a.p.fetchPart(ctx, ar, a.spot.Snapshot, path.Join(top, "user_de", "0", a.pkg), to(deviceapi.AppPartUserDE))
		}
		return err
	})
}

func (a *appWork) keep(ctx context.Context) error {
	ctx, stop := context.WithTimeout(ctx, appMost)
	defer stop()
	// The data may have come for hours, and the app may be another one by now.
	here, err := a.m.Installed(ctx)
	if err != nil {
		return err
	}
	now, there := here[a.pkg]
	if err := blockedApp(a.saved, now, there); err != nil {
		return err
	}
	a.now = now
	kept := a.p.partDir(a.id, dirKept)
	if err := os.MkdirAll(kept, 0o700); err != nil {
		return err
	}
	if err := writeNote(a.p.partDir(a.id, factsFile), savedApp{Version: a.now.Version, Signers: a.now.Signers}, a.p.s.sync, a.p.s.rename); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(kept, keptApp), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	err = a.m.Export(ctx, a.pkg, &roomy{w: f, free: a.p.s.freeBytes})
	return errors.Join(err, f.Sync(), f.Close(), a.p.s.sync(kept), a.p.s.sync(a.p.partDir(a.id)))
}

// roomy ends before the disk is full.
type roomy struct {
	w    io.Writer
	free func() int64
	left int64
}

func (r *roomy) Write(b []byte) (int, error) {
	if r.left < int64(len(b)) {
		if free := r.free(); free > 0 && free < partSpare+roomEvery {
			return 0, errNoRoom
		}
		r.left = max(roomEvery, int64(len(b)))
	}
	r.left -= int64(len(b))
	return r.w.Write(b)
}

func (a *appWork) put(ctx context.Context) (BackupTrouble, error) {
	list, err := archived(ctx, a.p.partDir(a.id, fetchedPre))
	if err != nil {
		return "", err
	}
	size, err := list.size()
	if err != nil {
		return "", err
	}
	ctx, stop := context.WithTimeout(ctx, appMost)
	defer stop()
	a.p.step("part packed")
	r, w := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = w.CloseWithError(list.write(w))
	}()
	err = a.m.Import(ctx, a.pkg, size, false, cut{ctx, r})
	_ = r.CloseWithError(io.ErrClosedPipe)
	<-done
	return "", err
}

// undo gives the app what it had, with its keys: it may have made new ones when it found data of another time. An app that
// is gone, or came back from somebody else, gets nothing.
func (a *appWork) undo(ctx context.Context) error {
	here, err := a.m.Installed(ctx)
	if err != nil {
		return err
	}
	var was savedApp
	if !readNote(a.p.partDir(a.id, factsFile), &was) {
		return ErrArchive
	}
	now, there := here[a.pkg]
	if !there || !signedAlike(was, now) {
		return nil
	}
	f, err := os.Open(a.p.partDir(a.id, dirKept, keptApp))
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	ctx, stop := context.WithTimeout(ctx, appMost)
	defer stop()
	return a.m.Import(ctx, a.pkg, st.Size(), true, cut{ctx, f})
}

type packItem struct {
	at   string
	head *tar.Header
}

type packing []packItem

// archived lists the data of an app as the phone takes it. The rights a backup brought are written down and then widened,
// since this server is not the app. What an app keeps in its caches stays out.
func archived(ctx context.Context, root string) (packing, error) {
	var out packing
	var walk func(name string, depth int) error
	walk = func(name string, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(out) == mostEntries || depth > mostDepth {
			return ErrTooLarge
		}
		at := filepath.Join(root, filepath.FromSlash(name))
		st, err := os.Lstat(at)
		if err != nil {
			return err
		}
		h := &tar.Header{Name: name, Mode: int64(st.Mode().Perm()), ModTime: st.ModTime().Truncate(time.Second), Format: tar.FormatPAX}
		switch mode := st.Mode(); {
		case mode.IsDir():
			h.Typeflag, h.Name = tar.TypeDir, name+"/"
			out = append(out, packItem{at, h})
			if depth == 1 && slices.Contains([]string{"cache", "code_cache"}, path.Base(name)) {
				return nil
			}
			if err := os.Chmod(at, 0o700); err != nil { //nolint:gosec // a folder needs its x
				return err
			}
			list, err := os.ReadDir(at)
			if err != nil {
				return err
			}
			for _, d := range list {
				if err := walk(name+"/"+d.Name(), depth+1); err != nil {
					return err
				}
			}
		case mode.IsRegular():
			h.Typeflag, h.Size = tar.TypeReg, st.Size()
			out = append(out, packItem{at, h})
			return os.Chmod(at, 0o600)
		case mode.Type() == fs.ModeSymlink:
			h.Typeflag = tar.TypeSymlink
			if h.Linkname, err = os.Readlink(at); err != nil {
				return err
			}
			out = append(out, packItem{at, h})
		}
		return nil
	}
	for _, part := range []string{deviceapi.AppPartData, deviceapi.AppPartUserDE} {
		if err := walk(part, 0); err != nil && (part == deviceapi.AppPartData || !errors.Is(err, fs.ErrNotExist)) {
			return nil, err
		}
	}
	return out, nil
}

type counter int64

func (c *counter) Write(b []byte) (int, error) {
	*c += counter(len(b))
	return len(b), nil
}

// size is what write writes.
func (l packing) size() (int64, error) {
	n := counter(tarEnd)
	for _, x := range l {
		if err := tar.NewWriter(&n).WriteHeader(x.head); err != nil {
			return 0, err
		}
		n += counter((x.head.Size + tarBlock - 1) / tarBlock * tarBlock)
	}
	return int64(n), nil
}

func (l packing) write(to io.Writer) error {
	w := tar.NewWriter(to)
	for _, x := range l {
		if err := w.WriteHeader(x.head); err != nil {
			return err
		}
		if x.head.Typeflag != tar.TypeReg {
			continue
		}
		f, err := os.Open(x.at)
		if err != nil {
			return err
		}
		_, err = io.CopyN(w, f, x.head.Size)
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
	return w.Close()
}
