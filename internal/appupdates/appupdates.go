package appupdates

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/dialguard"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	maxSources  = 32
	fetchWait   = 2 * time.Minute
	idPrefix    = "aus"
	maxUpdates  = 5000
	maxErrorLen = 64
)

var (
	ErrInvalid  = errors.New("appupdates: invalid request")
	ErrNotFound = errors.New("appupdates: not found")
	ErrLimit    = errors.New("appupdates: too many sources")
	ErrFetch    = errors.New("appupdates: source unavailable")

	errPrivate = errors.New("appupdates: the source is not at a public address")
)

type Source struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	CreatedAt int64  `json:"createdAt"`
	CheckedAt int64  `json:"checkedAt"`
	Error     string `json:"error,omitempty" doc:"Why the last check failed, as a code"`
}

type Update struct {
	Package       string  `json:"package"`
	InstalledCode int64   `json:"installedCode"`
	Source        string  `json:"source"`
	Version       Version `json:"version"`
}

type Installed func(ctx context.Context) ([]deviceapi.Package, error)

type Service struct {
	Arch string
	// Also hears when the owner wants every source looked at now.
	Also      func()
	q         *db.Queries
	client    *http.Client
	files     *http.Client
	now       func() time.Time
	installed Installed

	mu      sync.RWMutex
	updates map[string]Update
	bases   map[string]string
}

func New(q *db.Queries, client *http.Client, now func() time.Time, installed Installed) *Service {
	if client == nil {
		client = publicClient()
	}
	c := *client
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) >= 5 {
			return ErrFetch
		}
		return nil
	}
	files := c
	files.Timeout = 0
	return &Service{q: q, client: &c, files: &files, now: now, installed: installed, updates: map[string]Update{}, bases: map[string]string{}}
}

// publicClient reaches public addresses only, also after a redirect: a source cannot point the server at its own network.
func publicClient() *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second, Control: dialguard.Public.Control(errPrivate)}
	return &http.Client{Timeout: fetchWait, Transport: &http.Transport{
		DialContext: d.DialContext, TLSHandshakeTimeout: 10 * time.Second, MaxResponseHeaderBytes: 64 << 10, ForceAttemptHTTP2: true,
		IdleConnTimeout: 30 * time.Second, MaxIdleConns: 4,
	}}
}

func CleanURL(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(raw) > 2048 {
		return "", false
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return u.String(), true
}

func sourceOf(r db.AppUpdateSource) Source {
	return Source{ID: r.ID, Name: r.Name, URL: r.Url, CreatedAt: r.CreatedAt, CheckedAt: r.CheckedAt, Error: r.Error}
}

func (s *Service) Sources(ctx context.Context) ([]Source, error) {
	rows, err := s.q.AppUpdateSourceList(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Source, 0, len(rows))
	for _, r := range rows {
		out = append(out, sourceOf(r))
	}
	return out, nil
}

func (s *Service) AddSource(ctx context.Context, name, raw string) (Source, error) {
	u, ok := CleanURL(raw)
	name = textcap.Line(name, 100)
	if !ok || name == "" {
		return Source{}, ErrInvalid
	}
	n, err := s.q.AppUpdateSourceCount(ctx)
	if err != nil {
		return Source{}, err
	}
	if n >= maxSources {
		return Source{}, ErrLimit
	}
	r := db.AppUpdateSource{ID: ids.New(idPrefix), Name: name, Url: u, CreatedAt: s.now().Unix()}
	if err := s.q.AppUpdateSourceCreate(ctx, db.AppUpdateSourceCreateParams{ID: r.ID, Name: r.Name, Url: r.Url, CreatedAt: r.CreatedAt}); err != nil {
		return Source{}, ErrInvalid
	}
	return sourceOf(r), nil
}

func (s *Service) DeleteSource(ctx context.Context, id string) error {
	n, err := s.q.AppUpdateSourceDelete(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	s.mu.Lock()
	for k, u := range s.updates {
		if u.Source == id {
			delete(s.updates, k)
		}
	}
	delete(s.bases, id)
	s.mu.Unlock()
	return nil
}

func (s *Service) Updates() []Update {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Update, 0, len(s.updates))
	for _, u := range s.updates {
		out = append(out, u)
	}
	slices.SortFunc(out, func(a, b Update) int {
		return strings.Compare(a.Package, b.Package)
	})
	return out
}

func (s *Service) get(ctx context.Context, base, file string, limit int64) (io.ReadCloser, int64, error) {
	return s.getURL(ctx, base+file, limit)
}

func (s *Service) getURL(ctx context.Context, target string, limit int64) (io.ReadCloser, int64, error) {
	return fetchURL(ctx, s.client, target, limit)
}

func fetchURL(ctx context.Context, client *http.Client, target string, limit int64) (io.ReadCloser, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, 0, ErrFetch
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, 0, ErrFetch
	}
	if res.StatusCode != http.StatusOK || res.ContentLength > limit {
		_ = res.Body.Close()
		return nil, 0, ErrFetch
	}
	return res.Body, res.ContentLength, nil
}

