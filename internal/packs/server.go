package packs

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/packs/sources"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/workspace"
)

var _ serverapps.Packs = (*Service)(nil)

func composeAt(app string) string { return packfile.ComposeAt(app) }

// Apps are the server apps of all sources, of each the version its yes was given for, else the newest that fits.
func (s *Service) Apps(ctx context.Context) []serverapps.PackApp {
	rows, err := s.List(ctx, Query{Kind: string(packfile.Server)})
	if err != nil {
		s.o.Log.Warn("the packs of server apps cannot be read", "error", err)
		return nil
	}
	listed, err := s.o.From.Packs(ctx)
	if err != nil {
		return nil
	}
	taken := map[string]bool{}
	for _, r := range rows {
		if r.State != Free {
			taken[r.Header.ID] = true
		}
	}
	// Names are given once. Where two sources have the same app, that of Community comes before others.
	slices.SortStableFunc(rows, func(a, b Row) int { return cmp.Compare(foreign(a.Source), foreign(b.Source)) })
	now := map[string]readApp{}
	var out []serverapps.PackApp
	for _, r := range rows {
		id := r.Header.ID
		if r.State == Free && (taken[id] || r.Fits != "") {
			continue
		}
		read, err := s.readApp(ctx, r, listed, now)
		if err != nil {
			s.o.Log.Debug("a pack is no server app", "pack", id, "error", err)
			continue
		}
		a := serverapps.PackApp{Pack: id, Source: r.Source, SourceName: r.SourceName, Version: read.version, App: read.app, Test: read.test, Trusted: r.Source == sources.Community, More: r.Waiting > 0 && !s.Alone(ctx, id), Beside: r.State == Free && read.code}
		for _, l := range listed {
			if l.Source == r.Source && l.Header.ID == id && l.Header.Version == read.version {
				a.SeenAt = l.SeenAt
			}
		}
		taken[id] = true
		out = append(out, a)
	}
	s.mu.Lock()
	s.apps = now
	s.mu.Unlock()
	return out
}

type readApp struct {
	version int
	app     shelf.App
	test    shelf.Test
	code    bool
}

// readApp is the app of the version packOf means. The panel and every setup ask all the time, so each is read once: its digest
// covers all of its files.
func (s *Service) readApp(ctx context.Context, r Row, listed []sources.Listed, now map[string]readApp) (readApp, error) {
	digest, pack, err := s.packOf(ctx, r, listed)
	if err != nil {
		return readApp{}, err
	}
	key := Ref(r.Source, r.Header.ID) + "@" + digest
	s.mu.Lock()
	out, ok := s.apps[key]
	s.mu.Unlock()
	if !ok {
		p, err := pack()
		if err != nil {
			return readApp{}, err
		}
		out.version, out.code = p.Version, len(code(installed(p))) > 0
		if out.app, out.test, err = shelf.FromPack(p); err != nil {
			return readApp{}, err
		}
	}
	now[key] = out
	return out, nil
}

// packOf says which bytes count for a row, and how to read them.
func (s *Service) packOf(ctx context.Context, r Row, listed []sources.Listed) (digest string, pack func() (packfile.Pack, error), err error) {
	id := r.Header.ID
	if r.State != Free {
		if j, err := s.work(ctx, id); err != nil {
			return "", nil, err
		} else if j != nil {
			return j.Digest, func() (packfile.Pack, error) { return whole(j.Header, j.Digest, j.pack), nil }, nil
		}
		if r.Waiting == 0 || r.Fits != "" {
			row, err := s.row(ctx, id)
			if err != nil || row == nil {
				return "", nil, errors.Join(ErrNotFound, err)
			}
			return row.Digest, func() (packfile.Pack, error) {
				base, err := s.base(ctx, id)
				return whole(headerOf(*row), row.Digest, base), err
			}, nil
		}
	}
	for _, l := range listed {
		if l.Source == r.Source && l.Header.ID == id {
			return l.Digest, func() (packfile.Pack, error) {
				p, err := s.o.From.Pack(ctx, r.Source, id)
				if err == nil && p.Digest != l.Digest {
					err = ErrChanged
				}
				return p, err
			}, nil
		}
	}
	return "", nil, ErrNotFound
}

