package onedrive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"

	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/clouds/call"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/rest"
)

const (
	small    = 4 << 20
	maxNote  = 64 << 10
	maxPages = 2000
	// atOnce is how many folders are listed side by side.
	atOnce = 4
)

type drive struct {
	call    call.Caller
	account string
}

func newDrive(c call.Caller) *drive { return &drive{call: c} }

// at is the address of a path in Popcan's own folder; what is asked of it follows after a colon.
func at(what string, parts ...string) string {
	p := path.Join(parts...)
	if p == "" {
		return graphAt + "/special/approot" + what
	}
	at := graphAt + "/special/approot:" + (&url.URL{Path: "/" + p}).EscapedPath()
	if what != "" {
		at += ":" + what
	}
	return at
}

func request(method, at, kind string, raw []byte) call.Request {
	return func(ctx context.Context) (*http.Request, error) {
		r, err := http.NewRequestWithContext(ctx, method, at, bytes.NewReader(raw))
		if err == nil && kind != "" {
			r.Header.Set("Content-Type", kind)
		}
		return r, err
	}
}

// top is the id of the drive that has Popcan's folder. The first question makes the folder.
func (d *drive) top(ctx context.Context) (string, error) {
	var got struct {
		Parent struct {
			Drive string `json:"driveId"`
		} `json:"parentReference"`
	}
	err := d.call.JSON(ctx, request(http.MethodGet, at(""), "", nil), &got)
	if err == nil && got.Parent.Drive == "" {
		err = engine.ErrPlaceGone
	}
	return got.Parent.Drive, err
}

type facts struct {
	Owner struct {
		User struct {
			Name string `json:"displayName"`
			Mail string `json:"email"`
		} `json:"user"`
	} `json:"owner"`
	Quota struct {
		Used  int64 `json:"used"`
		Total int64 `json:"total"`
	} `json:"quota"`
}

func (d *drive) about(ctx context.Context) (facts, error) {
	var got facts
	return got, d.call.JSON(ctx, request(http.MethodGet, graphAt+"?$select=owner,quota", "", nil), &got)
}

func (d *drive) Knock(ctx context.Context) (clouds.Room, error) {
	id, err := d.top(ctx)
	if err != nil {
		return clouds.Room{}, err
	}
	if d.account != "" && id != d.account {
		return clouds.Room{}, engine.ErrRefused
	}
	got, err := d.about(ctx)
	if errors.Is(err, engine.ErrRefused) || errors.Is(err, engine.ErrNotFound) {
		return clouds.Room{}, nil
	}
	return clouds.Room{Used: got.Quota.Used, Total: got.Quota.Total}, err
}

type item struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Folder *struct {
		Children int `json:"childCount"`
	} `json:"folder"`
	File *struct{} `json:"file"`
}