func (s *Service) fetchIndex(ctx context.Context, base string, wanted map[string]bool) (map[string][]Version, error) {
	if apiURL, host, ok := parseGitHubRepo(base); ok {
		return s.fetchGitHubIndex(ctx, apiURL, host, wanted)
	}
	out := map[string][]Version{}
	if err := s.ReadIndex(ctx, base, versionSink(wanted, out)); err != nil {
		return nil, err
	}
	return out, nil
}

// ReadIndex streams the checked index of an F-Droid repository into sink.
func (s *Service) ReadIndex(ctx context.Context, base string, sink Sink) error {
	body, _, err := s.get(ctx, base, "/entry.json", MaxEntryBytes)
	if err != nil {
		return err
	}
	e, err := DecodeEntry(body)
	_ = body.Close()
	if err != nil {
		return err
	}
	body, _, err = s.get(ctx, base, e.Index.Name, e.Index.Size)
	if err != nil {
		return err
	}
	defer body.Close()
	h := sha256.New()
	if err := WalkIndex(io.TeeReader(io.LimitReader(body, e.Index.Size), h), sink); err != nil {
		return err
	}
	if _, err := io.Copy(h, io.LimitReader(body, e.Index.Size)); err != nil {
		return ErrFetch
	}
	if hex.EncodeToString(h.Sum(nil)) != e.Index.SHA256 {
		return ErrIndex
	}
	return nil
}

func errorCode(err error) string {
	switch {
	case errors.Is(err, ErrIndex):
		return "bad_index"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	}
	return "unavailable"
}

func (s *Service) Check(ctx context.Context) error {
	sources, err := s.Sources(ctx)
	if err != nil {
		return err
	}
	inst, err := s.installed(ctx)
	if err != nil {
		return err
	}
	// What came from Google Play stays with it: another source must not take an app over behind the owner's back.
	inst = slices.DeleteFunc(inst, func(p deviceapi.Package) bool { return p.System || p.Installer == deviceapi.PackagePlayStandIn })
	wanted := map[string]bool{}
	for _, p := range inst {
		wanted[p.Package] = true
	}
	updates, bases := map[string]Update{}, map[string]string{}
	for _, src := range sources {
		idx, err := s.fetchIndex(ctx, src.URL, wanted)
		code := ""
		if err != nil {
			code = errorCode(err)
		}
		_ = s.q.AppUpdateSourceChecked(ctx, db.AppUpdateSourceCheckedParams{CheckedAt: s.now().Unix(), Error: code, ID: src.ID})
		if err != nil {
			continue
		}
		bases[src.ID] = src.URL
		for _, p := range inst {
			if len(updates) >= maxUpdates {
				continue
			}
			v, ok := Best(running(s.Arch, idx[p.Package]), p.VersionCode, p.Signers)
			if ok && (updates[p.Package].Version.VersionCode < v.VersionCode) {
				updates[p.Package] = Update{Package: p.Package, InstalledCode: p.VersionCode, Source: src.ID, Version: v}
			}
		}
	}
	s.mu.Lock()
	s.updates, s.bases = updates, bases
	s.mu.Unlock()
	return nil
}

func (s *Service) Find(pkg string) (Update, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.updates[pkg]
	return u, ok
}

func (s *Service) Open(ctx context.Context, pkg string) (Update, io.ReadCloser, error) {
	s.mu.RLock()
	u, ok := s.updates[pkg]
	base := s.bases[u.Source]
	s.mu.RUnlock()
	if !ok || base == "" {
		return Update{}, nil, ErrNotFound
	}
	body, err := s.Fetch(ctx, base, u.Version)
	if err != nil {
		return Update{}, nil, err
	}
	return u, body, nil
}

func (s *Service) Done(pkg string) {
	s.mu.Lock()
	delete(s.updates, pkg)
	s.mu.Unlock()
}
