package sources

import (
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	askEvery   = 6 * time.Hour
	fetchEvery = 24 * time.Hour
	visitWait  = 15 * time.Minute
	stateName  = "state.json"
	maxVisits  = 3

	maxWithdrawn = 5000 // versions of one source
)

// state is what the last conversations left behind. Losing it costs one more question and one more fetch.
type state struct {
	Asked           int64  `json:"asked,omitempty"`
	Fetched         int64  `json:"fetched,omitempty"`
	Branch          string `json:"branch,omitempty"`
	Refused         string `json:"refused,omitempty"`
	WithdrawnCommit string `json:"withdrawnCommit,omitempty"`
	// ListBroken says that the source has a list of withdrawn packs nobody can read.
	ListBroken bool `json:"listBroken,omitempty"`
	// Failed is the word of the last fetch, when it brought nothing. It holds until one does.
	Failed string `json:"failed,omitempty"`
}

func (s *Service) state(id string) state {
	var st state
	b, err := os.ReadFile(filepath.Join(s.folder(id), stateName))
	if err != nil || json.Unmarshal(b, &st) != nil {
		return state{}
	}
	return st
}

func (s *Service) setState(id string, st state) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.folder(id), 0o700); err != nil {
		return err
	}
	at := filepath.Join(s.folder(id), stateName)
	if err := os.WriteFile(at+".new", b, 0o600); err != nil {
		return err
	}
	return os.Rename(at+".new", at)
}

// found is what one conversation brought. It is good to read even when the conversation failed halfway.
type found struct {
	state     state
	trusted   string
	commit    string
	folder    string
	shelf     *shelf
	same      bool
	list      []packfile.Withdrawal
	withdrawn bool
}

func (f *found) drop() {
	if f.folder != "" {
		_ = os.RemoveAll(f.folder)
	}
}

// gather asks a repository and fetches what it should, into a folder of its own. It changes nothing that is in use.
func (s *Service) gather(ctx context.Context, row db.PackSource, before *shelf, st state, force bool) (*found, error) {
	f := &found{state: st, trusted: row.HostKey}
	f.state.Asked = s.o.Now().Unix()
	a, err := parseAddress(row.Address)
	if err != nil {
		return f, err
	}
	inner, cancel := context.WithTimeout(ctx, visitWait)
	defer cancel()
	err = s.talk(inner, row, a, before, force, f)
	switch {
	case err == nil || ctx.Err() != nil:
		return f, errors.Join(err, ctx.Err())
	case Reason(err) != "" || errors.Is(err, secrets.ErrUnavailable):
		return f, err
	}
	if _, disk := errors.AsType[*fs.PathError](err); disk {
		return f, err
	}
	s.o.Log.Debug("a source of packs did not answer as it should", "source", row.ID, "why", cause(err))
	return f, ErrUnavailable
}

func (s *Service) talk(ctx context.Context, row db.PackSource, a address, before *shelf, force bool, f *found) error {
	var key []byte
	if !a.web {
		v, err := s.o.Secrets.Value(ctx, row.Secret, keyReader)
		if errors.Is(err, secrets.ErrNotFound) {
			return ErrKey
		}
		if err != nil {
			return err
		}
		key = []byte(v)
	}
	host := &hostKey{trusted: row.HostKey}
	c, err := s.o.net.open(ctx, a, key, host)
	f.trusted, f.state.Refused = host.result()
	if err != nil {
		return err
	}
	defer func() { c.close() }()
	if h, ok := c.refs.References["refs/heads/"+packfile.WithdrawnRef]; ok && h.String() != f.state.WithdrawnCommit {
		if err := s.withdrawnOf(ctx, row, c, h, f); err != nil {
			return err
		}
		c.close()
		c, err = s.o.net.open(ctx, a, key, host)
		f.trusted, f.state.Refused = host.result()
		if err != nil {
			c = &session{close: func() {}}
			return err
		}
	}
	branch, head := newest(c.refs)
	if head.IsZero() {
		return ErrNoPacks
	}
	f.state.Branch, f.commit = branch, head.String()
	stored := before != nil && before.folder != ""
	if stored && f.commit == row.CommitHash {
		f.same, f.state.Failed = true, ""
		return nil
	}
	if stored && !force && s.age(f.state.Fetched) < fetchEvery {
		f.commit = ""
		return nil
	}
	last := f.state.Fetched
	f.state.Fetched = s.o.Now().Unix()
	err = s.fetch(ctx, row, a, before, c, head, f)
	f.state.Failed = Reason(err)
	if err != nil && f.state.Failed == "" {
		f.state.Failed = Reason(ErrUnavailable)
	}
	if err != nil && f.state.Failed != Reason(ErrTooBig) {
		f.state.Fetched = last
	}
	return err
}

