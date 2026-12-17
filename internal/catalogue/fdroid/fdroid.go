// Package fdroid is the catalogue of F-Droid index v2 repositories.
package fdroid

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/catalogue"
)

const (
	Main = "https://f-droid.org/repo"

	fresh      = 6 * time.Hour
	retryAfter = time.Minute
	loadWait   = 10 * time.Minute
	maxRecord  = 1 << 20
	maxHeader  = 64 << 20
	maxBody    = 256 << 20
	format     = 2
)

// Repo reads a repository. appupdates.Service is one.
type Repo interface {
	ReadIndex(ctx context.Context, base string, sink appupdates.Sink) error
	Fetch(ctx context.Context, base string, v appupdates.Version) (io.ReadCloser, error)
}

type Options struct {
	ID   string
	Name string
	// Base is the repository's https address.
	Base string
	// Dir keeps the index between restarts. Nothing in it is worth a backup.
	Dir  string
	Arch string
	Repo Repo
	Now  func() time.Time
	Log  *slog.Logger
}

// line is what stays in memory for a package: enough to search and to find the rest on disk.
type line struct {
	Package  string   `json:"p"`
	Name     string   `json:"n"`
	Summary  string   `json:"s,omitempty"`
	By       string   `json:"b,omitempty"`
	Icon     string   `json:"i,omitempty"`
	Warnings []string `json:"w,omitempty"`
	License  string   `json:"c,omitempty"`
	Size     int64    `json:"z,omitempty"`
	Updated  int64    `json:"u,omitempty"`
	Off      int64    `json:"o"`
	Len      int      `json:"l"`

	name, text string
}

type header struct {
	Format int    `json:"format"`
	Base   string `json:"base"`
	At     int64  `json:"at"`
	Terms  terms  `json:"terms"`
	Lines  []line `json:"lines"`
	Body   string `json:"body"`
	Size   int64  `json:"size"`
}

type Source struct {
	o Options

	mu      sync.Mutex
	head    *header
	body    *os.File
	loading chan struct{}
	opened  bool
	failed  catalogue.Reason
	retry   time.Time
	ctx     context.Context
	stop    context.CancelFunc
	done    sync.WaitGroup
}

func New(o Options) *Source {
	ctx, stop := context.WithCancel(context.Background())
	return &Source{o: o, ctx: ctx, stop: stop}
}

func (s *Source) Close() error {
	s.stop()
	s.done.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.head = nil
	if s.body == nil {
		return nil
	}
	f := s.body
	s.body = nil
	return f.Close()
}

func (s *Source) headPath() string { return filepath.Join(s.o.Dir, "index.json") }

// use answers the index, and starts to load it when there is none or it is old.
func (s *Source) use() (*header, *os.File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return nil, nil, catalogue.Unavailable(catalogue.ReasonUnreachable)
	}
	if !s.opened {
		s.opened = true
		s.restore()
	}
	now := s.o.Now()
	if s.loading == nil && now.After(s.retry) && (s.head == nil || now.Sub(time.Unix(s.head.At, 0)) > fresh) {
		ready := make(chan struct{})
		s.loading = ready
		s.done.Go(func() { s.load(ready) })
	}
	if s.head != nil {
		return s.head, s.body, nil
	}
	if s.loading != nil {
		return nil, nil, catalogue.Unavailable(catalogue.ReasonLoading)
	}
	return nil, nil, catalogue.Unavailable(cmp.Or(s.failed, catalogue.ReasonUnreachable))
}

