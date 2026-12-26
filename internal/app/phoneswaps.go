package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/popcan-app/popcan/internal/appinstall"
	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/phonefit"
)

const swapDrop = "/" + phonefit.Drop

// phoneSwaps gives apps the file for another type of processor: the owner's, else the same version from a repository.
type phoneSwaps struct{ a *App }

var _ fleet.Swaps = phoneSwaps{}

func (s phoneSwaps) dir() string { return filepath.Join(s.a.Config.DataDir, "move-files") }

func (s phoneSwaps) own(arch, pkg string) string {
	return filepath.Join(s.dir(), arch+"-"+pkg+".apk")
}

func signedBy(app phonefit.App, signers []string) bool {
	return len(app.Signers) > 0 && !slices.ContainsFunc(app.Signers, func(x string) bool { return !slices.Contains(signers, x) })
}

// installed are the versions as the apps write them, which are the same for both processors where the numbers are not.
func (s phoneSwaps) installed(ctx context.Context) map[string]string {
	out := map[string]string{}
	if !s.a.Fleet.Ready() {
		return out
	}
	_ = s.a.Fleet.Do(ctx, func(c *deviceapi.Client) error {
		list, err := c.AllPackages(ctx, false)
		for _, p := range list {
			out[p.Package] = p.VersionName
		}
		return err
	})
	return out
}

type swapFrom struct {
	source catalogue.Downloader
	code   int64
}

func (s phoneSwaps) sources(ctx context.Context) []catalogue.Source {
	if s.a.AppStore == nil {
		return nil
	}
	infos, err := s.a.AppStore.Sources(ctx)
	if err != nil {
		return nil
	}
	out := []catalogue.Source{}
	for _, i := range infos {
		if src, ok := s.a.AppStore.Find(i.ID); ok && i.Kind == catalogue.KindFDroid && i.Available {
			out = append(out, src)
		}
	}
	return out
}

func (s phoneSwaps) offer(ctx context.Context, sources []catalogue.Source, arch, name string, app phonefit.App) (swapFrom, catalogue.Version, bool) {
	for _, src := range sources {
		d, ok := src.(catalogue.Downloader)
		if !ok {
			continue
		}
		page, err := src.App(ctx, app.Package)
		if err != nil || page.Package != app.Package {
			continue
		}
		for _, v := range page.Versions {
			if (v.Code == app.Code || name != "" && v.Name == name) && appupdates.Runs(arch, v.ABIs) && signedBy(app, v.Signers) {
				return swapFrom{d, v.Code}, v, true
			}
		}
	}
	return swapFrom{}, catalogue.Version{}, false
}

func (s phoneSwaps) Find(ctx context.Context, arch string, apps []phonefit.App) (map[string]machines.PhoneApp, error) {
	names, sources := s.installed(ctx), s.sources(ctx)
	out := map[string]machines.PhoneApp{}
	for _, a := range apps {
		if a.Fate != phonefit.Off {
			continue
		}
		if _, err := os.Stat(s.own(arch, a.Package)); err == nil {
			out[a.Package] = machines.PhoneApp{Fate: machines.AppFile, Name: names[a.Package]}
			continue
		}
		if _, v, ok := s.offer(ctx, sources, arch, names[a.Package], a); ok {
			out[a.Package] = machines.PhoneApp{Fate: machines.AppStore, Name: v.Name}
		}
	}
	return out, ctx.Err()
}

// Bring leaves out an app whose file cannot be fetched now: it is switched off as if there was none.
func (s phoneSwaps) Bring(ctx context.Context, arch string, apps []phonefit.App) ([]phonefit.Swap, error) {
	names, sources := s.installed(ctx), s.sources(ctx)
	out := []phonefit.Swap{}
	for _, a := range apps {
		if len(out) == phonefit.MaxSwaps {
			break
		}
		sum, err := s.bring(ctx, sources, arch, names[a.Package], a)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			s.a.Log.Warn("an app gets no file for the other processor", "app", a.Package, "error", err)
			continue
		}
		out = append(out, phonefit.Swap{Package: a.Package, Code: a.Code, SHA256: sum})
	}
	return out, nil
}

func (s phoneSwaps) bring(ctx context.Context, sources []catalogue.Source, arch, name string, app phonefit.App) (string, error) {
	f, err := os.Open(s.own(arch, app.Package))
	if errors.Is(err, os.ErrNotExist) {
		from, _, ok := s.offer(ctx, sources, arch, name, app)
		if !ok {
			return "", catalogue.ErrNotFound
		}
		d, err := from.source.Open(ctx, app.Package, from.code)
		if err != nil {
			return "", err
		}
		defer func() { _ = d.Body.Close() }()
		if d.Size < 1 || d.Size > deviceapi.MaxUploadSize {
			return "", appinstall.ErrInvalid
		}
		return d.SHA256, s.send(ctx, phonefit.Swap{SHA256: d.SHA256}, d.Size, d.Body)
	}
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	size, err := io.Copy(h, f)
	if err != nil {
		return "", err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	return sum, s.send(ctx, phonefit.Swap{SHA256: sum}, size, f)
}

func (s phoneSwaps) send(ctx context.Context, x phonefit.Swap, size int64, body io.Reader) error {
	conn, err := s.a.Fleet.Socket(ctx, "files")
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	h := sha256.New()
	if _, err := deviceapi.WriteFile(ctx, conn, deviceapi.FileWrite{Path: swapDrop + "/" + x.File(), Size: size}, io.TeeReader(body, h)); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != x.SHA256 {
		return appinstall.ErrChecksum
	}
	return nil
}

// Take lets the phone read the file, whose package manager checks the signature, and keeps it here until the move.
func (s phoneSwaps) Take(ctx context.Context, arch string, app phonefit.App, size int64, body io.Reader) (err error) {
	if s.a.Installs == nil {
		return machines.ErrNotBuilt
	}
	if size < 1 || size > deviceapi.MaxUploadSize {
		return machines.ErrFile
	}
	if err := os.MkdirAll(s.dir(), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir(), "new-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(body, size+1)); err != nil {
		return err
	} else if n != size {
		return machines.ErrFile
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	got, err := s.a.Installs.Inspect(ctx, app.Package+".apk", size, app.Package, f)
	if err != nil {
		return err
	}
	if got.Installable {
		defer func() { err = errors.Join(err, s.a.Installs.DropFile(context.WithoutCancel(ctx), got.ID)) }()
	}
	if got.Package != app.Package || got.Format != "apk" || got.SHA256 != hex.EncodeToString(h.Sum(nil)) || got.VersionCode < app.Code && got.VersionName != s.installed(ctx)[app.Package] ||
		!appupdates.Runs(arch, got.ABIs) || !signedBy(app, got.Signers) {
		return machines.ErrFile
	}
	return errors.Join(f.Sync(), os.Rename(f.Name(), s.own(arch, app.Package)))
}

func (s phoneSwaps) Clear(ctx context.Context) error {
	return errors.Join(os.RemoveAll(s.dir()), s.a.Fleet.Do(ctx, func(c *deviceapi.Client) error {
		_, err := c.DeleteFile(ctx, swapDrop, true)
		if deviceapi.Code(err) == "not_found" {
			return nil
		}
		return err
	}))
}