func (s *Service) fetch(ctx context.Context, row db.PackSource, a address, before *shelf, c *session, head plumbing.Hash, f *found) error {
	var err error
	if f.folder, err = s.temporary(row.ID); err != nil {
		return err
	}
	from, err := c.ask(ctx, head)
	if err != nil {
		return err
	}
	p, done, err := s.download(ctx, from, f.folder, s.o.limits)
	if err != nil {
		return err
	}
	defer done()
	f.shelf, err = s.survey(ctx, p, head, a, row.ID == Community, before)
	return err
}

func (s *Service) temporary(id string) (string, error) {
	at := filepath.Join(s.folder(id), ids.New(s.tmp))
	return at, os.MkdirAll(at, 0o700)
}

// withdrawnOf reads the list of what a source took back. A list that cannot be read changes nothing.
func (s *Service) withdrawnOf(ctx context.Context, row db.PackSource, c *session, h plumbing.Hash, f *found) error {
	at, err := s.temporary(row.ID)
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(at) }()
	list, err := func() ([]packfile.Withdrawal, error) {
		from, err := c.ask(ctx, h)
		if err != nil {
			return nil, err
		}
		p, done, err := s.download(ctx, from, at, listLimits)
		if err != nil {
			return nil, err
		}
		defer done()
		_, top, err := p.root(h)
		if err != nil {
			return nil, err
		}
		e, ok := named(top, packfile.WithdrawnFile)
		if !ok {
			return nil, errDamaged
		}
		b, err := p.read(e.Hash, plumbing.BlobObject, maxList)
		if err != nil {
			return nil, err
		}
		list, bad := s.o.withdrawn(b)
		n := 0
		for _, w := range list {
			n += len(w.Versions)
		}
		if len(bad) > 0 || n > maxWithdrawn {
			return nil, errDamaged
		}
		return list, nil
	}()
	if err != nil {
		if away(err) {
			return err
		}
		if !f.state.ListBroken {
			s.o.Log.Warn("the list of withdrawn packs of a source cannot be read, the last one holds", "source", row.ID)
		}
		f.state.ListBroken = true
		return ctx.Err()
	}
	f.list, f.state.WithdrawnCommit, f.state.ListBroken, f.withdrawn = list, h.String(), false, true
	return nil
}

