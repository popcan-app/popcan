package publish

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"github.com/popcan-app/popcan/internal/bookings"
	"github.com/popcan-app/popcan/internal/publicpage"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// WaitsUpdate is a later version of a page whose owner wants to see each one, WaitsRights one that wants more than was accepted.
	WaitsUpdate = "update"
	WaitsRights = "rights"
)

// Desk puts the question about a waiting version before the owner, once, and takes it back when nothing waits any more.
type Desk interface {
	Ask(ctx context.Context, page, title, waits string) (item string, err error)
	Settle(ctx context.Context, item string)
}

// allowed is what the owner accepted for a page, or what a version of it wants.
type allowed struct{ skills.Program }

func allowedOf(functions, hosts, booked string) (allowed, error) {
	p, err := program(functions, hosts, booked)
	return allowed{p}, err
}

func wants(p publicpage.Page) allowed {
	return allowed{skills.Program{Functions: p.Functions, Hosts: p.Hosts, Bookings: p.Bookings}}
}

// newFunctions are those of now that were not accepted, or may do more than the accepted one of the same name.
func (had allowed) newFunctions(now allowed) []string {
	out := []string{}
	for _, f := range now.Functions {
		i := slices.IndexFunc(had.Functions, func(h scripthost.FnSpec) bool { return h.Name == f.Name })
		if i < 0 || len(skills.PageRights(had.Functions[i], had.Hosts).Beyond(skills.PageRights(f, now.Hosts))) > 0 {
			out = append(out, f.Name)
		}
	}
	return out
}

func unasked(raw json.RawMessage) bool {
	o, err := bookings.ParseOptions(raw)
	return err != nil || o.Confirm != nil && !*o.Confirm
}

func (a allowed) unasked() []string {
	out := []string{}
	for _, name := range slices.Sorted(maps.Keys(a.Bookings)) {
		if unasked(a.Bookings[name]) {
			out = append(out, name)
		}
	}
	return out
}

// newUnasked are the bookings of now that stand without the owner's yes and did not before.
func (had allowed) newUnasked(now allowed) []string {
	was := had.unasked()
	return slices.DeleteFunc(now.unasked(), func(name string) bool { return slices.Contains(was, name) })
}

func (had allowed) covers(now allowed) bool {
	needs, hosts := more(allRights(had.Functions, had.Hosts), allRights(now.Functions, now.Hosts))
	return len(needs)+len(hosts)+len(newMutates(had.Functions, now.Functions))+len(had.newFunctions(now))+len(had.newUnasked(now)) == 0
}

// asksNew says that a version asks visitors for a password or a card number and the published one, whose packed script is
// given, did not ask for that. The scripts are compared, because the published copy keeps nothing else to tell by.
func asksNew(p publicpage.Page, published []byte) (bool, error) {
	if !p.SecretFields {
		return false, nil
	}
	script, err := unpack(published)
	if err != nil {
		return false, err
	}
	had := publicpage.SecretKinds(string(script))
	if len(had) == 0 {
		return true, nil
	}
	return slices.ContainsFunc(publicpage.SecretKinds(p.Browser), func(kind string) bool { return !slices.Contains(had, kind) }), nil
}

func coveredBy(ctx context.Context, q *db.Queries, was db.PublishedStateRow, p publicpage.Page) (bool, error) {
	had, err := allowedOf(was.Functions, was.Hosts, was.Bookings)
	if err != nil || !had.covers(wants(p)) {
		return false, err
	}
	if !p.SecretFields {
		return true, nil
	}
	script, err := q.PublishedScript(ctx, db.PublishedScriptParams{Name: p.Name, Version: was.Version})
	if err != nil {
		return false, err
	}
	fresh, err := asksNew(p, script)
	return !fresh, err
}

func waits(ask, covered bool) string {
	switch {
	case !covered:
		return WaitsRights
	case ask:
		return WaitsUpdate
	}
	return ""
}

// Follow gives visitors the later versions of published pages that want nothing new, and asks the owner once about the others.
func (s *Service) Follow(ctx context.Context) error {
	s.following.Lock()
	defer s.following.Unlock()
	rows, err := s.d.Q.ListPublishedStates(ctx)
	if err != nil {
		return ErrStorage
	}
	var failed []error
	for _, r := range rows {
		failed = append(failed, s.follow(ctx, r.Name, r.Changed == 1))
	}
	return errors.Join(failed...)
}