// Refresh loads the index now and waits for it.
func (s *Source) Refresh(ctx context.Context) error {
	s.mu.Lock()
	if s.head != nil {
		s.head.At = 0
	}
	s.retry = time.Time{}
	s.mu.Unlock()
	_, _, _ = s.use()
	s.mu.Lock()
	ready := s.loading
	s.mu.Unlock()
	if ready != nil {
		select {
		case <-ready:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed != "" {
		return catalogue.Unavailable(s.failed)
	}
	return nil
}

func (s *Source) load(ready chan struct{}) {
	ctx, cancel := context.WithTimeout(s.ctx, loadWait)
	defer cancel()
	head, body, err := s.build(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	defer close(ready)
	s.loading = nil
	if err != nil {
		s.failed, s.retry = catalogue.ReasonUnreachable, s.o.Now().Add(retryAfter)
		if errors.Is(err, appupdates.ErrIndex) {
			s.failed = catalogue.ReasonBroken
		}
		if s.o.Log != nil && ctx.Err() == nil {
			s.o.Log.Warn("an app repository could not be read", "source", s.o.ID, "reason", s.failed)
		}
		return
	}
	old := s.body
	s.head, s.body, s.failed = head, body, ""
	if old != nil {
		name := old.Name()
		_ = old.Close()
		_ = os.Remove(name)
	}
}

// build writes the index of the repository to a new file and keeps it only when all of it was right.
func (s *Source) build(ctx context.Context) (h *header, body *os.File, err error) {
	if err := os.MkdirAll(s.o.Dir, 0o700); err != nil {
		return nil, nil, err
	}
	f, err := os.CreateTemp(s.o.Dir, "apps-*.bin")
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		if err != nil {
			_ = f.Close()
			_ = os.Remove(f.Name())
		}
	}()
	h = &header{Format: format, Base: s.o.Base, At: s.o.Now().Unix(), Body: filepath.Base(f.Name())}
	w := bufio.NewWriter(f)
	err = s.o.Repo.ReadIndex(ctx, s.o.Base, appupdates.Sink{
		Repo: func(raw json.RawMessage) error {
			var err error
			h.Terms, err = decodeRepo(raw)
			return err
		},
		Package: func(pkg string, raw json.RawMessage) error {
			r, ok := decodePackage(pkg, raw, s.o.Arch)
			if !ok {
				return nil
			}
			b, err := pack(r)
			if err != nil || h.Size+int64(len(b)) > maxBody {
				return appupdates.ErrIndex
			}
			if len(b) == 0 {
				return nil
			}
			if _, err := w.Write(b); err != nil {
				return err
			}
			h.Lines = append(h.Lines, line{
				Package: strings.Clone(pkg), Name: r.App.Name, Summary: r.App.Summary, By: r.App.Developer, Icon: r.Icon, Warnings: r.App.Warnings, License: r.App.License, Size: r.App.Size, Updated: r.App.Updated, Off: h.Size, Len: len(b),
			})
			h.Size += int64(len(b))
			return nil
		},
	})
	if err == nil {
		err = w.Flush()
	}
	if err == nil {
		err = s.save(h)
	}
	if err != nil {
		return nil, nil, err
	}
	h.ready()
	return h, f, nil
}

// pack answers nothing for a record too large to be read back.
func pack(r record) ([]byte, error) {
	raw, err := json.Marshal(r)
	if err != nil || len(raw) > maxRecord {
		return nil, err
	}
	var buf bytes.Buffer
	z, _ := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if _, err = z.Write(raw); err == nil {
		err = z.Close()
	}
	return buf.Bytes(), err
}

func unpack(b []byte) (record, error) {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return record{}, err
	}
	var r record
	err = json.NewDecoder(io.LimitReader(z, maxRecord)).Decode(&r)
	if err == nil && len(r.Files) != len(r.App.Versions) {
		err = appupdates.ErrIndex
	}
	return r, err
}

func (s *Source) save(h *header) error {
	tmp := s.headPath() + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	err = json.NewEncoder(w).Encode(h)
	if err == nil {
		err = w.Flush()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, s.headPath())
	}
	return err
}

// restore takes the index of the last run, and drops what does not belong to it. The caller holds mu.
func (s *Source) restore() {
	h, f := s.read()
	keep := ""
	if h != nil {
		keep = h.Body
		h.ready()
		s.head, s.body = h, f
	}
	left, _ := filepath.Glob(filepath.Join(s.o.Dir, "apps-*.bin"))
	for _, p := range left {
		if filepath.Base(p) != keep {
			_ = os.Remove(p)
		}
	}
}

