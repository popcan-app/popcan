package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/api/filesapi"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/savedfiles"
	"github.com/popcan-app/popcan/internal/serverapps"
)

// sharedFiles are the files of the Files page for agents and skills, with its checks of paths.
type sharedFiles struct{ a *App }

func (p sharedFiles) in(ctx context.Context, profile int) (context.Context, *filesapi.Handler, error) {
	if p.a.Files == nil {
		return nil, nil, fmt.Errorf("%w: there is no phone", agenttools.ErrUnavailable)
	}
	return filesapi.InProfile(ctx, profile), p.a.Files, nil
}

var errKeptFile = fmt.Errorf("%w: an app that the owner keeps from agents saved this file", agenttools.ErrDenied)

// of is in for one file, which an app kept from agents did not save.
func (p sharedFiles) of(ctx context.Context, profile int, path string) (context.Context, *filesapi.Handler, error) {
	ctx, h, err := p.in(ctx, profile)
	if err != nil {
		return nil, nil, err
	}
	if at, err := deviceapi.CleanPath(path); err == nil {
		if f, ok := p.a.Saved.Get(ctx, profile, at); ok && p.kept(ctx, f.Target()) {
			return nil, nil, errKeptFile
		}
	}
	return ctx, h, nil
}

func (p sharedFiles) kept(ctx context.Context, app string) bool {
	return app != "" && !p.a.agentsMeet(ctx, app)
}

func sharedErr(err error) error {
	switch deviceapi.Code(err) {
	case "not_found":
		return fmt.Errorf("%w: there is no such file or folder", agenttools.ErrNotFound)
	case "conflict":
		return fmt.Errorf("%w: something with this name is there already, or the folder is not empty", agenttools.ErrInvalid)
	case "storage":
		return fmt.Errorf("%w: the storage of the phone is full", agenttools.ErrUnavailable)
	}
	se, ok := errors.AsType[huma.StatusError](filesapi.SendErr(err))
	if err == nil || !ok {
		return err
	}
	kind := agenttools.ErrUnavailable
	switch se.GetStatus() {
	case http.StatusNotFound:
		kind = agenttools.ErrNotFound
	case http.StatusConflict, http.StatusUnprocessableEntity, http.StatusBadRequest:
		kind = agenttools.ErrInvalid
	case http.StatusForbidden:
		kind = agenttools.ErrDenied
	case http.StatusRequestEntityTooLarge:
		kind = agenttools.ErrTooLarge
	}
	return fmt.Errorf("%w: %s", kind, se.Error())
}

func phoneFile(at string, profile int, s *filesapi.Source) agenttools.PhoneFile {
	_, name := deviceapi.SplitPath(at)
	out := agenttools.PhoneFile{Path: at, Name: name, Profile: profile}
	if s != nil {
		out.Saved, out.Type, out.SavedAt = s.Kind, s.Type, s.At
		if s.App != "" {
			out.App = deviceapi.FormatAppTarget(s.App, s.Profile)
		}
	}
	return out
}

func (p sharedFiles) List(ctx context.Context, profile int, folder string, q agenttools.FileQuery) (agenttools.PhoneFolder, error) {
	ctx, h, err := p.in(ctx, profile)
	if err != nil {
		return agenttools.PhoneFolder{}, err
	}
	l, err := h.List(ctx, folder, q.Offset, q.Limit, q.App, q.Kind)
	if err != nil {
		return agenttools.PhoneFolder{}, sharedErr(err)
	}
	out := agenttools.PhoneFolder{Path: l.Path, Files: []agenttools.PhoneFile{}, Total: l.Total}
	for _, e := range l.Entries {
		if e.Type != deviceapi.FileTypeFile && e.Type != deviceapi.FileTypeDir {
			continue
		}
		f := phoneFile(strings.TrimSuffix(l.Path, "/")+"/"+e.Name, profile, e.Saved)
		if p.kept(ctx, f.App) {
			continue
		}
		f.Folder, f.Size, f.Modified = e.Type == deviceapi.FileTypeDir, e.Size, e.Mtime
		out.Files = append(out.Files, f)
	}
	if next := q.Offset + len(l.Entries); len(l.Entries) > 0 && next < l.Total {
		out.Next = next
	}
	return out, nil
}

func (p sharedFiles) Saved(ctx context.Context, q agenttools.FileQuery) ([]agenttools.PhoneFile, error) {
	ctx, h, err := p.in(ctx, 0)
	if err != nil {
		return nil, err
	}
	l, err := h.Saved(ctx, savedfiles.Query{App: q.App, Kind: q.Kind, Before: q.Before, Limit: q.Limit})
	out := make([]agenttools.PhoneFile, 0, len(l))
	for _, f := range l {
		x := phoneFile(f.Path, f.Profile, &filesapi.Source{App: f.App, Profile: f.Profile, Kind: f.Kind, Type: f.Type, At: f.At})
		x.Size = f.Size
		if !p.kept(ctx, x.App) {
			out = append(out, x)
		}
	}
	return out, sharedErr(err)
}

func (p sharedFiles) Stat(ctx context.Context, profile int, path string) (agenttools.PhoneFile, error) {
	ctx, h, err := p.of(ctx, profile, path)
	if err != nil {
		return agenttools.PhoneFile{}, err
	}
	i, err := h.Stat(ctx, path)
	if err != nil {
		return agenttools.PhoneFile{}, sharedErr(err)
	}
	f := phoneFile(i.Path, profile, i.Saved)
	f.Folder, f.Size, f.Modified = i.Type == deviceapi.FileTypeDir, i.Size, i.Mtime
	return f, nil
}