func (s *Service) follow(ctx context.Context, name string, changed bool) error {
	var p publicpage.Page
	var row db.PublishPageParams
	if changed {
		var err error
		if p, err = s.page(ctx, name); err != nil {
			return err
		}
		if row, err = s.published(p); err != nil {
			return err
		}
	}
	var was db.PublishedStateRow
	waiting, title := "", p.Title
	err := s.d.Store.Tx(ctx, func(q *db.Queries) error {
		var err error
		if was, err = q.PublishedState(ctx, name); err != nil || !changed {
			return err
		}
		covered, err := coveredBy(ctx, q, was, p)
		if err != nil {
			return err
		}
		if waiting = waits(was.Ask == 1, covered); waiting != "" {
			return nil
		}
		row.Ask = was.Ask
		return s.replace(ctx, q, row)
	})
	switch {
	case errors.Is(err, sql.ErrNoRows), errors.Is(err, ErrChanged):
		return nil
	case err != nil:
		return ErrStorage
	case waiting == was.Asked:
		return nil
	}
	item := ""
	if waiting != "" && s.d.Desk != nil {
		if item, err = s.d.Desk.Ask(ctx, name, title, waiting); err != nil {
			return err
		}
	}
	if s.d.Q.SetPageAsked(ctx, db.SetPageAskedParams{Asked: waiting, AskedItem: item, Name: name}) != nil {
		return ErrStorage
	}
	s.settle(ctx, was.AskedItem)
	return nil
}

func (s *Service) settle(ctx context.Context, item string) {
	if item != "" && s.d.Desk != nil {
		s.d.Desk.Settle(ctx, item)
	}
}

// Gone withdraws a page whose file is gone, with the question about it.
func (s *Service) Gone(ctx context.Context, name string) error {
	if err := s.Withdraw(ctx, name); !errors.Is(err, ErrPrivate) {
		return err
	}
	return nil
}

func (s *Service) page(ctx context.Context, name string) (publicpage.Page, error) {
	p, err := s.d.Pages.Get(ctx, name)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	if err != nil {
		return p, ErrStorage
	}
	return p, nil
}

func (s *Service) published(p publicpage.Page) (db.PublishPageParams, error) {
	functions, ferr := json.Marshal(append([]scripthost.FnSpec{}, p.Functions...))
	hosts, herr := json.Marshal(append([]string{}, p.Hosts...))
	booked, berr := json.Marshal(p.Bookings)
	packages, perr := json.Marshal(append([]string{}, p.Packages...))
	script, serr := pack(p.Browser)
	if errors.Join(ferr, herr, berr, serr, perr) != nil {
		return db.PublishPageParams{}, ErrStorage
	}
	return db.PublishPageParams{
		Name: p.Name, Version: p.Version, Title: p.Title, Description: p.Description, Script: script, Server: p.Server,
		Functions: string(functions), Hosts: string(hosts), Bookings: string(booked), PublishedAt: s.d.Now().Unix(), Packages: string(packages),
	}, nil
}

// replace gives visitors a version, as long as the workspace still holds it.
func (s *Service) replace(ctx context.Context, q *db.Queries, row db.PublishPageParams) error {
	now, err := q.GetPublicPage(ctx, row.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if now.Version != row.Version {
		return ErrChanged
	}
	return q.PublishPage(ctx, row)
}

// SetAsk turns the question before each update on or off. An update that waits only for that question goes online in the
// same step, and only when version names it; otherwise the question stays on.
func (s *Service) SetAsk(ctx context.Context, name string, ask bool, version string) error {
	s.following.Lock()
	defer s.following.Unlock()
	p, err := s.page(ctx, name)
	if err != nil {
		return err
	}
	row, err := s.published(p)
	if err != nil {
		return err
	}
	settled := ""
	err = s.d.Store.Tx(ctx, func(q *db.Queries) error {
		was, err := q.PublishedState(ctx, name)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrPrivate
		}
		if err != nil {
			return err
		}
		covered, err := coveredBy(ctx, q, was, p)
		if err != nil {
			return err
		}
		if ask || was.Version == p.Version || !covered {
			_, err = q.SetPageAsk(ctx, db.SetPageAskParams{Ask: flag(ask), Name: name})
			return err
		}
		if version == "" {
			return ErrWaiting
		}
		if version != p.Version {
			return ErrChanged
		}
		if err := s.replace(ctx, q, row); err != nil {
			return err
		}
		settled = was.AskedItem
		return q.SetPageAsked(ctx, db.SetPageAskedParams{Name: name})
	})
	if err == nil {
		s.settle(ctx, settled)
	}
	return stored(err)
}

func flag(on bool) int64 {
	if on {
		return 1
	}
	return 0
}
