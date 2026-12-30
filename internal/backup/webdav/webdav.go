// Package webdav keeps backups on a WebDAV server such as Nextcloud.
package webdav

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/clouds/call"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/rest"
)

const (
	maxNote = 64 << 10
	partly  = ".part"
	props   = `<?xml version="1.0" encoding="utf-8"?><propfind xmlns="DAV:"><prop><resourcetype/><getcontentlength/><getlastmodified/></prop></propfind>`
	room    = `<?xml version="1.0" encoding="utf-8"?><propfind xmlns="DAV:"><prop><quota-available-bytes/><quota-used-bytes/></prop></propfind>`
)

var (
	// ErrSignIn is a user or a password the server does not take.
	ErrSignIn = fmt.Errorf("webdav: the user or the password is not taken: %w", engine.ErrRefused)
	// ErrProtocol is a server that answers and is no WebDAV server at this address.
	ErrProtocol = fmt.Errorf("webdav: no WebDAV there: %w", engine.ErrPlaceGone)
)

// Server is what the owner typed. Folder is below the address.
type Server struct {
	Address  string
	User     string
	Password engine.Secret
	Folder   string
}

type drive struct {
	s    Server
	call call.Caller

	mu   sync.Mutex
	base *url.URL
	made map[string]bool
}

func Open(s Server, h *http.Client) clouds.Drive {
	d := &drive{s: s, made: map[string]bool{}}
	d.call = call.Caller{HTTP: h, Judge: judge, Sign: func(r *http.Request, _ string) (string, error) {
		r.SetBasicAuth(s.User, s.Password.Open())
		return "password", nil
	}}
	return d
}

var errThere = errors.New("webdav: something is there already")

// errParent is a folder that is missing on the way to a file.
var errParent = errors.New("webdav: a folder is missing")

func judge(status int, _ http.Header, _ []byte) (bool, error) {
	switch {
	case status == http.StatusUnauthorized:
		return false, ErrSignIn
	case status == http.StatusForbidden:
		return false, engine.ErrRefused
	case status == http.StatusNotFound:
		return false, engine.ErrNotFound
	case status == http.StatusConflict:
		return false, errParent
	case status == http.StatusMethodNotAllowed, status == http.StatusPreconditionFailed:
		return false, errThere
	case status == http.StatusInsufficientStorage:
		return false, engine.ErrNoSpace
	case status == http.StatusRequestedRangeNotSatisfiable:
		return false, engine.ErrDamaged
	case status == http.StatusTooManyRequests, status == http.StatusServiceUnavailable:
		return false, call.ErrBusy
	case status >= 500, status == http.StatusLocked, status == http.StatusRequestTimeout:
		return false, call.ErrAgain
	case status/100 == 3:
		// Another address would get the password.
		return false, ErrProtocol
	}
	return false, engine.ErrRefused
}

// root is where the owner's files begin. An address without a path may be a Nextcloud, which says so without a password.
func (d *drive) root(ctx context.Context) (*url.URL, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.base != nil {
		return d.base, nil
	}
	u, err := url.Parse(d.s.Address)
	if err != nil {
		return nil, engine.ErrInvalid
	}
	if strings.Trim(u.Path, "/") == "" {
		var got struct {
			Installed bool   `json:"installed"`
			Version   string `json:"versionstring"`
		}
		c := d.call
		c.Sign = nil
		err := c.JSON(ctx, func(ctx context.Context) (*http.Request, error) {
			return http.NewRequestWithContext(ctx, http.MethodGet, u.JoinPath("status.php").String(), nil)
		}, &got)
		switch {
		case err == nil && got.Installed && got.Version != "":
			u = u.JoinPath("remote.php", "dav", "files", d.s.User)
		case ctx.Err() != nil:
			return nil, context.Cause(ctx)
		}
	}
	d.base = u
	return d.base, nil
}

func (d *drive) at(ctx context.Context, name string, folder bool) (string, error) {
	base, err := d.root(ctx)
	if err != nil {
		return "", err
	}
	u := *base
	if u.Path = strings.TrimSuffix(path.Join("/", base.Path, name), "/"); folder {
		u.Path += "/"
	}
	u.RawPath = ""
	return u.String(), nil
}

func (d *drive) do(ctx context.Context, c call.Caller, method, name string, folder bool, head map[string]string, body func() (io.Reader, int64)) (*http.Response, error) {
	at, err := d.at(ctx, name, folder)
	if err != nil {
		return nil, err
	}
	return c.Do(ctx, func(ctx context.Context) (*http.Request, error) {
		var from io.Reader
		size := int64(0)
		if body != nil {
			from, size = body()
		}
		r, err := http.NewRequestWithContext(ctx, method, at, from)
		if err != nil {
			return nil, engine.ErrInvalid
		}
		if from != nil {
			r.ContentLength = size
		}
		for k, v := range head {
			r.Header.Set(k, v)
		}
		return r, nil
	})
}

func text(s string) func() (io.Reader, int64) {
	return func() (io.Reader, int64) { return strings.NewReader(s), int64(len(s)) }
}

type multi struct {
	XMLName   xml.Name `xml:"DAV: multistatus"`
	Responses []struct {
		Href  string `xml:"DAV: href"`
		Props []struct {
			Status string `xml:"DAV: status"`
			Prop   struct {
				Type struct {
					Folder *struct{} `xml:"DAV: collection"`
				} `xml:"DAV: resourcetype"`
				Size string `xml:"DAV: getcontentlength"`
				Time string `xml:"DAV: getlastmodified"`
				Free string `xml:"DAV: quota-available-bytes"`
				Used string `xml:"DAV: quota-used-bytes"`
			} `xml:"DAV: prop"`
		} `xml:"DAV: propstat"`
	} `xml:"DAV: response"`
}