func whole(h packfile.Header, digest string, files map[string]string) packfile.Pack {
	p := packfile.Pack{Header: h, Digest: digest, Files: map[string][]byte{}}
	for at, text := range files {
		p.Files[at] = []byte(text)
	}
	return p
}

// serverPart is what a server app is made of, out of the files of a workspace.
func serverPart(app string, files map[string]string) (serverapps.PackFiles, bool) {
	text, ok := files[composeAt(app)]
	out := serverapps.PackFiles{Compose: text, Own: map[string][]byte{}}
	for p, b := range files {
		if name, own := strings.CutPrefix(p, path.Join(workspace.Server, app, packfile.FilesFolder)+"/"); own {
			out.Own[name] = []byte(b)
		}
	}
	return out, ok
}

// sameServer says that an app has the server files of a pack as they are.
func sameServer(pack, have map[string]string) bool {
	for p, text := range pack {
		if now, there := have[p]; ofServer(p) && (!there || now != text) {
			return false
		}
	}
	return true
}

func (s *Service) Base(ctx context.Context, app string) (serverapps.PackFiles, bool) {
	base, err := s.base(ctx, app)
	if err != nil {
		return serverapps.PackFiles{}, false
	}
	return serverPart(app, filesOf(app, base))
}

func (s *Service) Merged(ctx context.Context, app string) (serverapps.PackFiles, bool) {
	none := serverapps.PackFiles{}
	r, err := s.row(ctx, app)
	if err != nil || r == nil {
		return none, false
	}
	if j, err := s.work(ctx, app); err != nil {
		return none, false
	} else if j != nil {
		return serverPart(app, j.land)
	}
	p, err := s.o.From.Pack(ctx, r.Source, app)
	if err != nil || p.Version <= int(r.Version) {
		return none, false
	}
	base, err := s.base(ctx, app)
	if err != nil {
		return none, false
	}
	have, err := s.mine(ctx, []string{path.Join(workspace.Server, app)})
	if err != nil {
		return none, false
	}
	server := func(files map[string]string) map[string]string {
		files = maps.Clone(files)
		maps.DeleteFunc(files, func(p, _ string) bool { return !ofServer(p) })
		return files
	}
	m := merge(sides{base: server(filesOf(app, base)), mine: have, next: server(installed(p))}, nil, nil)
	if m.open() {
		return none, false
	}
	return serverPart(app, m.files)
}

// Alone says whether the waiting version of a server app may come without a yes as far as the pack goes: it is of Community and
// changes nothing but its server part, which asks for no answer.
func (s *Service) Alone(ctx context.Context, app string) bool {
	r, err := s.row(ctx, app)
	if err != nil || r == nil || r.Source != sources.Community || r.State != string(Added) || r.Stopped != "" {
		return false
	}
	p, err := s.o.From.Pack(ctx, r.Source, app)
	if err != nil || p.Version <= int(r.Version) || p.Server == nil || p.Server.Person || p.Broken != nil {
		return false
	}
	base, err := s.base(ctx, app)
	if err != nil {
		return false
	}
	if !maps.Equal(code(filesOf(app, base)), code(installed(p))) {
		return false
	}
	have, err := s.mine(ctx, []string{path.Join(workspace.Server, app)})
	return err == nil && sameServer(filesOf(app, base), have)
}

