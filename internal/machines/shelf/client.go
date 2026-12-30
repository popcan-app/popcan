package shelf

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/rest"
)

const (
	maxList = 64 << 20
	tries   = 3
	answers = 2 * time.Minute
)

// Dial opens a connection to the shelf of a machine.
type Dial func(ctx context.Context, machine string) (net.Conn, error)

type ways struct{ dial Dial }

// Through makes the ways of the main machine out of the tunnel.
func Through(dial Dial) Shelves { return ways{dial} }

func (w ways) client(machine string) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext:           func(ctx context.Context, _, _ string) (net.Conn, error) { return w.dial(ctx, machine) },
			ResponseHeaderTimeout: answers, IdleConnTimeout: time.Minute, MaxIdleConnsPerHost: 4, DisableCompression: true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (w ways) Open(machine string) clouds.Drive { return drive{w.client(machine)} }

func (w ways) Facts(ctx context.Context, machine string) (Facts, error) {
	var f Facts
	c := w.client(machine)
	defer c.CloseIdleConnections()
	return f, drive{c}.get(ctx, "/facts", &f)
}

type drive struct{ http *http.Client }

func (d drive) send(ctx context.Context, method, at string, body io.Reader, size int64, begins string) (*http.Response, error) {
	u := url.URL{Scheme: "http", Host: "shelf.invalid", Path: at}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, engine.ErrFailed
	}
	if body != nil {
		req.ContentLength = size
	}
	if begins != "" {
		req.Header.Set("Range", begins)
	}
	res, err := d.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: %w", engine.ErrPlaceGone, err)
	}
	switch res.StatusCode {
	case http.StatusOK, http.StatusPartialContent:
		return res, nil
	case http.StatusNotFound:
		err = engine.ErrNotFound
	case http.StatusForbidden:
		err = engine.ErrRefused
	case http.StatusInsufficientStorage:
		err = engine.ErrNoSpace
	case http.StatusRequestedRangeNotSatisfiable:
		err = engine.ErrDamaged
	default:
		err = engine.ErrPlaceGone
	}
	_ = res.Body.Close()
	return nil, err
}

// again repeats what a short cut of the tunnel may have broken.
func again(ctx context.Context, do func() error) error {
	for n := 1; ; n++ {
		err := do()
		if err == nil || n == tries || !errors.Is(err, engine.ErrPlaceGone) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(n) * time.Second):
		}
	}
}

func (d drive) get(ctx context.Context, at string, into any) error {
	return again(ctx, func() error {
		res, err := d.send(ctx, http.MethodGet, at, nil, 0, "")
		if err != nil {
			return err
		}
		defer func() { _ = res.Body.Close() }()
		if json.NewDecoder(io.LimitReader(res.Body, maxList)).Decode(into) != nil {
			return engine.ErrPlaceGone
		}
		return nil
	})
}

func (d drive) Knock(ctx context.Context) (clouds.Room, error) {
	var f Facts
	err := d.get(ctx, "/facts", &f)
	used := max(f.Bytes, 0) + max(f.Gone, 0)
	return clouds.Room{Used: used, Total: used + max(f.Free, 0)}, err
}

func (d drive) Folders(ctx context.Context, folder string) ([]string, error) {
	var out []string
	return out, d.get(ctx, "/folders/"+strings.Trim(folder, "/"), &out)
}

func (d drive) Note(ctx context.Context, name string) (raw []byte, err error) {
	err = again(ctx, func() error {
		res, err := d.send(ctx, http.MethodGet, "/notes/"+name, nil, 0, "")
		if errors.Is(err, engine.ErrNotFound) {
			raw = nil
			return nil
		}
		if err != nil {
			return err
		}
		defer func() { _ = res.Body.Close() }()
		if raw, err = io.ReadAll(io.LimitReader(res.Body, maxNote+1)); err != nil {
			return engine.ErrPlaceGone
		}
		return nil
	})
	return raw, err
}

func (d drive) done(ctx context.Context, method, at string, body io.Reader, size int64) error {
	res, err := d.send(ctx, method, at, body, size, "")
	if err != nil {
		return err
	}
	return res.Body.Close()
}

func (d drive) PutNote(ctx context.Context, name string, raw []byte) error {
	return again(ctx, func() error {
		return d.done(ctx, http.MethodPut, "/notes/"+name, strings.NewReader(string(raw)), int64(len(raw)))
	})
}

func (d drive) Area(_ context.Context, folder string) (rest.Files, error) {
	if !areaName.MatchString(folder) {
		return nil, engine.ErrRefused
	}
	return area{d, folder}, nil
}

type area struct {
	drive
	folder string
}

func (a area) at(name string) string { return "/" + areas + "/" + a.folder + "/" + name }

func (a area) List(ctx context.Context, folder string) ([]rest.File, error) {
	var got []listed
	if err := a.get(ctx, "/list/"+a.folder+"/"+folder, &got); err != nil {
		return nil, err
	}
	out := make([]rest.File, 0, len(got))
	for _, f := range got {
		if object(f.Name) && f.Size >= 0 {
			out = append(out, rest.File{Name: f.Name, Size: f.Size})
		}
	}
	return out, nil
}

func (a area) Stat(ctx context.Context, name string) (f rest.File, err error) {
	err = again(ctx, func() error {
		res, err := a.send(ctx, http.MethodHead, a.at(name), nil, 0, "")
		if err != nil {
			return err
		}
		f = rest.File{Name: name, Size: res.ContentLength}
		return res.Body.Close()
	})
	return f, err
}

func (a area) Open(ctx context.Context, name string, offset, length int64) (out io.ReadCloser, err error) {
	begins := ""
	if offset > 0 || length > 0 {
		begins = "bytes=" + strconv.FormatInt(offset, 10) + "-"
		if length > 0 {
			begins += strconv.FormatInt(offset+length-1, 10)
		}
	}
	err = again(ctx, func() error {
		res, err := a.send(ctx, http.MethodGet, a.at(name), nil, 0, begins)
		if err != nil {
			return err
		}
		if length > 0 && res.ContentLength != length {
			_ = res.Body.Close()
			return engine.ErrDamaged
		}
		out = res.Body
		return nil
	})
	return out, err
}

func (a area) Put(ctx context.Context, name string, size int64, from io.Reader) error {
	return a.done(ctx, http.MethodPut, a.at(name), io.NopCloser(from), size)
}

func (a area) Remove(ctx context.Context, name string) error {
	return again(ctx, func() error {
		if err := a.done(ctx, http.MethodDelete, a.at(name), nil, 0); !errors.Is(err, engine.ErrNotFound) {
			return err
		}
		return nil
	})
}
