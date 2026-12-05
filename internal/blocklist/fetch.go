package blocklist

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

var (
	ErrFetch  = errors.New("blocklist: fetch failed")
	ErrSource = errors.New("blocklist: invalid source")
)

type Source struct {
	ID  string
	URL string
}

type Fetcher struct {
	Client  *http.Client
	Sources []Source
}

var idRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

func (s Source) valid() bool {
	u, err := url.Parse(s.URL)
	return idRe.MatchString(s.ID) && err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.User == nil
}

func (f *Fetcher) Fetch(ctx context.Context, src Source) (List, error) {
	if !src.valid() {
		return List{}, ErrSource
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.URL, nil)
	if err != nil {
		return List{}, ErrSource
	}
	c := f.Client
	if c == nil {
		c = http.DefaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return List{}, ErrFetch
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return List{}, ErrFetch
	}
	l, err := Parse(resp.Body)
	if errors.Is(err, ErrList) {
		return List{}, ErrFetch
	}
	return l, err
}

func (f *Fetcher) FetchAll(ctx context.Context, sink func(id string, l List, err error)) {
	for _, src := range f.Sources {
		if ctx.Err() != nil {
			return
		}
		l, err := f.Fetch(ctx, src)
		sink(src.ID, l, err)
	}
}

func (f *Fetcher) Run(ctx context.Context, every time.Duration, sink func(id string, l List, err error)) {
	f.FetchAll(ctx, sink)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			f.FetchAll(ctx, sink)
		}
	}
}

type Dir struct {
	Path string
}

func (d Dir) file(id string) (string, bool) {
	if !idRe.MatchString(id) {
		return "", false
	}
	return filepath.Join(d.Path, id+".txt"), true
}

func (d Dir) Save(id string, l List) error {
	p, ok := d.file(id)
	if !ok {
		return ErrSource
	}
	if err := os.MkdirAll(d.Path, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(d.Path, ".list-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(l.Encode()); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

func (d Dir) Load(id string) (List, error) {
	p, ok := d.file(id)
	if !ok {
		return List{}, ErrSource
	}
	b, err := os.ReadFile(p) //nolint:gosec // the path is the data directory and a validated id
	if err != nil {
		return List{}, err
	}
	return Decode(bytes.NewReader(b))
}