// adopt notes a server app the owner installed on the page of the shop as the pack its file is of. A pack with code was not
// added by that.
func (s *Service) adopt(ctx context.Context, app string, version int) error {
	if version == 0 {
		return nil
	}
	have, err := s.mine(ctx, []string{path.Join(workspace.Server, app)})
	if err != nil {
		return err
	}
	if back, err := s.returned(ctx, app, version, have); back || err != nil {
		if back {
			s.withdrawn(ctx, app)
		}
		return err
	}
	listed, err := s.o.From.Packs(ctx)
	if err != nil {
		return err
	}
	slices.SortStableFunc(listed, func(a, b sources.Listed) int {
		return cmp.Compare(foreign(a.Source), foreign(b.Source))
	})
	for _, l := range listed {
		if l.Header.ID != app || l.Header.Version != version || l.Header.Server == nil || len(l.Problems) > 0 {
			continue
		}
		p, err := s.o.From.Pack(ctx, l.Source, app)
		if err != nil {
			continue
		}
		next := installed(p)
		if len(code(next)) > 0 || !sameServer(next, have) && l.Source != sources.Community {
			continue
		}
		name, err := s.called(ctx, l.Source)
		if err != nil {
			return err
		}
		head, err := json.Marshal(p.Header)
		if err != nil {
			return err
		}
		if err := s.o.Code.SetPackBase(ctx, app, texts(p.Files)); err != nil {
			return err
		}
		now := s.o.Now().Unix()
		return s.o.Store.Q.PackPut(ctx, db.PackPutParams{
			ID: app, Source: l.Source, SourceName: name, Version: int64(version), Digest: p.Digest, Header: string(head), BaseRef: app, State: string(Added), AddedAt: now, UpdatedAt: now,
		})
	}
	return nil
}

// returned takes an app back that left with this version, though its source may have moved on.
func (s *Service) returned(ctx context.Context, app string, version int, have map[string]string) (bool, error) {
	var was before
	pack, _, ok, err := s.record(ctx, app, kindGone, &was)
	if err != nil || !ok || int(was.Row.Version) != version || have[composeAt(app)] == "" {
		return false, err
	}
	if err := s.o.Code.SetPackBase(ctx, app, pack); err != nil {
		return false, err
	}
	w := was.Row
	return true, s.o.Store.Tx(ctx, func(q *db.Queries) error {
		if err := q.PackWorkForget(ctx, app); err != nil {
			return err
		}
		return q.PackPut(ctx, db.PackPutParams{
			ID: app, Source: w.Source, SourceName: w.SourceName, Version: w.Version, Digest: w.Digest, CommitHash: w.CommitHash, Header: w.Header, BaseRef: w.BaseRef,
			State: string(Added), RunAnyway: w.RunAnyway, AddedAt: w.AddedAt, UpdatedAt: s.o.Now().Unix(),
		})
	})
}

func foreign(source string) int {
	if source == sources.Community {
		return 0
	}
	return 1
}

// lower notes that the app went back by itself, or that it is gone or has a file of its own when version is 0. A pack with
// code stays then: only its server part is not here.
func (s *Service) lower(ctx context.Context, r *db.Pack, version int) error {
	if version == 0 {
		base, err := s.base(ctx, r.ID)
		if err != nil {
			return err
		}
		if len(code(filesOf(r.ID, base))) > 0 {
			return s.left(ctx, r, base)
		}
		if len(base) > 0 {
			if err := keep(ctx, s.o.Store.Q, r.ID, kindGone, before{Row: *r}, base, nil); err != nil {
				return err
			}
		}
		if err := s.o.Code.SetPackBase(ctx, r.ID, nil); err != nil {
			return err
		}
		return s.o.Store.Tx(ctx, func(q *db.Queries) error {
			for _, kind := range []string{kindWork, kindBefore, kindJoin} {
				if err := q.PackWorkDelete(ctx, db.PackWorkDeleteParams{Pack: r.ID, Kind: kind}); err != nil {
					return err
				}
			}
			_, err := q.PackDelete(ctx, r.ID)
			return err
		})
	}
	b, err := s.earlier(ctx, r.ID)
	if err != nil {
		return err
	}
	if b == nil || int(b.Row.Version) != version {
		return ErrChanged
	}
	if err := s.o.Code.SetPackBase(ctx, r.ID, b.pack); err != nil {
		return err
	}
	w := b.Row
	return s.o.Store.Tx(ctx, func(q *db.Queries) error {
		if err := q.PackWorkDelete(ctx, db.PackWorkDeleteParams{Pack: r.ID, Kind: kindBefore}); err != nil {
			return err
		}
		return q.PackPut(ctx, db.PackPutParams{
			ID: r.ID, Source: w.Source, SourceName: w.SourceName, Version: w.Version, Digest: w.Digest, CommitHash: w.CommitHash, Header: w.Header, BaseRef: w.BaseRef,
			State: string(Added), AddedAt: r.AddedAt, UpdatedAt: s.o.Now().Unix(),
		})
	})
}