func (p sharedFiles) Open(ctx context.Context, profile int, path string, offset, size int64) (agenttools.OpenFile, error) {
	ctx, h, err := p.of(ctx, profile, path)
	if err != nil {
		return agenttools.OpenFile{}, err
	}
	body, n, total, err := h.Open(ctx, path, offset, size)
	if err != nil {
		return agenttools.OpenFile{}, sharedErr(err)
	}
	return agenttools.OpenFile{Body: body, Size: n, Total: total}, nil
}

func (p sharedFiles) Rename(ctx context.Context, profile int, path, name string) (string, error) {
	ctx, h, err := p.of(ctx, profile, path)
	if err != nil {
		return "", err
	}
	m, err := h.Rename(ctx, path, name)
	return m.To, sharedErr(err)
}

func (p sharedFiles) Move(ctx context.Context, profile int, path, to string) (string, error) {
	ctx, h, err := p.of(ctx, profile, path)
	if err != nil {
		return "", err
	}
	m, err := h.Move(ctx, path, to, false)
	return m.To, sharedErr(err)
}

func (p sharedFiles) Remove(ctx context.Context, profile int, path string) error {
	ctx, h, err := p.of(ctx, profile, path)
	if err != nil {
		return err
	}
	_, there, err := h.Remove(ctx, path, false)
	if err == nil && !there {
		return fmt.Errorf("%w: there is no such file or folder", agenttools.ErrNotFound)
	}
	return sharedErr(err)
}

func (p sharedFiles) Takers(ctx context.Context) ([]agenttools.FileTaker, error) {
	ctx, h, err := p.in(ctx, 0)
	if err != nil {
		return nil, err
	}
	l, err := h.Takers(ctx)
	out := make([]agenttools.FileTaker, 0, len(l))
	for _, t := range l {
		out = append(out, agenttools.FileTaker{App: t.App, Title: t.Title})
	}
	return out, sharedErr(err)
}

func (p sharedFiles) Send(ctx context.Context, profile int, path, app string, wait time.Duration) (agenttools.FileSent, error) {
	ctx, h, err := p.of(ctx, profile, path)
	if err != nil {
		return agenttools.FileSent{}, err
	}
	s, err := h.Send(ctx, path, app, wait)
	return agenttools.FileSent{App: app, Name: s.Name, Taken: s.Taken}, sharedErr(err)
}

// fileTakers are the server apps for files, which are ready later than the files.
type fileTakers struct{ a *App }

func (f fileTakers) manager(ctx context.Context) (*serverapps.Manager, error) {
	if f.a.serverSide.ready.Load() == nil || f.a.serverSide.manager == nil || !f.a.serverAppsOn(ctx) {
		return nil, serverapps.ErrUnavailable
	}
	return f.a.serverSide.manager, nil
}

func (f fileTakers) Takers(ctx context.Context) ([]serverapps.ServerAppTaker, error) {
	m, err := f.manager(ctx)
	if err != nil {
		return nil, err
	}
	return m.Takers(ctx)
}

func (f fileTakers) Give(ctx context.Context, app, name string, size int64, body io.Reader, wait time.Duration) (serverapps.ServerAppGiven, error) {
	m, err := f.manager(ctx)
	if err != nil {
		return serverapps.ServerAppGiven{}, err
	}
	return m.Give(ctx, app, name, size, body, wait)
}

// hearFiles asks the phone for the files it saved since the last time, whenever wakeFiles says so. What was saved while
// Popcan or the phone was away comes the same way.
func (a *App) hearFiles(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.newFiles:
		}
		err := a.Saved.Hear(ctx, nil, func(ctx context.Context, after int64) (deviceapi.SavedFiles, error) {
			var l deviceapi.SavedFiles
			err := a.Fleet.Do(ctx, func(c *deviceapi.Client) error {
				if !c.Hello().Has(deviceapi.FeatureFilesSaved) {
					return errors.ErrUnsupported
				}
				var err error
				l, err = c.FilesRecent(ctx, after)
				return err
			})
			return l, err
		}, func(f savedfiles.File) { a.hookFile(ctx, f) })
		if err != nil && ctx.Err() == nil && !errors.Is(err, errors.ErrUnsupported) {
			a.Log.Warn("the new files of the phone could not be read; the next look has them", "err", err)
		}
	}
}

func (a *App) wakeFiles() {
	select {
	case a.newFiles <- struct{}{}:
	default:
	}
}

func (a *App) hookFile(ctx context.Context, f savedfiles.File) {
	e := hooks.Event{
		Kind: hooks.File, ID: fmt.Sprintf("%d:%d", f.ID, f.At), At: f.At, App: f.Target(), Title: f.Name,
		Path: f.Path, Type: f.Type, Size: f.Size, Saved: f.Kind, Profile: f.Profile,
	}
	a.arrived(ctx, e, "", a.readable(ctx, hooks.File, e.ID, e.App))
}

// readsFiles says whether skills and agents may know of a file of an app.
func (a *App) readsFiles(ctx context.Context, app string) bool {
	if app != "" && !a.agentsMeet(ctx, app) {
		return false
	}
	return (agentRules{a}).Need(ctx, false, "files.read") == nil
}
