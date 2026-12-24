package blocklist

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"
)

var (
	ErrFetch  = errors.New("blocklist: fetch failed")
	ErrSource = errors.New("blocklist: invalid source")
	ErrShrunk = fmt.Errorf("%w: list empty or shrank", ErrFetch)
)

const ShrinkFactor = 10

type Source struct {
	ID  string
	URL string
}

type Fetcher struct {
	Client   *http.Client
	Sources  []Source
	Previous func(id string) int

	mu     sync.Mutex
	failed map[string]bool
	// turn keeps a fetch and what is recorded of it together, so that an older answer never lands on a newer one.
	turn sync.Mutex
}

type Schedule struct {
	Every   time.Duration
	Retry   time.Duration
	Poll    time.Duration
	Enabled func(ctx context.Context) []string
	Fetched func(id string) time.Time
	Now     func() time.Time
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
	if err != nil {
		return List{}, err
	}
	prev := 0
	if f.Previous != nil {
		prev = f.Previous(src.ID)
	}
	if len(l.Domains) == 0 || len(l.Domains)*ShrinkFactor < prev {
		return List{}, ErrShrunk
	}
	return l, nil
}

func (f *Fetcher) deliver(ctx context.Context, src Source, sink func(id string, l List, err error)) (failed, stopped bool) {
	f.turn.Lock()
	defer f.turn.Unlock()
	l, err := f.Fetch(ctx, src)
	if ctx.Err() != nil {
		return false, true
	}
	sink(src.ID, l, err)
	return err != nil, false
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

func (f *Fetcher) Run(ctx context.Context, s Schedule, sink func(id string, l List, err error)) {
	sc := f.schedule(s)
	sc.poll(ctx, sink)
	t := time.NewTicker(sc.s.Poll)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			sc.poll(ctx, sink)
		}
	}
}

type scheduler struct {
	f    *Fetcher
	s    Schedule
	next map[string]time.Time
	seen map[string]time.Time
}

func (f *Fetcher) schedule(s Schedule) *scheduler {
	if s.Now == nil {
		s.Now = time.Now
	}
	s.Every = positive(s.Every, 24*time.Hour)
	s.Retry = positive(s.Retry, time.Hour)
	s.Poll = positive(s.Poll, time.Minute)
	sc := &scheduler{f: f, s: s, next: map[string]time.Time{}, seen: map[string]time.Time{}}
	for _, src := range f.Sources {
		if s.Fetched != nil {
			if at := s.Fetched(src.ID); !at.IsZero() {
				sc.next[src.ID], sc.seen[src.ID] = at.Add(s.Every), at
			}
		}
	}
	return sc
}

func (f *Fetcher) mark(id string, failed bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failed == nil {
		f.failed = map[string]bool{}
	}
	if failed {
		f.failed[id] = true
	} else {
		delete(f.failed, id)
	}
}

func (f *Fetcher) takeFailed(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	failed := f.failed[id]
	delete(f.failed, id)
	return failed
}

// Refresh fetches the enabled sources now, whenever they were fetched last.
func (f *Fetcher) Refresh(ctx context.Context, enabled []string, sink func(id string, l List, err error)) {
	for _, src := range f.Sources {
		if ctx.Err() != nil {
			return
		}
		if !slices.Contains(enabled, src.ID) {
			continue
		}
		failed, stopped := f.deliver(ctx, src, sink)
		if stopped {
			return
		}
		f.mark(src.ID, failed)
	}
}

func (sc *scheduler) poll(ctx context.Context, sink func(id string, l List, err error)) {
	on := map[string]bool{}
	if sc.s.Enabled != nil {
		for _, id := range sc.s.Enabled(ctx) {
			on[id] = true
		}
	}
	for _, src := range sc.f.Sources {
		if ctx.Err() != nil {
			return
		}
		if sc.s.Fetched != nil {
			if at := sc.s.Fetched(src.ID); at.After(sc.seen[src.ID]) {
				sc.next[src.ID], sc.seen[src.ID] = at.Add(sc.s.Every), at
			}
		}
		if sc.f.takeFailed(src.ID) {
			sc.next[src.ID] = sc.s.Now().Add(sc.s.Retry)
		}
		if !on[src.ID] || sc.s.Now().Before(sc.next[src.ID]) {
			continue
		}
		failed, stopped := sc.f.deliver(ctx, src, sink)
		if stopped {
			return
		}
		if failed {
			sc.next[src.ID] = sc.s.Now().Add(sc.s.Retry)
		} else {
			sc.next[src.ID] = sc.s.Now().Add(sc.s.Every)
		}
	}
}

func positive(v, def time.Duration) time.Duration {
	if v <= 0 {
		return def
	}
	return v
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

func (d Dir) Fetched(id string) time.Time {
	p, ok := d.file(id)
	if !ok {
		return time.Time{}
	}
	fi, err := os.Stat(p)
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}

func (d Dir) Count(id string) int {
	l, err := d.Load(id)
	if err != nil {
		return 0
	}
	return len(l.Domains)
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
