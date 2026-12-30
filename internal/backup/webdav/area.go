package webdav

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/popcan-app/popcan/internal/backup/clouds/call"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/rest"
)

const (
	small = 4 << 20
	// atOnce is how many folders are listed side by side.
	atOnce = 4
	// halfFor is longer than any upload of one object takes.
	halfFor  = 24 * time.Hour
	dropWait = 30 * time.Second
)

type area struct {
	d *drive
	// at is the folder below the owner's files, in the same below the folder of the place.
	at, in string
}

func (a *area) List(ctx context.Context, folder string) ([]rest.File, error) {
	got, err := a.d.list(ctx, path.Join(a.in, folder))
	if err != nil {
		return nil, err
	}
	var out []rest.File
	add := func(in string, items []item) {
		for _, f := range items {
			if a.left(ctx, in, f) {
				continue
			}
			if !f.folder {
				out = append(out, rest.File{Name: in + "/" + f.name, Size: f.size})
			}
		}
	}
	if folder != "data" {
		add(folder, got)
		return out, nil
	}
	var mu sync.Mutex
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(atOnce)
	for _, f := range got {
		if !f.folder || len(f.name) != 2 {
			continue
		}
		g.Go(func() error {
			in := path.Join(folder, f.name)
			items, err := a.d.list(ctx, path.Join(a.in, in))
			mu.Lock()
			defer mu.Unlock()
			add(in, items)
			return err
		})
	}
	return out, g.Wait()
}

// left says that a file is half of an upload, and takes it away when nobody can be sending it any more.
func (a *area) left(ctx context.Context, in string, f item) bool {
	if f.folder || !strings.HasSuffix(f.name, partly) {
		return false
	}
	if !f.at.IsZero() && time.Since(f.at) > halfFor {
		a.drop(ctx, path.Join(a.at, in, f.name))
	}
	return true
}

func (a *area) Stat(ctx context.Context, name string) (rest.File, error) {
	got, err := a.d.find(ctx, path.Join(a.at, name), false, "0", props)
	if err != nil {
		return rest.File{}, err
	}
	for _, f := range got.items("") {
		if !f.folder && f.name == path.Base(name) {
			return rest.File{Name: name, Size: f.size}, nil
		}
	}
	return rest.File{}, engine.ErrNotFound
}

func (a *area) Open(ctx context.Context, name string, offset, length int64) (io.ReadCloser, error) {
	head := map[string]string{"Accept-Encoding": "identity"}
	if part := call.Range(offset, length); part != "" {
		head["Range"] = part
	}
	res, err := a.d.do(ctx, a.d.call, http.MethodGet, path.Join(a.at, name), false, head, nil) //nolint:bodyclose // its reader closes it
	if err != nil {
		return nil, known(err)
	}
	return call.Part(res.Body, res.StatusCode == http.StatusOK, offset, length)
}

// Put writes beside the object and moves it in when it is whole, since a server may keep half of what was cut.
func (a *area) Put(ctx context.Context, name string, size int64, from io.Reader) error {
	at := path.Join(a.at, name)
	if err := a.d.folder(ctx, path.Dir(at)); err != nil {
		return err
	}
	if err := a.send(ctx, at+partly, size, from); err != nil {
		if errors.Is(err, errParent) || errors.Is(err, engine.ErrNotFound) {
			// Somebody took the folder away; the next try makes it again.
			a.d.forget()
			return engine.ErrPlaceGone
		}
		a.drop(ctx, at+partly)
		return known(err)
	}
	to, err := a.d.at(ctx, at, false)
	if err != nil {
		return err
	}
	res, err := a.d.do(ctx, a.d.call, "MOVE", at+partly, false, map[string]string{"Destination": to, "Overwrite": "F"}, nil)
	if err == nil {
		return res.Body.Close()
	}
	if !errors.Is(err, errThere) && !errors.Is(err, engine.ErrNotFound) {
		return known(err)
	}
	// It was there, or the answer to an earlier move was lost.
	a.drop(ctx, at+partly)
	got, serr := a.Stat(ctx, name)
	switch {
	case serr == nil && got.Size == size:
		return nil
	case serr == nil:
		return engine.ErrRefused
	}
	return engine.ErrPlaceGone
}

func (a *area) send(ctx context.Context, at string, size int64, from io.Reader) error {
	c, body := a.d.call, func() (io.Reader, int64) { return from, size }
	if size <= small {
		raw, err := call.All(from, size)
		if err != nil {
			return err
		}
		body = func() (io.Reader, int64) { return bytes.NewReader(raw), size }
	} else {
		c.Single = true
	}
	res, err := a.d.do(ctx, c, http.MethodPut, at, false, map[string]string{"Content-Type": "application/octet-stream"}, body)
	if err != nil {
		return err
	}
	return res.Body.Close()
}

func (a *area) drop(ctx context.Context, at string) {
	ctx, end := context.WithTimeout(context.WithoutCancel(ctx), dropWait)
	defer end()
	if res, err := a.d.do(ctx, a.d.call, http.MethodDelete, at, false, nil, nil); err == nil {
		_ = res.Body.Close()
	}
}

func (a *area) Remove(ctx context.Context, name string) error {
	res, err := a.d.do(ctx, a.d.call, http.MethodDelete, path.Join(a.at, name), false, nil, nil)
	if errors.Is(err, engine.ErrNotFound) {
		return nil
	}
	if err != nil {
		return known(err)
	}
	return res.Body.Close()
}