func (s *Source) read() (*header, *os.File) {
	raw, err := os.Open(s.headPath())
	if err != nil {
		return nil, nil
	}
	defer raw.Close()
	var h header
	if json.NewDecoder(io.LimitReader(raw, maxHeader)).Decode(&h) != nil || h.Format != format || h.Base != s.o.Base || filepath.Base(h.Body) != h.Body || !strings.HasPrefix(h.Body, "apps-") {
		return nil, nil
	}
	f, err := os.Open(filepath.Join(s.o.Dir, h.Body))
	if err != nil {
		return nil, nil
	}
	if st, err := f.Stat(); err != nil || st.Size() != h.Size {
		_ = f.Close()
		return nil, nil
	}
	return &h, f
}

func (h *header) ready() {
	for i := range h.Lines {
		l := &h.Lines[i]
		l.name = strings.ToLower(l.Name)
		l.text = strings.ToLower(l.Summary + "\n" + l.By)
	}
	slices.SortFunc(h.Lines, func(a, b line) int { return strings.Compare(a.Package, b.Package) })
}

func (s *Source) Info(context.Context) catalogue.Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		s.opened = true
		s.restore()
	}
	in := catalogue.Info{ID: s.o.ID, Kind: catalogue.KindFDroid, Name: s.o.Name, Available: true, Versions: true}
	switch {
	case s.head != nil:
		in.Apps, in.CheckedAt = len(s.head.Lines), s.head.At
	case s.loading != nil:
		in.Available, in.Reason = false, catalogue.ReasonLoading
	case s.failed != "":
		in.Available, in.Reason = false, s.failed
	}
	return in
}

func rank(l *line, q string, words []string) int {
	pkg := strings.ToLower(l.Package)
	switch {
	case pkg == q:
		return 0
	case l.name == q:
		return 1
	case strings.HasPrefix(l.name, q):
		return 2
	}
	in := func(text string) bool {
		return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) })
	}
	switch {
	case in(l.name):
		return 3
	case in(l.name + "\n" + l.text):
		return 4
	case in(pkg):
		return 5
	}
	return -1
}

// Search puts the closest names first and, without a query, the latest updates.
func (s *Source) Search(_ context.Context, q catalogue.Query) (catalogue.Page, error) {
	text := strings.ToLower(strings.Join(strings.Fields(q.Text), " "))
	from := 0
	if q.Page != "" {
		n, err := strconv.Atoi(q.Page)
		if err != nil || n < 0 || n > appupdates.MaxPackages {
			return catalogue.Page{}, catalogue.ErrInvalid
		}
		from = n
	}
	if len(text) > catalogue.MaxQuery*4 || len([]rune(text)) > catalogue.MaxQuery {
		return catalogue.Page{}, catalogue.ErrInvalid
	}
	size := q.Size
	if size <= 0 || size > catalogue.MaxPage {
		size = catalogue.MaxPage
	}
	h, _, err := s.use()
	if err != nil {
		return catalogue.Page{}, err
	}
	type hit struct {
		i, rank int
	}
	var hits []hit
	words := strings.Fields(text)
	for i := range h.Lines {
		r := 0
		if text != "" {
			if r = rank(&h.Lines[i], text, words); r < 0 {
				continue
			}
		}
		hits = append(hits, hit{i, r})
	}
	slices.SortFunc(hits, func(a, b hit) int {
		x, y := &h.Lines[a.i], &h.Lines[b.i]
		return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(y.Updated, x.Updated), strings.Compare(x.Package, y.Package))
	})
	out := catalogue.Page{Items: []catalogue.Entry{}}
	for _, x := range hits[min(from, len(hits)):min(from+size, len(hits))] {
		l := &h.Lines[x.i]
		e := catalogue.Entry{ID: l.Package, Source: s.o.ID, Package: l.Package, Name: l.Name, Summary: l.Summary, Developer: l.By, Icon: s.picture(l.Icon), Price: &catalogue.Price{Free: true}, Warnings: l.Warnings, License: l.License, Size: l.Size}
		if e.Warnings == nil {
			e.Warnings = []string{}
		}
		out.Items = append(out.Items, e)
	}
	if from+size < len(hits) {
		out.Next = strconv.Itoa(from + size)
	}
	return out, nil
}

func (s *Source) picture(name string) catalogue.Picture {
	if name == "" {
		return catalogue.Picture{}
	}
	return catalogue.Picture{URL: s.o.Base + name}
}