func (d *drive) list(ctx context.Context, folder string) ([]item, error) {
	var out []item
	next := at("/children", folder) + "?$top=999&$select=name,size,file,folder"
	for range maxPages {
		var got struct {
			Next  string `json:"@odata.nextLink"`
			Value []item `json:"value"`
		}
		err := d.call.JSON(ctx, request(http.MethodGet, next, "", nil), &got)
		if errors.Is(err, engine.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		out = append(out, got.Value...)
		if got.Next == "" {
			return out, nil
		}
		// The token goes with this request, so it goes nowhere else.
		if u, err := url.Parse(got.Next); err != nil || u.Scheme != "https" || u.Host != "graph.microsoft.com" {
			return nil, engine.ErrPlaceGone
		}
		next = got.Next
	}
	return nil, engine.ErrPlaceGone
}

func (d *drive) Folders(ctx context.Context, folder string) ([]string, error) {
	got, err := d.list(ctx, folder)
	var out []string
	for _, f := range got {
		if f.Folder != nil {
			out = append(out, f.Name)
		}
	}
	return out, err
}

func (d *drive) Note(ctx context.Context, name string) ([]byte, error) {
	body, err := d.open(ctx, name, 0, 0)
	if errors.Is(err, engine.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(body, maxNote))
	if err != nil {
		return nil, engine.ErrPlaceGone
	}
	return raw, nil
}

func (d *drive) PutNote(ctx context.Context, name string, raw []byte) error {
	return d.call.JSON(ctx, request(http.MethodPut, at("/content?@microsoft.graph.conflictBehavior=replace", name), "text/plain; charset=utf-8", raw), nil)
}

func (d *drive) stat(ctx context.Context, name string) (item, error) {
	var got item
	err := d.call.JSON(ctx, request(http.MethodGet, at("", name)+"?$select=name,size,file,folder", "", nil), &got)
	if err == nil && got.File == nil {
		err = engine.ErrNotFound
	}
	return got, err
}

// outside answers an address Microsoft named, when it is one of its own hosts.
func outside(s string) (string, error) {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !clouds.Ends(u.Hostname(), elsewhere...) {
		return "", engine.ErrPlaceGone
	}
	return s, nil
}

func (d *drive) unsigned() call.Caller {
	c := d.call
	c.Sign = nil
	return c
}

func (d *drive) open(ctx context.Context, name string, offset, length int64) (io.ReadCloser, error) {
	part := func(r call.Request) call.Request {
		return func(ctx context.Context) (*http.Request, error) {
			r, err := r(ctx)
			if h := call.Range(offset, length); err == nil && h != "" {
				r.Header.Set("Range", h)
			}
			return r, err
		}
	}
	res, err := d.call.Do(ctx, part(request(http.MethodGet, at("/content", name), "", nil)))
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusFound {
		_ = res.Body.Close()
		to, err := outside(res.Header.Get("Location"))
		if err != nil {
			return nil, err
		}
		if res, err = d.unsigned().Do(ctx, part(request(http.MethodGet, to, "", nil))); err != nil { //nolint:bodyclose // its reader closes it
			return nil, err
		}
	}
	return call.Part(res.Body, res.StatusCode == http.StatusOK, offset, length)
}

func (d *drive) Area(_ context.Context, folder string) (rest.Files, error) {
	return &area{d, folder}, nil
}

type area struct {
	d  *drive
	at string
}

func (a *area) List(ctx context.Context, folder string) ([]rest.File, error) {
	got, err := a.d.list(ctx, path.Join(a.at, folder))
	if err != nil {
		return nil, err
	}
	var out []rest.File
	add := func(in string, items []item) {
		for _, f := range items {
			if f.File != nil {
				out = append(out, rest.File{Name: in + "/" + f.Name, Size: f.Size})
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
		if f.Folder == nil || f.Folder.Children == 0 {
			continue
		}
		g.Go(func() error {
			in := path.Join(folder, f.Name)
			items, err := a.d.list(ctx, path.Join(a.at, in))
			mu.Lock()
			defer mu.Unlock()
			add(in, items)
			return err
		})
	}
	return out, g.Wait()
}

func (a *area) Stat(ctx context.Context, name string) (rest.File, error) {
	got, err := a.d.stat(ctx, path.Join(a.at, name))
	return rest.File{Name: name, Size: got.Size}, err
}

func (a *area) Open(ctx context.Context, name string, offset, length int64) (io.ReadCloser, error) {
	return a.d.open(ctx, path.Join(a.at, name), offset, length)
}

func (a *area) Put(ctx context.Context, name string, size int64, from io.Reader) error {
	full := path.Join(a.at, name)
	var err error
	if size <= small {
		var raw []byte
		if raw, err = call.All(from, size); err != nil {
			return err
		}
		err = a.d.call.JSON(ctx, request(http.MethodPut, at("/content?@microsoft.graph.conflictBehavior=fail", full), "application/octet-stream", raw), nil)
	} else {
		err = a.d.large(ctx, full, size, from)
	}
	if !errors.Is(err, errThere) {
		return err
	}
	if got, err := a.Stat(ctx, name); err != nil || got.Size != size {
		return errors.Join(engine.ErrRefused, err)
	}
	return nil
}

func (d *drive) large(ctx context.Context, name string, size int64, from io.Reader) error {
	raw, _ := json.Marshal(map[string]any{"item": map[string]string{"@microsoft.graph.conflictBehavior": "fail"}})
	var got struct {
		To string `json:"uploadUrl"`
	}
	if err := d.call.JSON(ctx, request(http.MethodPost, at("/createUploadSession", name), "application/json", raw), &got); err != nil {
		return err
	}
	to, err := outside(got.To)
	if err != nil {
		return err
	}
	return d.upload(to, size).Go(ctx, from)
}

func (d *drive) upload(to string, size int64) call.Upload {
	c := d.unsigned()
	// far reads how much of the upload Microsoft has. An answer that names no next part is that of the finished file.
	far := func(ctx context.Context, c call.Caller, r call.Request) (int64, error) {
		var got struct {
			Next []string `json:"nextExpectedRanges"`
		}
		if err := c.JSON(ctx, r, &got); errors.Is(err, engine.ErrNotFound) {
			return 0, call.ErrAgain
		} else if errors.Is(err, engine.ErrDamaged) {
			// The piece came before; Has tells where to go on.
			return 0, engine.ErrPlaceGone
		} else if err != nil {
			return 0, err
		}
		if len(got.Next) == 0 {
			return size, nil
		}
		from, _, _ := strings.Cut(got.Next[0], "-")
		n, err := strconv.ParseInt(from, 10, 64)
		if err != nil {
			return 0, engine.ErrPlaceGone
		}
		return n, nil
	}
	once := c
	once.Once = true
	return call.Upload{
		Size: size, Wait: c.Wait,
		Send: func(ctx context.Context, at int64, piece []byte) (int64, error) {
			return far(ctx, once, func(ctx context.Context) (*http.Request, error) {
				r, err := request(http.MethodPut, to, "application/octet-stream", piece)(ctx)
				if err == nil {
					r.Header.Set("Content-Range", call.Content(at, int64(len(piece)), size))
				}
				return r, err
			})
		},
		Has: func(ctx context.Context) (int64, error) { return far(ctx, c, request(http.MethodGet, to, "", nil)) },
	}
}

func (a *area) Remove(ctx context.Context, name string) error {
	err := a.d.call.JSON(ctx, request(http.MethodDelete, at("", a.at, name), "", nil), nil)
	if errors.Is(err, engine.ErrNotFound) {
		return nil
	}
	return err
}
