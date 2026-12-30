package filesapi

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/savedfiles"
	"github.com/popcan-app/popcan/internal/serverapps"
)

const (
	// MaxSent is the largest file that is given to an app on the server.
	MaxSent = 2 << 30
	// MaxTakenWait is how long a call may wait for the app to take it.
	MaxTakenWait = 2 * time.Minute
)

type profileKey struct{}

// InProfile makes every call with ctx work in the storage of an Android profile.
func InProfile(ctx context.Context, user int) context.Context {
	return context.WithValue(ctx, profileKey{}, user)
}

func profileOf(ctx context.Context) int {
	user, _ := ctx.Value(profileKey{}).(int)
	return user
}

// ServerApps are the apps on the server that take new files.
type ServerApps interface {
	Takers(ctx context.Context) ([]serverapps.ServerAppTaker, error)
	Give(ctx context.Context, app, name string, size int64, body io.Reader, wait time.Duration) (serverapps.ServerAppGiven, error)
}

func (h *Handler) sources(ctx context.Context, dir string) map[string]savedfiles.File {
	if h.o.Saved == nil {
		return nil
	}
	in, err := h.o.Saved.In(ctx, profileOf(ctx), dir)
	if err != nil {
		h.o.Log.Warn("the apps of saved files could not be read", "err", err)
	}
	return in
}

func sourced(e deviceapi.FileEntry, in map[string]savedfiles.File) Entry {
	out := Entry{Name: e.Name, Type: e.Type, Size: e.Size, Mtime: e.Mtime}
	if f, ok := in[e.Name]; ok && e.Type == deviceapi.FileTypeFile {
		out.Saved = &Source{App: f.App, Profile: f.Profile, Kind: f.Kind, Type: f.Type, At: f.At}
	}
	return out
}

// List answers a page of a folder. With app or kind it holds only what that app saved, or what came that way.
func (h *Handler) List(ctx context.Context, path string, offset, limit int, app, kind string) (Listing, error) {
	dir, err := cleanPath(path)
	if err != nil {
		return Listing{}, err
	}
	if app != "" || kind != "" {
		return h.listSaved(ctx, dir, offset, limit, app, kind)
	}
	l, err := h.listFiles(ctx, dir, offset, limit)
	if err != nil {
		return Listing{}, err
	}
	in := h.sources(ctx, l.Path)
	out := Listing{Path: l.Path, Entries: make([]Entry, 0, len(l.Entries)), Total: l.Total, Skipped: l.Skipped}
	there := map[string]bool{}
	for _, e := range l.Entries {
		out.Entries = append(out.Entries, sourced(e, in))
		there[e.Name] = true
	}
	if offset == 0 && l.Skipped == 0 && len(l.Entries) == l.Total {
		h.missing(ctx, in, there)
	}
	return out, nil
}

// settled is how long a file that was just saved may be missing in a list that was read a moment before it.
const settled = time.Minute

// missing forgets the files that an app or the phone itself deleted.
func (h *Handler) missing(ctx context.Context, in map[string]savedfiles.File, there map[string]bool) {
	for name, f := range in {
		if !there[name] && h.o.Now().Sub(time.UnixMilli(f.At)) > settled {
			h.forget(ctx, f.Path)
		}
	}
}

func (h *Handler) listSaved(ctx context.Context, dir string, offset, limit int, app, kind string) (Listing, error) {
	want, err := savedfiles.NewQuery(app, kind)
	if err != nil {
		return Listing{}, huma.Error422UnprocessableEntity("no such app or kind")
	}
	if limit <= 0 {
		limit = 500
	}
	in := h.sources(ctx, dir)
	out := Listing{Path: dir, Entries: []Entry{}}
	if len(in) == 0 {
		_, err := h.statFile(ctx, dir)
		return out, err
	}
	err = h.walk(ctx, dir, func(name string, e deviceapi.FileEntry) error {
		if f, ok := in[name]; ok && want.Match(f) && e.Type == deviceapi.FileTypeFile {
			if out.Total++; out.Total > offset && len(out.Entries) < limit {
				out.Entries = append(out.Entries, sourced(e, in))
			}
		}
		return nil
	})
	return out, err
}

func (h *Handler) forget(ctx context.Context, path string) {
	if h.o.Saved == nil {
		return
	}
	if err := h.o.Saved.Forget(context.WithoutCancel(ctx), profileOf(ctx), path); err != nil {
		h.o.Log.Warn("a saved file could not be forgotten", "err", err)
	}
}

// gone forgets a file that is not there, unless the whole storage is away, as that of a profile that was stopped.
func (h *Handler) gone(ctx context.Context, path string) {
	if h.o.Saved == nil {
		return
	}
	if _, err := h.statFile(ctx, "/"); err == nil {
		h.forget(ctx, path)
	}
}

