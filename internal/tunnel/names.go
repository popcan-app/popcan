package tunnel

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/tunnel/fence"
)

const (
	appsOrigin = "server.appsOrigin"
	namesEvery = 10 * time.Second
	againFirst = time.Minute
	againMost  = 30 * time.Minute
)

// AppName is the name of one app at Cloudflare.
type AppName struct {
	Host string
	App  string
	// Made says that its record is there.
	Made bool
	// Taken says that the owner has a record of that name for something else. Popcan leaves it alone.
	Taken bool
}

type AppNames struct {
	// On says that apps have their names through the tunnel.
	On   bool
	Zone string
	// Leaving says that names are still being taken back.
	Leaving bool
	// Problem is the code of what keeps Popcan from making or taking back a name.
	Problem string
	Names   []AppName
}

// AppNames answers without asking Cloudflare.
func (s *Service) AppNames(ctx context.Context) (AppNames, error) {
	t, on, err := s.row(ctx)
	if err != nil || !on || t.Ready == 0 {
		return AppNames{}, err
	}
	out := AppNames{Zone: t.ZoneName, On: s.appsHere(ctx, t)}
	out.Leaving = t.Apps == 1 && !out.On
	rows, err := s.d.Q.TunnelNames(ctx)
	if err != nil {
		return AppNames{}, err
	}
	for _, r := range rows {
		out.Names = append(out.Names, AppName{Host: r.Host, App: r.App, Made: r.Record != "", Taken: r.Taken == 1})
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.Apps == 1 {
		out.Problem = s.names.problem
	}
	return out, nil
}

// NameTaken says that a name is the tunnel's own for the panel or pages, or that the owner uses it for something else.
func (s *Service) NameTaken(ctx context.Context, host string) bool {
	if t, on, err := s.row(ctx); err == nil && on && host != "" && (host == t.Panel || host == t.Pages) {
		return true
	}
	n, err := s.d.Q.TunnelNameGet(ctx, host)
	return err == nil && n.Taken == 1 && s.carriesApps(ctx)
}

// NameLeads says whether a name of an app leads here as far as the tunnel is concerned. It says yes to every name while apps
// do not get theirs from the tunnel.
func (s *Service) NameLeads(ctx context.Context, host string) bool {
	n, err := s.d.Q.TunnelNameGet(ctx, host)
	return err == nil && n.Record != "" || !s.carriesApps(ctx)
}

func (s *Service) carriesApps(ctx context.Context) bool {
	t, on, err := s.row(ctx)
	return err != nil || on && t.Ready == 1 && s.appsHere(ctx, t)
}

func (s *Service) appsHere(ctx context.Context, t db.Tunnel) bool {
	return t.Apps == 1 && s.d.Settings.Get(ctx, appsOrigin) == "https://"+t.ZoneName
}

func routes(ctx context.Context, cf client, t db.Tunnel, apps bool) error {
	to := [][2]string{{t.Panel, fence.PanelURL}}
	if t.Pages != "" {
		to = append(to, [2]string{t.Pages, fence.PagesURL})
	}
	if apps {
		to = append(to, [2]string{"*." + t.ZoneName, fence.AppsURL})
	}
	return cf.route(ctx, t.Account, t.Tunnel, to)
}

func (s *Service) kept(ctx context.Context, t db.Tunnel) (client, error) {
	token, err := s.d.Secrets.Value(ctx, t.TokenSecret, reader)
	if err != nil {
		return client{}, ErrToken
	}
	return s.client(token)
}

// OpenApps gives apps names below the tunnel's domain, or takes them back. The names themselves are made by RunNames.
func (s *Service) OpenApps(ctx context.Context, open bool) error {
	free, err := s.hold()
	if err != nil {
		return err
	}
	defer free()
	t, on, err := s.row(ctx)
	if err != nil {
		return err
	}
	if !on || t.Ready == 0 {
		return ErrNone
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), workWait)
	defer cancel()
	here := s.appsHere(ctx, t)
	if open == here {
		return nil
	}
	if !open {
		s.backApps(ctx, t)
		s.lookSoon()
		return nil
	}
	cf, err := s.kept(ctx, t)
	if err != nil {
		return err
	}
	if err := routes(ctx, cf, t, true); err != nil {
		return err
	}
	if t.Apps == 0 {
		t.OldAppsOrigin = s.d.Settings.Get(ctx, appsOrigin)
	}
	if err := s.d.Q.TunnelApps(ctx, db.TunnelAppsParams{Apps: 1, OldAppsOrigin: t.OldAppsOrigin}); err != nil {
		return err
	}
	if err := s.d.Settings.Set(ctx, appsOrigin, "https://"+t.ZoneName); err != nil {
		return ErrSettings
	}
	s.lookSoon()
	return nil
}

