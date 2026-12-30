package sources

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

const keyReader = "Popcan packs"

// place is what a running server holds of one source. look is taken by whoever changes the source or reads it anew,
// mu by whoever touches the copy.
type place struct {
	look chan struct{}

	mu     sync.RWMutex
	loaded string
	shelf  *shelf
	stop   context.CancelFunc
}

func (s *Service) place(id string) *place {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.places[id]
	if !ok {
		p = &place{look: make(chan struct{}, 1)}
		s.places[id] = p
	}
	return p
}

func (p *place) lock(ctx context.Context) error {
	select {
	case p.look <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *place) unlock() { <-p.look }

func (s *Service) folder(id string) string { return filepath.Join(s.o.Folder, id) }

func (s *Service) row(ctx context.Context, id string) (db.PackSource, error) {
	row, err := s.o.Store.Q.PackSourceGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		if id == Community {
			if err := s.community(ctx); err != nil {
				return row, err
			}
			return s.o.Store.Q.PackSourceGet(ctx, id)
		}
		return row, ErrNotFound
	}
	return row, err
}

func (s *Service) rows(ctx context.Context) ([]db.PackSource, error) {
	if _, err := s.row(ctx, Community); err != nil {
		return nil, err
	}
	return s.o.Store.Q.PackSourceList(ctx)
}

func (s *Service) community(ctx context.Context) error {
	return s.o.Store.Tx(ctx, func(q *db.Queries) error {
		if _, err := q.PackSourceGet(ctx, Community); !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		return q.PackSourceCreate(ctx, db.PackSourceCreateParams{
			ID: Community, Name: packfile.CommunityName, Address: s.o.community, Access: string(Public), CreatedAt: s.o.Now().Unix(),
		})
	})
}

func (s *Service) view(ctx context.Context, row db.PackSource) (Source, error) {
	out := Source{
		ID: row.ID, Name: row.Name, Address: row.Address, Access: Access(row.Access), PublicKey: row.PublicKey,
		Community: row.ID == Community, Off: row.IsOff != 0, Commit: row.CommitHash, ReadAt: row.ReadAt, Error: row.Error,
	}
	st := s.state(row.ID)
	out.ListBroken = st.ListBroken
	if out.Community && row.CommitHash == "" && (row.Error == Reason(ErrMissing) || row.Error == Reason(ErrDenied)) {
		// Before the repository exists the copy inside is all there is, and nobody can do anything about it.
		out.Error = ""
	}
	err := s.with(ctx, row, func(sh *shelf) error {
		if sh != nil {
			out.Packs = sh.packs()
		}
		return nil
	})
	return out, err
}