func (h *Handler) Stat(ctx context.Context, path string) (Info, error) {
	p, err := cleanPath(path)
	if err != nil {
		return Info{}, err
	}
	fi, err := h.statFile(ctx, p)
	if err != nil {
		if deviceapi.Code(err) == "not_found" {
			h.gone(ctx, p)
		}
		return Info{}, err
	}
	out := Info{Path: fi.Path, Type: fi.Type, Size: fi.Size, Mtime: fi.Mtime}
	if h.o.Saved != nil && fi.Type == deviceapi.FileTypeFile {
		if f, ok := h.o.Saved.Get(ctx, profileOf(ctx), p); ok {
			out.Saved = &Source{App: f.App, Profile: f.Profile, Kind: f.Kind, Type: f.Type, At: f.At}
		}
	}
	return out, nil
}

// Rename gives a file or folder another name in its place. It never overwrites.
func (h *Handler) Rename(ctx context.Context, path, name string) (Moved, error) {
	from, err := cleanItem(path)
	if err != nil {
		return Moved{}, err
	}
	dir, _ := deviceapi.SplitPath(from)
	to, err := deviceapi.JoinPath(dir, name)
	if err != nil {
		return Moved{}, errInvalidPath
	}
	if to == from {
		return Moved{From: from, To: to}, nil
	}
	return Moved{From: from, To: to}, h.moveFile(ctx, from, to, false)
}

func (h *Handler) Move(ctx context.Context, path, target string, overwrite bool) (Moved, error) {
	from, err := cleanItem(path)
	if err != nil {
		return Moved{}, err
	}
	to, err := cleanItem(target)
	if err != nil {
		return Moved{}, err
	}
	return Moved{From: from, To: to}, h.moveFile(ctx, from, to, overwrite)
}

// Remove deletes a file, an empty folder, or with recursive a folder with all in it.
func (h *Handler) Remove(ctx context.Context, path string, recursive bool) (string, bool, error) {
	p, err := cleanItem(path)
	if err != nil {
		return "", false, err
	}
	n, err := h.removeFile(ctx, p, recursive)
	return p, n > 0, err
}

type held struct {
	io.ReadCloser
	free func()
}

func (o *held) Close() error {
	err := o.ReadCloser.Close()
	if o.free != nil {
		o.free()
		o.free = nil
	}
	return err
}

// Open reads a file from offset, at most size bytes, 0 for all of it. Total is the size of the whole file.
func (h *Handler) Open(ctx context.Context, path string, offset, size int64) (body io.ReadCloser, length, total int64, err error) {
	p, err := cleanItem(path)
	if err != nil {
		return nil, 0, 0, err
	}
	if !h.acquire() {
		return nil, 0, 0, errBusy
	}
	info, body, err := h.readPart(ctx, p, offset, size)
	if err != nil {
		h.release()
		return nil, 0, 0, err
	}
	return &held{body, h.release}, info.Size, info.Total, nil
}

// Send puts a copy of a file into the folder where an app on the server takes new files.
func (h *Handler) Send(ctx context.Context, path, app string, wait time.Duration) (Sent, error) {
	if h.o.ServerApps == nil {
		return Sent{}, serverapps.ErrNotFound
	}
	p, err := cleanItem(path)
	if err != nil {
		return Sent{}, err
	}
	fi, err := h.statFile(ctx, p)
	if err != nil {
		return Sent{}, err
	}
	if fi.Type != deviceapi.FileTypeFile {
		return Sent{}, huma.Error422UnprocessableEntity("only a file can be sent")
	}
	if fi.Size > MaxSent {
		return Sent{}, huma.Error413RequestEntityTooLarge("file too large")
	}
	body, size, _, err := h.Open(ctx, p, 0, 0)
	if err != nil {
		return Sent{}, err
	}
	defer body.Close()
	_, name := deviceapi.SplitPath(p)
	got, err := h.o.ServerApps.Give(ctx, app, name, size, body, min(max(wait, 0), MaxTakenWait))
	if err != nil {
		return Sent{}, err
	}
	return Sent{Path: p, App: app, Name: got.Name, Taken: got.Taken}, nil
}

func (h *Handler) Takers(ctx context.Context) ([]serverapps.ServerAppTaker, error) {
	if h.o.ServerApps == nil {
		return []serverapps.ServerAppTaker{}, nil
	}
	l, err := h.o.ServerApps.Takers(ctx)
	if errors.Is(err, serverapps.ErrUnavailable) || l == nil && err == nil {
		return []serverapps.ServerAppTaker{}, nil
	}
	return l, err
}

// Saved lists the files of all folders by the app that saved them, the newest first.
func (h *Handler) Saved(ctx context.Context, q savedfiles.Query) ([]savedfiles.File, error) {
	if h.o.Saved == nil {
		return []savedfiles.File{}, nil
	}
	l, err := h.o.Saved.List(ctx, q)
	if errors.Is(err, savedfiles.ErrInvalid) {
		return nil, huma.Error422UnprocessableEntity("no such app or kind")
	}
	return l, err
}