func (d *drive) find(ctx context.Context, name string, folder bool, depth, ask string) (multi, error) {
	var out multi
	res, err := d.do(ctx, d.call, "PROPFIND", name, folder, map[string]string{"Depth": depth, "Content-Type": "application/xml; charset=utf-8"}, text(ask))
	if errors.Is(err, errThere) || errors.Is(err, errParent) {
		return out, ErrProtocol
	}
	if err != nil {
		return out, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusMultiStatus {
		return out, ErrProtocol
	}
	return out, parse(res.Body, &out)
}

// parse reads an answer of at most call.MaxAnswer. Go's reader knows no entities but the five of XML itself.
func parse(from io.Reader, out *multi) error {
	raw, err := io.ReadAll(io.LimitReader(from, call.MaxAnswer+1))
	if err != nil {
		return engine.ErrPlaceGone
	}
	if len(raw) > call.MaxAnswer || xml.Unmarshal(raw, out) != nil {
		return ErrProtocol
	}
	return nil
}

type item struct {
	name   string
	folder bool
	size   int64
	at     time.Time
}

// items are what lies directly in a folder. Only the last part of an address counts, so an answer leads nowhere else.
func (m multi) items(self string) []item {
	var out []item
	for _, r := range m.Responses {
		u, err := url.Parse(r.Href)
		if err != nil {
			continue
		}
		at := strings.TrimSuffix(u.Path, "/")
		if at == self {
			continue
		}
		it := item{name: path.Base(at), size: -1}
		if it.name == "." || it.name == ".." || it.name == "/" {
			continue
		}
		for _, p := range r.Props {
			if !strings.Contains(p.Status, " 200") {
				continue
			}
			it.folder = it.folder || p.Prop.Type.Folder != nil
			if n, err := strconv.ParseInt(p.Prop.Size, 10, 64); err == nil && n >= 0 {
				it.size = n
			}
			if at, err := http.ParseTime(p.Prop.Time); err == nil {
				it.at = at
			}
		}
		if it.folder || it.size >= 0 {
			out = append(out, it)
		}
	}
	return out
}

func (d *drive) list(ctx context.Context, folder string) ([]item, error) {
	folder = path.Join(d.s.Folder, folder)
	got, err := d.find(ctx, folder, true, "1", props)
	if errors.Is(err, engine.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	base, err := d.root(ctx)
	if err != nil {
		return nil, err
	}
	return got.items(strings.TrimSuffix(path.Join("/", base.Path, folder), "/")), nil
}

func (d *drive) Knock(ctx context.Context) (clouds.Room, error) {
	got, err := d.find(ctx, "", true, "0", room)
	if errors.Is(err, engine.ErrNotFound) {
		return clouds.Room{}, ErrProtocol
	}
	if err != nil {
		return clouds.Room{}, err
	}
	var out clouds.Room
	for _, r := range got.Responses {
		for _, p := range r.Props {
			free, ferr := strconv.ParseInt(strings.TrimSpace(p.Prop.Free), 10, 64)
			used, uerr := strconv.ParseInt(strings.TrimSpace(p.Prop.Used), 10, 64)
			if ferr == nil && uerr == nil && free >= 0 && used >= 0 {
				out = clouds.Room{Used: used, Total: used + free}
			}
		}
	}
	return out, nil
}

func (d *drive) Folders(ctx context.Context, folder string) ([]string, error) {
	got, err := d.list(ctx, folder)
	var out []string
	for _, f := range got {
		if f.folder {
			out = append(out, f.name)
		}
	}
	return out, err
}

func (d *drive) Note(ctx context.Context, name string) ([]byte, error) {
	res, err := d.do(ctx, d.call, http.MethodGet, path.Join(d.s.Folder, name), false, nil, nil)
	if errors.Is(err, engine.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxNote))
	if err != nil {
		return nil, engine.ErrPlaceGone
	}
	return raw, nil
}

func (d *drive) PutNote(ctx context.Context, name string, raw []byte) error {
	if err := d.folder(ctx, d.s.Folder); err != nil {
		return err
	}
	res, err := d.do(ctx, d.call, http.MethodPut, path.Join(d.s.Folder, name), false, map[string]string{"Content-Type": "text/plain; charset=utf-8"},
		func() (io.Reader, int64) { return bytes.NewReader(raw), int64(len(raw)) })
	if err != nil {
		return known(err)
	}
	return res.Body.Close()
}

// known turns what only this package tells apart into an error of engine.
func known(err error) error {
	if errors.Is(err, errThere) || errors.Is(err, errParent) {
		return engine.ErrRefused
	}
	return err
}

// folder makes a folder and those above it, below the address of the owner's files.
func (d *drive) folder(ctx context.Context, name string) error {
	at := ""
	for part := range strings.SplitSeq(name, "/") {
		if part == "" {
			continue
		}
		at = path.Join(at, part)
		d.mu.Lock()
		made := d.made[at]
		d.mu.Unlock()
		if made {
			continue
		}
		res, err := d.do(ctx, d.call, "MKCOL", at, true, nil, nil)
		if err == nil {
			_ = res.Body.Close()
		} else if !errors.Is(err, errThere) {
			return known(err)
		}
		d.mu.Lock()
		d.made[at] = true
		d.mu.Unlock()
	}
	return nil
}

func (d *drive) forget() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.made = map[string]bool{}
}

func (d *drive) Area(_ context.Context, folder string) (rest.Files, error) {
	return &area{d, path.Join(d.s.Folder, folder), folder}, nil
}