// left keeps what a server app was of when it left a pack whose code stays, until it is back.
func (s *Service) left(ctx context.Context, r *db.Pack, base map[string]string) error {
	if _, _, ok, err := s.record(ctx, r.ID, kindGone, &before{}); ok || err != nil {
		return err
	}
	return keep(ctx, s.o.Store.Q, r.ID, kindGone, before{Row: *r}, base, nil)
}

// Updated notes the version a job of the app went to. One that a yes began is noted with the rest of that yes.
func (s *Service) Updated(ctx context.Context, app string, version int) error {
	r, err := s.row(ctx, app)
	if err != nil {
		return err
	}
	if r == nil {
		return s.adopt(ctx, app, version)
	}
	if j, err := s.work(ctx, app); err != nil || j != nil {
		return err
	}
	if int(r.Version) == version {
		return s.o.Store.Q.PackWorkDelete(ctx, db.PackWorkDeleteParams{Pack: app, Kind: kindGone})
	}
	if version > 0 && version < int(r.Version) {
		// Its code was updated while it was away. The changed code counts as the owner's until the app is updated too.
		have, err := s.mine(ctx, []string{path.Join(workspace.Server, app)})
		if err != nil {
			return err
		}
		if back, err := s.returned(ctx, app, version, have); back || err != nil {
			if back {
				s.withdrawn(ctx, app)
			}
			return err
		}
	}
	if version < int(r.Version) {
		return s.lower(ctx, r, version)
	}
	p, err := s.o.From.Pack(ctx, r.Source, app)
	if err != nil {
		return err
	}
	if p.Version != version {
		return ErrChanged
	}
	base, err := s.base(ctx, app)
	if err != nil {
		return err
	}
	b, err := s.earlier(ctx, app)
	if err != nil {
		return err
	}
	// The files of the app are the new ones already, those before are the installed ones.
	was, err := s.mine(ctx, folders(code(filesOf(r.ID, base))))
	if err != nil {
		return err
	}
	for at, text := range filesOf(r.ID, base) {
		if ofServer(at) {
			was[at] = text
		}
	}
	if b == nil || b.Row.Version != r.Version || b.Row.Digest != r.Digest {
		now, err := s.mine(ctx, folders(filesOf(r.ID, base), installed(p)))
		if err != nil {
			return err
		}
		if err := s.keepAs(ctx, r, base, was, sums(now)); err != nil {
			return err
		}
	}
	if err := s.o.Code.SetPackBase(ctx, app, texts(p.Files)); err != nil {
		return err
	}
	head, err := json.Marshal(p.Header)
	if err != nil {
		return err
	}
	return s.o.Store.Q.PackPut(ctx, db.PackPutParams{
		ID: app, Source: r.Source, SourceName: r.SourceName, Version: int64(version), Digest: p.Digest, CommitHash: r.CommitHash, Header: string(head), BaseRef: r.BaseRef,
		State: string(Added), AddedAt: r.AddedAt, UpdatedAt: s.o.Now().Unix(),
	})
}