// backApps gives apps the address from before the tunnel, where it is still the tunnel's.
func (s *Service) backApps(ctx context.Context, t db.Tunnel) {
	if !s.appsHere(ctx, t) {
		return
	}
	old := t.OldAppsOrigin
	if old == "https://"+t.ZoneName {
		old = ""
	}
	s.back(ctx, appsOrigin, old)
	if s.appsHere(ctx, t) {
		s.back(ctx, appsOrigin, "")
	}
}

// LookAgain has RunNames ask Cloudflare about every name anew. Those that work go on meanwhile. With a token it first
// puts that one in place of the kept one.
func (s *Service) LookAgain(ctx context.Context, token string) error {
	free, err := s.hold()
	if err != nil {
		return err
	}
	defer free()
	t, on, err := s.row(ctx)
	if err != nil {
		return err
	}
	if !on || t.Ready == 0 || t.Apps == 0 {
		return ErrNone
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), workWait)
	defer cancel()
	if token != "" {
		cf, err := s.client(token)
		if err != nil {
			return err
		}
		if err := s.newToken(ctx, cf, t); err != nil {
			return err
		}
	}
	s.set(func() { s.names.again = true })
	s.lookSoon()
	return nil
}

// lookAtNames compares every stored name with Cloudflare. A name loses its record here only when it is gone there.
func (s *Service) lookAtNames(ctx context.Context, t db.Tunnel) error {
	cf, err := s.kept(ctx, t)
	if err != nil {
		return err
	}
	if err := routes(ctx, cf, t, true); err != nil {
		return err
	}
	rows, err := s.d.Q.TunnelNames(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		there, err := cf.records(ctx, t.Zone, r.Host)
		if err != nil {
			return named(err)
		}
		mine := ""
		if i := slices.IndexFunc(there, func(e record) bool { return ours(e, t, r.Record) }); i >= 0 {
			mine = there[i].ID
		}
		switch {
		case r.Taken == 0:
			err = s.d.Q.TunnelNamePut(ctx, db.TunnelNamePutParams{Host: r.Host, App: r.App, Record: mine})
		case len(there) == 0 || mine != "":
			err = s.d.Q.TunnelNameDrop(ctx, r.Host)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) newToken(ctx context.Context, cf client, t db.Tunnel) error {
	if err := cf.reaches(ctx, t.Account); err != nil {
		return err
	}
	if _, err := cf.records(ctx, t.Zone, t.Panel); err != nil {
		return named(err)
	}
	id, err := s.d.Secrets.Put(ctx, "", secrets.Secret{Kind: secrets.KindKey, Name: secretName, Username: t.ZoneName, Value: cf.token, Private: true})
	if err != nil {
		return err
	}
	if err := s.d.Q.TunnelToken(ctx, id); err != nil {
		return errors.Join(err, s.d.Secrets.Delete(ctx, id))
	}
	if err := s.d.Secrets.Delete(ctx, t.TokenSecret); err != nil {
		s.d.Log.Warn("tunnel: the token from before is still in the Stash", "err", err)
	}
	return nil
}

func (s *Service) lookSoon() {
	s.set(func() { s.names.problem, s.names.wait, s.names.after = "", 0, time.Time{} })
	select {
	case s.names.kick <- struct{}{}:
	default:
	}
}

// RunNames keeps the records at Cloudflare as the apps are, and leaves them alone while the part is off: one for every app with a page, made after the app ran for the
// first time and gone with it.
func (s *Service) RunNames(ctx context.Context) {
	tick := time.NewTicker(namesEvery)
	defer tick.Stop()
	for {
		s.keepNames(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-s.names.kick:
		}
	}
}

func (s *Service) keepNames(ctx context.Context) {
	s.mu.Lock()
	early := s.d.Now().Before(s.names.after)
	s.mu.Unlock()
	if early || s.d.AppsOn != nil && !s.d.AppsOn(ctx) || !s.work.TryLock() {
		return
	}
	defer s.work.Unlock()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.set(func() { s.names.stop = cancel })
	err := s.tidyNames(ctx)
	s.set(func() {
		s.names.stop = nil
		switch {
		case ctx.Err() != nil:
		case err == nil:
			s.names.problem, s.names.wait = "", 0
		default:
			s.names.problem = codeOf(err)
			s.names.wait = min(max(againFirst, 2*s.names.wait), againMost)
			s.names.after = s.d.Now().Add(s.names.wait)
		}
	})
	if err != nil && ctx.Err() == nil {
		s.d.Log.Warn("tunnel: the names of apps are not as they should be", "problem", codeOf(err))
	}
}

func (s *Service) tidyNames(ctx context.Context) error {
	t, on, err := s.row(ctx)
	if err != nil || !on || t.Ready == 0 || t.Apps == 0 {
		return err
	}
	here := s.appsHere(ctx, t)
	s.mu.Lock()
	again := s.names.again
	s.mu.Unlock()
	if again && here {
		if err := s.lookAtNames(ctx, t); err != nil {
			return err
		}
	}
	s.set(func() { s.names.again = false })
	want := map[string]string{}
	if here && s.d.Names != nil {
		labels, err := s.d.Names(ctx)
		if err != nil {
			return err
		}
		for l, app := range labels {
			want[l+"."+t.ZoneName] = app
		}
	}
	rows, err := s.d.Q.TunnelNames(ctx)
	if err != nil {
		return err
	}
	rows = slices.DeleteFunc(rows, func(r db.TunnelName) bool {
		app, wanted := want[r.Host]
		done := wanted && r.App == app && r.Record != "" || r.Taken == 1 && here
		if done {
			delete(want, r.Host)
		}
		return done
	})
	if len(rows) == 0 && len(want) == 0 && here {
		return nil
	}
	cf, err := s.kept(ctx, t)
	if err != nil {
		return err
	}
	var refused error
	for host, app := range want {
		if err := s.nameApp(ctx, cf, t, host, app); errors.Is(err, ErrCloudflare) {
			refused = err
		} else if err != nil {
			return err
		}
	}
	for _, r := range rows {
		if _, wanted := want[r.Host]; wanted {
			continue
		}
		if r.Taken == 0 {
			if err := cf.dropOurs(ctx, t, r.Host, r.Record); err != nil {
				return err
			}
		}
		if err := s.d.Q.TunnelNameDrop(ctx, r.Host); err != nil {
			return err
		}
	}
	if here {
		return refused
	}
	if err := routes(ctx, cf, t, false); err != nil {
		return err
	}
	return s.d.Q.TunnelApps(ctx, db.TunnelAppsParams{})
}

// nameApp makes a record, or takes the one this tunnel already has under that name.
func (s *Service) nameApp(ctx context.Context, cf client, t db.Tunnel, host, app string) error {
	there, err := cf.records(ctx, t.Zone, host)
	if err != nil {
		return named(err)
	}
	row := db.TunnelNamePutParams{Host: host, App: app}
	for _, r := range there {
		if ours(r, t, "") {
			row.Record = r.ID
		}
	}
	if len(there) > 0 {
		if row.Record == "" {
			row.Taken = 1
		}
		return s.d.Q.TunnelNamePut(ctx, row)
	}
	if err := s.d.Q.TunnelNamePut(ctx, row); err != nil {
		return err
	}
	if row.Record, err = cf.addRecord(ctx, t.Zone, host, t.Tunnel, t.Name); err != nil {
		return err
	}
	return s.d.Q.TunnelNamePut(context.WithoutCancel(ctx), row)
}

// hold takes the tunnel for something the owner wants. Work on names of apps gives way and is done later.
func (s *Service) hold() (free func(), err error) {
	if !s.work.TryLock() {
		s.mu.Lock()
		stop := s.names.stop
		s.mu.Unlock()
		if stop == nil {
			return nil, ErrWorking
		}
		stop()
		s.work.Lock()
	}
	return s.work.Unlock, nil
}

func (s *Service) carries(ctx context.Context, t db.Tunnel, host string) bool {
	if t.Apps == 0 {
		return false
	}
	n, err := s.d.Q.TunnelNameGet(ctx, strings.ToLower(host))
	return err == nil && n.Record != ""
}

func codeOf(err error) string {
	for known := range problems {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return codeOther
}