// keepList adds to what a source took back. An entry that was seen once stays: a source that shows an older list again, or none, does
// not bring a version back.
func (s *Service) keepList(ctx context.Context, id string, f *found) error {
	if !f.withdrawn {
		return nil
	}
	return s.o.Store.Tx(ctx, func(q *db.Queries) error {
		have, err := q.PackWithdrawnList(ctx, id)
		if err != nil {
			return err
		}
		for _, w := range f.list {
			for _, v := range w.Versions {
				old := slices.ContainsFunc(have, func(h db.PackWithdrawn) bool { return h.Pack == w.Pack && h.Version == int64(v) })
				if !old && len(have) >= maxWithdrawn {
					return nil
				}
				if !old {
					have = append(have, db.PackWithdrawn{Pack: w.Pack, Version: int64(v)})
				}
				if err := q.PackWithdrawnPut(ctx, db.PackWithdrawnPutParams{Source: id, Pack: w.Pack, Version: int64(v), Why: w.Why, OnDay: w.On}); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// adopt puts a fetched copy in the place of the old one. The commit in the database decides which copy counts, so a
// server that stops in between has either the old one or the new one.
func (s *Service) adopt(ctx context.Context, id string, f *found) error {
	if err := errors.Join(s.keepList(ctx, id, f), s.setState(id, f.state)); err != nil {
		return err
	}
	if err := s.trust(ctx, id, f); err != nil {
		return err
	}
	if f.shelf == nil {
		return nil
	}
	p := s.place(id)
	p.mu.Lock()
	defer p.mu.Unlock()
	at := filepath.Join(s.folder(id), f.commit)
	err := s.o.Store.Tx(ctx, func(q *db.Queries) error {
		if err := s.mark(ctx, q, id, f.shelf); err != nil {
			return err
		}
		if err := f.shelf.save(f.folder); err != nil {
			return err
		}
		if err := os.RemoveAll(at); err != nil {
			return err
		}
		if err := os.Rename(f.folder, at); err != nil {
			return err
		}
		n, err := q.PackSourceRead(ctx, db.PackSourceReadParams{CommitHash: f.commit, ReadAt: s.o.Now().Unix(), ID: id})
		if err == nil && n == 0 {
			err = ErrNotFound
		}
		return err
	})
	if err != nil {
		p.loaded = ""
		return err
	}
	f.shelf.folder = at
	p.shelf, p.loaded = f.shelf, "at "+f.commit
	s.sweep(id, f.commit)
	return nil
}

func (s *Service) trust(ctx context.Context, id string, f *found) error {
	if f.trusted == "" || f.state.Refused != "" {
		return nil
	}
	_, err := s.o.Store.Q.PackSourceHostKeySet(ctx, db.PackSourceHostKeySetParams{HostKey: f.trusted, ID: id})
	return err
}

// visit asks one source and writes down how it went. What the source did wrong is in its row, not in the error.
func (s *Service) visit(ctx context.Context, id string, force bool) error {
	p := s.place(id)
	if err := p.lock(ctx); err != nil {
		return err
	}
	held := true
	defer func() {
		if held {
			p.unlock()
		}
	}()
	row, err := s.row(ctx, id)
	if err != nil {
		return err
	}
	if row.IsOff != 0 {
		return nil
	}
	var before *shelf
	if err := s.with(ctx, row, func(sh *shelf) error { before = sh; return nil }); err != nil {
		return err
	}
	inner, stop := context.WithCancel(ctx)
	defer stop()
	p.mu.Lock()
	p.stop = stop
	p.mu.Unlock()
	f, err := s.gather(inner, row, before, s.state(id), force)
	defer f.drop()
	p.mu.Lock()
	p.stop = nil
	p.mu.Unlock()
	if inner.Err() != nil {
		// Whoever stopped it has the last word on this source.
		return ctx.Err()
	}
	keep := context.WithoutCancel(ctx)
	if err != nil {
		word := Reason(err)
		if word == "" {
			return err
		}
		if err := errors.Join(s.keepList(keep, id, f), s.setState(id, f.state), s.trust(keep, id, f)); err != nil {
			return err
		}
		_, err = s.o.Store.Q.PackSourceErrorSet(keep, db.PackSourceErrorSetParams{Error: word, ID: id})
	} else if err = s.adopt(keep, id, f); err == nil && f.shelf == nil {
		at := row.ReadAt
		if f.same {
			at = s.o.Now().Unix()
		}
		_, err = s.o.Store.Q.PackSourceRead(keep, db.PackSourceReadParams{CommitHash: row.CommitHash, ReadAt: at, ID: id})
		if err == nil && f.state.Failed != "" {
			_, err = s.o.Store.Q.PackSourceErrorSet(keep, db.PackSourceErrorSetParams{Error: f.state.Failed, ID: id})
		}
	}
	p.unlock()
	held = false
	if err == nil && (f.shelf != nil || f.withdrawn) {
		s.tell(ctx, id)
	}
	return err
}

// due says when a source is asked next. Every source has its own moment, and none waits longer than askEvery.
func (s *Service) due(id string) bool {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	early := time.Duration(h.Sum32()%45) * time.Minute
	return s.age(s.state(id).Asked) >= askEvery-early-10*time.Minute
}

func (s *Service) tick(ctx context.Context) {
	rows, err := s.rows(ctx)
	if err != nil {
		s.o.Log.Warn("the sources of packs cannot be listed", "error", err)
		return
	}
	var all sync.WaitGroup
	defer all.Wait()
	room := make(chan struct{}, maxVisits)
	for _, row := range rows {
		if row.IsOff != 0 || !s.due(row.ID) {
			continue
		}
		select {
		case room <- struct{}{}:
		case <-ctx.Done():
			return
		}
		all.Go(func() {
			defer func() { <-room }()
			if err := s.visit(ctx, row.ID, false); err != nil && ctx.Err() == nil && !errors.Is(err, ErrNotFound) {
				s.o.Log.Warn("a source of packs cannot be read", "source", row.ID, "error", err)
			}
		})
	}
}

// Run asks the sources until ctx ends. Nothing is asked before the first minutes are over.
func (s *Service) Run(ctx context.Context) {
	s.tidy(ctx)
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.tick(ctx)
		}
	}
}

// tidy removes copies of sources that are gone.
func (s *Service) tidy(ctx context.Context) {
	rows, err := s.rows(ctx)
	if err != nil {
		return
	}
	list, err := os.ReadDir(s.o.Folder)
	if err != nil {
		return
	}
	for _, e := range list {
		if !slices.ContainsFunc(rows, func(r db.PackSource) bool { return r.ID == e.Name() }) {
			_ = os.RemoveAll(filepath.Join(s.o.Folder, e.Name()))
		}
	}
}