func (s *Source) find(id string) (record, *header, error) {
	if id == "" || len(id) > catalogue.MaxID {
		return record{}, nil, catalogue.ErrNotFound
	}
	r, h, err := s.look(id)
	if errors.Is(err, os.ErrClosed) {
		r, h, err = s.look(id)
	}
	if errors.Is(err, os.ErrClosed) {
		err = catalogue.Unavailable(catalogue.ReasonLoading)
	}
	return r, h, err
}

func (s *Source) look(id string) (record, *header, error) {
	h, f, err := s.use()
	if err != nil {
		return record{}, nil, err
	}
	i, ok := slices.BinarySearchFunc(h.Lines, id, func(l line, id string) int { return strings.Compare(l.Package, id) })
	if !ok {
		return record{}, nil, catalogue.ErrNotFound
	}
	l := h.Lines[i]
	if l.Len <= 0 || l.Len > maxRecord || l.Off < 0 {
		return record{}, nil, catalogue.Unavailable(catalogue.ReasonBroken)
	}
	b := make([]byte, l.Len)
	if _, err := f.ReadAt(b, l.Off); errors.Is(err, os.ErrClosed) {
		return record{}, nil, err
	} else if err != nil {
		return record{}, nil, catalogue.Unavailable(catalogue.ReasonBroken)
	}
	r, err := unpack(b)
	if err != nil || r.App.Package != id {
		return record{}, nil, catalogue.Unavailable(catalogue.ReasonBroken)
	}
	return r, h, nil
}

func (s *Source) App(_ context.Context, id string) (catalogue.App, error) {
	r, h, err := s.find(id)
	if err != nil {
		return catalogue.App{}, err
	}
	a := r.App
	a.ID, a.Source, a.Price, a.Icon = id, s.o.ID, &catalogue.Price{Free: true}, s.picture(r.Icon)
	a.Screenshots = make([]catalogue.Picture, 0, len(r.Shots))
	for _, p := range r.Shots {
		a.Screenshots = append(a.Screenshots, s.picture(p))
	}
	for i := range a.AntiFeatures {
		a.AntiFeatures[i].Name = cmp.Or(h.Terms.Warnings[a.AntiFeatures[i].ID], a.AntiFeatures[i].ID)
	}
	for i, c := range a.Categories {
		a.Categories[i] = cmp.Or(h.Terms.Categories[c], c)
	}
	if s.o.Base == Main {
		a.Links.Store = "https://f-droid.org/packages/" + id + "/"
	}
	return a, nil
}

func (s *Source) Reviews(context.Context, string, string) (catalogue.ReviewPage, error) {
	return catalogue.ReviewPage{}, catalogue.ErrNoReviews
}

// choose finds a version by its code. Several builds can share one, by other signers or for other processors: the suggested
// one comes first, then one this phone can run.
func choose(vs []catalogue.Version, code int64) int {
	for _, good := range []func(catalogue.Version) bool{
		func(v catalogue.Version) bool { return v.Suggested },
		func(v catalogue.Version) bool { return v.Fits },
		func(catalogue.Version) bool { return true },
	} {
		if i := slices.IndexFunc(vs, func(v catalogue.Version) bool {
			return (code == 0 && v.Suggested || code != 0 && v.Code == code) && good(v)
		}); i >= 0 {
			return i
		}
	}
	return -1
}

func (s *Source) Open(ctx context.Context, id string, code int64) (catalogue.Download, error) {
	r, _, err := s.find(id)
	if err != nil {
		return catalogue.Download{}, err
	}
	i := choose(r.App.Versions, code)
	if i < 0 {
		return catalogue.Download{}, catalogue.ErrNotFound
	}
	v := r.App.Versions[i]
	body, err := s.o.Repo.Fetch(ctx, s.o.Base, appupdates.Version{Package: id, VersionCode: v.Code, File: r.Files[i].File, SHA256: r.Files[i].SHA256, Size: v.Size})
	if err != nil {
		return catalogue.Download{}, catalogue.Unavailable(catalogue.ReasonUnreachable)
	}
	return catalogue.Download{Package: id, Version: v, SHA256: r.Files[i].SHA256, Size: v.Size, Body: body}, nil
}