func (s *Service) List(ctx context.Context) ([]Source, error) {
	rows, err := s.rows(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Source, 0, len(rows))
	for _, row := range rows {
		v, err := s.view(ctx, row)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// with runs f while the copy of a source stays as it is; nil means that there is none.
func (s *Service) with(ctx context.Context, row db.PackSource, f func(sh *shelf) error) error {
	p := s.place(row.ID)
	want := "at " + row.CommitHash
	p.mu.RLock()
	if p.loaded == want {
		defer p.mu.RUnlock()
		return f(p.shelf)
	}
	p.mu.RUnlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.loaded == "" || p.loaded != want {
		// The row may be older than a copy that was put in place since.
		now, err := s.o.Store.Q.PackSourceGet(ctx, row.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if p.loaded != "at "+now.CommitHash {
			sh, err := s.load(ctx, now)
			if err != nil {
				return err
			}
			p.shelf, p.loaded = sh, "at "+now.CommitHash
		}
	}
	return f(p.shelf)
}

// load takes the copy the database names. Everything else in the folder was left by a server that stopped halfway.
func (s *Service) load(ctx context.Context, row db.PackSource) (*shelf, error) {
	s.sweep(row.ID, row.CommitHash)
	if row.CommitHash != "" {
		at := filepath.Join(s.folder(row.ID), row.CommitHash)
		sh, err := loadShelf(at)
		if err == nil && sh.Reader != s.o.Version {
			sh, err = s.again(ctx, row, at)
		}
		if err == nil {
			return sh, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !errors.Is(err, fs.ErrNotExist) {
			s.o.Log.Warn("a copy of a source of packs cannot be read and will be fetched again", "source", row.ID, "error", err)
		}
	}
	if row.ID != Community {
		return nil, nil
	}
	return s.inside(ctx)
}

func (s *Service) again(ctx context.Context, row db.PackSource, at string) (*shelf, error) {
	a, err := parseAddress(row.Address)
	if err != nil {
		return nil, err
	}
	select {
	case s.room <- struct{}{}:
		defer func() { <-s.room }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	p, done, err := openPile(at, s.o.limits)
	if err != nil {
		return nil, err
	}
	defer done()
	sh, err := s.survey(ctx, p, plumbing.NewHash(row.CommitHash), a, row.ID == Community, nil)
	if err != nil {
		return nil, err
	}
	if err := s.mark(ctx, s.o.Store.Q, row.ID, sh); err != nil {
		return nil, err
	}
	sh.folder = at
	return sh, sh.save(at)
}

// inside is what the binary brought.
func (s *Service) inside(ctx context.Context) (*shelf, error) {
	list, err := fs.ReadDir(s.o.first, packfile.Folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	sh := &shelf{Reader: s.o.Version}
	for _, d := range list {
		if !d.IsDir() {
			continue
		}
		files, err := s.insideFiles(d.Name())
		if err != nil {
			return nil, err
		}
		e := entry{}
		e.Header, e.Digest, e.Problems = s.header(d.Name(), files, true)
		e.Header.ID = d.Name()
		sh.Entries = append(sh.Entries, e)
	}
	return sh, s.mark(ctx, s.o.Store.Q, Community, sh)
}

func (s *Service) insideFiles(id string) (map[string][]byte, error) {
	root := path.Join(packfile.Folder, id)
	out := map[string][]byte{}
	err := fs.WalkDir(s.o.first, root, func(at string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(s.o.first, at)
		out[strings.TrimPrefix(at, root+"/")] = b
		return err
	})
	return out, err
}

func (s *Service) sweep(id, commit string) {
	list, err := os.ReadDir(s.folder(id))
	if err != nil {
		return
	}
	for _, e := range list {
		if e.IsDir() && e.Name() != commit && !strings.HasPrefix(e.Name(), s.tmp) {
			_ = os.RemoveAll(filepath.Join(s.folder(id), e.Name()))
		}
	}
}

// mark holds every version against what was seen of it before: a number never comes back with other bytes, and a source
// never goes back to a lower one.
func (s *Service) mark(ctx context.Context, q *db.Queries, source string, sh *shelf) error {
	now := s.o.Now().Unix()
	for i := range sh.Entries {
		e := &sh.Entries[i]
		e.Late, e.SeenAt = nil, 0
		if len(e.Problems) > 0 {
			continue
		}
		last, err := q.PackSeenNewest(ctx, db.PackSeenNewestParams{Source: source, Pack: e.Header.ID})
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		v := int64(e.Header.Version)
		switch {
		case err != nil || v > last.Version:
			e.SeenAt = now
			if err := q.PackSeen(ctx, db.PackSeenParams{Source: source, Pack: e.Header.ID, Version: v, Digest: e.Digest, SeenAt: now}); err != nil {
				return err
			}
		case v < last.Version:
			e.Late = refuse(packfile.File, "lower-version", "This source had a newer version before.")
		case e.Digest != last.Digest:
			e.Late = refuse(packfile.File, "same-version", "The files changed without a new version. Raise version by one.")
		default:
			e.SeenAt = last.SeenAt
		}
	}
	return nil
}

func (s *Service) Packs(ctx context.Context) ([]Listed, error) {
	rows, err := s.rows(ctx)
	if err != nil {
		return nil, err
	}
	out := []Listed{}
	for _, row := range rows {
		if row.IsOff != 0 {
			continue
		}
		err := s.with(ctx, row, func(sh *shelf) error {
			if sh == nil {
				return nil
			}
			for _, e := range sh.Entries {
				out = append(out, Listed{
					Source: row.ID, Header: e.Header, Digest: e.Digest, SeenAt: e.SeenAt,
					Problems: append(append([]packfile.Problem(nil), e.Problems...), e.Late...),
				})
			}
			return nil
		})
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}
	return out, nil
}

func (s *Service) Pack(ctx context.Context, source, id string) (packfile.Pack, error) {
	row, err := s.row(ctx, source)
	if err != nil {
		return packfile.Pack{}, err
	}
	if row.IsOff != 0 {
		return packfile.Pack{}, ErrNotFound
	}
	var out packfile.Pack
	err = s.with(ctx, row, func(sh *shelf) error {
		e, ok := sh.find(id)
		if !ok {
			return ErrNotFound
		}
		if !e.usable() {
			return ErrRefused
		}
		var files map[string][]byte
		if sh.folder == "" {
			files, err = s.insideFiles(id)
		} else {
			files, err = s.stored(sh, e)
		}
		if err != nil {
			return err
		}
		pack, bad := s.o.read(id, files, source == Community)
		if len(bad) > 0 || pack.Digest != e.Digest {
			return errDamaged
		}
		out = pack
		return nil
	})
	if errors.Is(err, errDamaged) || errors.Is(err, fs.ErrNotExist) {
		s.forget(source)
		return packfile.Pack{}, ErrUnavailable
	}
	return out, err
}

func (s *Service) stored(sh *shelf, e entry) (map[string][]byte, error) {
	p, done, err := openPile(sh.folder, s.o.limits)
	if err != nil {
		return nil, err
	}
	defer done()
	t, err := p.tree(plumbing.NewHash(e.Tree))
	if err != nil {
		return nil, errDamaged
	}
	if sh.Root {
		t = parts(t)
	}
	files, bad, err := p.files(t)
	if err == nil && len(bad) > 0 {
		err = errDamaged
	}
	return files, err
}

// forget gives up a copy that was damaged on the disk; the next look fetches it again.
func (s *Service) forget(id string) {
	p := s.place(id)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.shelf != nil && p.shelf.folder != "" {
		_ = os.RemoveAll(p.shelf.folder)
		p.loaded, p.shelf = "", nil
	}
}

func (s *Service) Withdrawn(ctx context.Context, source string) ([]packfile.Withdrawal, error) {
	if _, err := s.row(ctx, source); err != nil {
		return nil, err
	}
	rows, err := s.o.Store.Q.PackWithdrawnList(ctx, source)
	if err != nil {
		return nil, err
	}
	out := []packfile.Withdrawal{}
	for _, r := range rows {
		n := len(out) - 1
		if n < 0 || out[n].Pack != r.Pack || out[n].Why != r.Why || out[n].On != r.OnDay {
			out, n = append(out, packfile.Withdrawal{Pack: r.Pack, Why: r.Why, On: r.OnDay}), n+1
		}
		out[n].Versions = append(out[n].Versions, int(r.Version))
	}
	return out, nil
}

func (s *Service) Add(ctx context.Context, in Add) (Source, error) {
	name, err := cleanName(in.Name)
	if err != nil {
		return Source{}, err
	}
	a, err := parseAddress(in.Address)
	if err != nil {
		return Source{}, err
	}
	switch in.Access {
	case Key:
		if a, err = a.overSSH(); err != nil {
			return Source{}, err
		}
	case Public:
		if !a.web {
			return Source{}, ErrInvalid
		}
	default:
		return Source{}, ErrInvalid
	}
	if err := s.free(ctx, name, a); err != nil {
		return Source{}, err
	}
	row := db.PackSource{ID: ids.New("ps_"), Name: name, Address: a.text, Access: string(in.Access)}
	if in.Access == Key {
		return s.addWithKey(ctx, row, a)
	}
	defer func() {
		if row.CommitHash == "" {
			_ = os.RemoveAll(s.folder(row.ID))
		}
	}()
	pl := s.place(row.ID)
	if err := pl.lock(ctx); err != nil {
		return Source{}, err
	}
	got, err := s.gather(ctx, row, nil, state{}, true)
	defer got.drop()
	if err != nil {
		pl.unlock()
		s.drop(row.ID)
		if errors.Is(err, ErrMissing) || errors.Is(err, ErrDenied) {
			// Whoever typed the address of something else than a repository may go on with it.
			return Source{}, errors.Join(ErrNoPacks, err)
		}
		return Source{}, err
	}
	keep := context.WithoutCancel(ctx)
	err = s.create(keep, row, a)
	if err == nil {
		err = s.adopt(keep, row.ID, got)
	}
	if err == nil {
		row, err = s.row(keep, row.ID)
	}
	pl.unlock()
	if err != nil {
		return Source{}, err
	}
	s.tell(ctx, row.ID)
	return s.view(ctx, row)
}

func (s *Service) addWithKey(ctx context.Context, row db.PackSource, a address) (Source, error) {
	ctx = context.WithoutCancel(ctx)
	var err error
	if row.Secret, row.PublicKey, err = s.sealKey(ctx, "Packs · "+row.Name, "Used by Popcan to read packs"); err != nil {
		return Source{}, err
	}
	if err := s.create(ctx, row, a); err != nil {
		_ = s.o.Secrets.Delete(ctx, row.Secret)
		return Source{}, err
	}
	if row, err = s.row(ctx, row.ID); err != nil {
		return Source{}, err
	}
	return s.view(ctx, row)
}

func (s *Service) free(ctx context.Context, name string, a address) error {
	rows, err := s.rows(ctx)
	if err != nil {
		return err
	}
	if len(rows) >= MaxSources {
		return ErrLimit
	}
	for _, r := range rows {
		b, err := parseAddress(r.Address)
		if err == nil && a.same(b) || fold(r.Name) == fold(name) {
			return ErrInvalid
		}
	}
	return nil
}

func (s *Service) create(ctx context.Context, row db.PackSource, a address) error {
	s.adding.Lock()
	defer s.adding.Unlock()
	if err := s.free(ctx, row.Name, a); err != nil {
		return err
	}
	return s.o.Store.Q.PackSourceCreate(ctx, db.PackSourceCreateParams{
		ID: row.ID, Name: row.Name, Address: row.Address, Access: row.Access, Secret: row.Secret, PublicKey: row.PublicKey, CreatedAt: s.o.Now().Unix(),
	})
}

func (s *Service) sealKey(ctx context.Context, name, note string) (id, public string, err error) {
	private, public, err := skills.GenerateDeployKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	id, err = s.o.Secrets.Put(ctx, "", secrets.Secret{Kind: secrets.KindKey, Name: name, Value: private, Note: note, Private: true})
	return id, strings.TrimSuffix(public, "skills") + "packs", err
}

func (s *Service) SetOff(ctx context.Context, id string, off bool) error {
	if _, err := s.row(ctx, id); err != nil {
		return err
	}
	v := int64(0)
	if off {
		v = 1
		s.halt(id)
	}
	_, err := s.o.Store.Q.PackSourceOffSet(ctx, db.PackSourceOffSetParams{IsOff: v, ID: id})
	return err
}

// AcceptHost trusts the key that was refused. When it is not known any more, the next one is trusted, as at the first look.
func (s *Service) AcceptHost(ctx context.Context, id string) error {
	p := s.place(id)
	if err := p.lock(ctx); err != nil {
		return err
	}
	defer p.unlock()
	row, err := s.row(ctx, id)
	if err != nil {
		return err
	}
	if row.Error != Reason(ErrHostKey) {
		return nil
	}
	st := s.state(id)
	if _, err := s.o.Store.Q.PackSourceHostKeySet(ctx, db.PackSourceHostKeySetParams{HostKey: st.Refused, ID: id}); err != nil {
		return err
	}
	st.Refused, st.Asked = "", 0
	if err := s.setState(id, st); err != nil {
		return err
	}
	_, err = s.o.Store.Q.PackSourceErrorSet(ctx, db.PackSourceErrorSetParams{ID: id})
	return err
}

func (s *Service) halt(id string) {
	p := s.place(id)
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.stop != nil {
		p.stop()
	}
}

func (s *Service) Delete(ctx context.Context, id string) error {
	if id == Community {
		return ErrInvalid
	}
	row, err := s.row(ctx, id)
	if err != nil {
		return err
	}
	s.halt(id)
	p := s.place(id)
	if err := p.lock(ctx); err != nil {
		return err
	}
	defer p.unlock()
	ctx = context.WithoutCancel(ctx)
	keys := []string{row.Secret}
	err = s.o.Store.Tx(ctx, func(q *db.Queries) error {
		if f, err := q.PackForkGet(ctx, id); err == nil {
			keys = append(keys, f.Secret)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := q.PackForkDelete(ctx, id); err != nil {
			return err
		}
		if err := errors.Join(q.PackSeenForget(ctx, id), q.PackWithdrawnForget(ctx, id)); err != nil {
			return err
		}
		_, err := q.PackSourceDelete(ctx, id)
		return err
	})
	if err != nil {
		return err
	}
	for _, k := range keys {
		if k == "" {
			continue
		}
		if err := s.o.Secrets.Delete(ctx, k); err != nil && !errors.Is(err, secrets.ErrNotFound) {
			s.o.Log.Warn("the key of a source of packs stays in the Stash", "source", id, "error", err)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.shelf, p.loaded = nil, ""
	s.drop(id)
	return os.RemoveAll(s.folder(id))
}

func (s *Service) drop(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.places, id)
}

func (s *Service) Look(ctx context.Context, id string) (Source, error) {
	row, err := s.row(ctx, id)
	if err != nil {
		return Source{}, err
	}
	if row.IsOff == 0 {
		if err := s.visit(ctx, id, true); err != nil {
			return Source{}, err
		}
		if row, err = s.row(ctx, id); err != nil {
			return Source{}, err
		}
	}
	return s.view(ctx, row)
}

// age is how long ago a moment was; one in the future, after the clock was set back, is long ago.
func (s *Service) age(at int64) time.Duration {
	d := s.o.Now().Sub(time.Unix(at, 0))
	if at == 0 || d < 0 {
		return 1000 * time.Hour
	}
	return d
}
