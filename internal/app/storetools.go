package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/appinstall"
	"github.com/popcan-app/popcan/internal/appstore"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/toolbox"
)

const (
	// agentInstalls is how many apps agents and clients may bring in a day, all together.
	agentInstalls  = 10
	installsWithin = 24 * time.Hour
	maxToolSources = 8
	toolJobLook    = time.Second
	installsSender = "popcan:installs"
)

// agentStore is the app store as agents and clients get it: the same sources, rules and worker as in the panel.
type agentStore struct{ a *App }

func storeErr(err error) error {
	away, unavailable := errors.AsType[*catalogue.UnavailableError](err)
	switch {
	case err == nil:
		return nil
	case unavailable:
		return fmt.Errorf("%w: the source does not answer: %s", agenttools.ErrUnavailable, away.Reason)
	case errors.Is(err, appstore.ErrNoSource), errors.Is(err, catalogue.ErrNotFound), errors.Is(err, appinstall.ErrNotFound):
		return agenttools.ErrNotFound
	case errors.Is(err, catalogue.ErrInvalid), errors.Is(err, appinstall.ErrInvalid):
		return agenttools.ErrInvalid
	case errors.Is(err, appstore.ErrVersion):
		return fmt.Errorf("%w: this version cannot be installed; store_details says why", agenttools.ErrRejected)
	case errors.Is(err, appinstall.ErrLimit):
		return fmt.Errorf("%w: too many installs are waiting", agenttools.ErrUnavailable)
	}
	return err
}

func hit(e catalogue.Entry, installed bool) toolbox.StoreHit {
	h := toolbox.StoreHit{Source: e.Source, ID: e.ID, Package: e.Package, Name: e.Name, Developer: e.Developer, Summary: textcap.Line(e.Summary, 200), Rating: e.Rating, Downloads: e.Downloads, Installed: installed}
	if e.Price != nil && !e.Price.Free {
		h.Price = cmp.Or(e.Price.Amount, "paid")
	}
	return h
}

func (s agentStore) Search(ctx context.Context, query, source string, limit int) (toolbox.StoreHits, error) {
	out := toolbox.StoreHits{Apps: []toolbox.StoreHit{}, Unavailable: map[string]string{}}
	if strings.TrimSpace(query) == "" {
		return out, agenttools.ErrInvalid
	}
	sources, err := s.a.AppStore.Sources(ctx)
	if err != nil {
		return out, err
	}
	asked := false
	for _, src := range sources[:min(len(sources), maxToolSources)] {
		if source != "" && src.ID != source {
			continue
		}
		asked = true
		if !src.Available && src.Reason != catalogue.ReasonLoading && src.Reason != catalogue.ReasonUnreachable {
			out.Unavailable[src.ID] = string(src.Reason)
			continue
		}
		p, err := s.a.AppStore.Search(ctx, src.ID, catalogue.Query{Text: query, Size: limit})
		if err != nil {
			return out, storeErr(err)
		}
		if p.Found != nil {
			d, err := s.Details(ctx, p.Found.Source, p.Found.ID)
			if err != nil {
				return out, err
			}
			out.Apps = []toolbox.StoreHit{d.StoreHit}
			return out, nil
		}
		if p.Unavailable != "" {
			out.Unavailable[src.ID] = string(p.Unavailable)
		}
		for _, e := range p.Items {
			out.Apps = append(out.Apps, hit(e.Entry, e.Installed))
		}
	}
	if !asked {
		return out, agenttools.ErrNotFound
	}
	return out, nil
}

func (s agentStore) app(ctx context.Context, source, id string) (*appstore.StoreApp, appstore.StoreVersionState, catalogue.Version, error) {
	p, err := s.a.AppStore.App(ctx, source, id)
	if err == nil && p.App == nil {
		err = catalogue.Unavailable(p.Unavailable)
	}
	if err != nil {
		return nil, appstore.StoreVersionState{}, catalogue.Version{}, storeErr(err)
	}
	for i, v := range p.App.Versions {
		if v.Suggested {
			return p.App, p.App.States[i], v, nil
		}
	}
	return p.App, appstore.StoreVersionState{}, catalogue.Version{}, nil
}

func plain(bs []catalogue.Block, most int) string {
	parts := make([]string, 0, len(bs))
	for _, b := range bs {
		parts = append(parts, b.Text)
	}
	return textcap.Clean(strings.Join(parts, "\n"), most)
}

func (s agentStore) Details(ctx context.Context, source, id string) (toolbox.StoreDetails, error) {
	a, state, v, err := s.app(ctx, source, id)
	if err != nil {
		return toolbox.StoreDetails{}, err
	}
	out := toolbox.StoreDetails{
		StoreHit: hit(a.Entry, a.Installed != nil), Version: v.Name, VersionCode: v.Code, Size: v.Size, State: state.State, Installable: a.Installable, NotInstallable: a.NotInstallable, Permissions: v.Permissions,
		Warnings: a.Warnings, Ads: a.Ads, Page: a.Links.Store, Description: plain(a.Description, 3000), WhatsNew: plain(a.WhatsNew, 1000),
	}
	if a.Updated > 0 {
		out.Updated = time.Unix(a.Updated, 0).UTC().Format(time.DateOnly)
	}
	return out, nil
}

// may holds an install to the rules of the app, which can be there before it: an app agents may not open is not theirs to
// bring or to change either.
func (s agentStore) may(ctx context.Context, c toolbox.Caller, pkg string) error {
	if err := toolbox.MayInstall(c); err != nil {
		return err
	}
	if err := (bundledGuard{keeper: s.a.Services}).app(ctx, pkg); err != nil {
		return err
	}
	if ok, err := s.a.Apps.AgentsAllowed(ctx, pkg); err != nil || !ok {
		return fmt.Errorf("%w: the owner keeps agents out of this app", agenttools.ErrDenied)
	}
	return s.a.enterApp(ctx, pkg, asks.Open)
}

func (s agentStore) by(ctx context.Context) (appinstall.By, error) {
	who, ok := s.a.appUser(ctx)
	if !ok {
		return appinstall.By{}, agenttools.ErrDenied
	}
	return appinstall.By{Kind: who.Kind, Actor: who.Actor, Label: who.Label}, nil
}

func (s agentStore) Install(ctx context.Context, c toolbox.Caller, source, id string) (toolbox.StoreJob, error) {
	a, state, _, err := s.app(ctx, source, id)
	if err != nil {
		return toolbox.StoreJob{}, err
	}
	if err := s.may(ctx, c, a.Package); err != nil {
		return toolbox.StoreJob{}, err
	}
	if j, ok, err := s.active(ctx, a.Package); err != nil || ok {
		return j, err
	}
	if state.State == "installed" {
		return toolbox.StoreJob{Package: a.Package, Status: appinstall.Done, Reason: "already", Version: a.Installed.VersionName}, nil
	}
	if a.Installed != nil {
		if err := s.sameOrigin(ctx, a); err != nil {
			return toolbox.StoreJob{}, err
		}
	} else {
		n, err := s.a.Store.Q.AppJobsAskedSince(ctx, time.Now().Add(-installsWithin).Unix())
		if err != nil {
			return toolbox.StoreJob{}, err
		}
		if n >= agentInstalls {
			return toolbox.StoreJob{}, fmt.Errorf("%w: agents brought %d apps within a day, which is the most; the owner can install this one in the panel", agenttools.ErrRejected, n)
		}
	}
	by, err := s.by(ctx)
	if err != nil {
		return toolbox.StoreJob{}, err
	}
	j, err := s.a.AppStore.Install(ctx, source, id, 0, by, appinstall.How{Held: true})
	if errors.Is(err, appinstall.ErrActive) {
		return toolbox.StoreJob{Package: a.Package, Status: appinstall.Queued}, nil
	}
	return jobView(j), storeErr(err)
}

// sameOrigin keeps agents from moving an app to another store or over a file the owner brought.
func (s agentStore) sameOrigin(ctx context.Context, a *appstore.StoreApp) error {
	installed := s.a.Workspaces.Installed(ctx)
	i := slices.IndexFunc(installed, func(p deviceapi.Package) bool { return p.Package == a.Package })
	same := i >= 0 && (installed[i].Installer == deviceapi.PackagePlayStandIn) == (a.Source == appstore.Play)
	if d, err := s.a.Workspaces.Get(ctx, a.Package, false); err == nil && d.Origin != nil && d.Origin.Kind == appinstall.File {
		same = false
	}
	if !same {
		return fmt.Errorf("%w: the app on the phone came from somewhere else; only the owner moves it to another store", agenttools.ErrRejected)
	}
	return nil
}

func (s agentStore) Update(ctx context.Context, c toolbox.Caller, pkg string) (toolbox.StoreJob, error) {
	if !deviceapi.ValidPackage(pkg) {
		return toolbox.StoreJob{}, agenttools.ErrInvalid
	}
	if err := s.may(ctx, c, pkg); err != nil {
		return toolbox.StoreJob{}, err
	}
	if j, ok, err := s.active(ctx, pkg); err != nil || ok {
		return j, err
	}
	by, err := s.by(ctx)
	if err != nil {
		return toolbox.StoreJob{}, err
	}
	j, err := s.a.Installs.Update(ctx, pkg, by)
	if errors.Is(err, appinstall.ErrActive) {
		return toolbox.StoreJob{Package: pkg, Status: appinstall.Queued}, nil
	}
	return jobView(j), storeErr(err)
}

var jobNotes = map[string]string{
	appinstall.PhoneOff: "it goes on when the phone is on",
	appinstall.Owner:    "the owner uses the app; it goes on when they leave it",
	appinstall.Agent:    "an agent uses the app; if that is you, end your work in it",
	appinstall.Backup:   "a backup goes on first",
	"not_owned":         "a paid app; the owner buys it in Google Play",
	"signed-out":        "the owner has to choose how Popcan Store uses Google, in the panel",
	"rate-limited":      "Google asks for a pause; try again later",
	"other-signer":      "the app on the phone was signed by somebody else",
	"signature":         "the app on the phone was signed by somebody else",
}

func jobView(j appinstall.AppJob) toolbox.StoreJob {
	out := toolbox.StoreJob{Package: j.App, Status: j.Status, Reason: j.Reason, Version: j.VersionName, Note: jobNotes[j.Reason]}
	if j.Size > 0 {
		out.Percent = int(100 * j.Received / j.Size)
	}
	return out
}

func (s agentStore) active(ctx context.Context, pkg string) (toolbox.StoreJob, bool, error) {
	active, _, err := s.a.Installs.Jobs(ctx)
	if i := slices.IndexFunc(active, func(j appinstall.AppJob) bool { return j.App == pkg }); i >= 0 {
		return jobView(active[i]), true, err
	}
	return toolbox.StoreJob{}, false, err
}

func (s agentStore) Job(ctx context.Context, pkg string, wait time.Duration) (toolbox.StoreJob, error) {
	end := time.Now().Add(wait)
	for {
		j, under, err := s.active(ctx, pkg)
		if err != nil {
			return toolbox.StoreJob{}, err
		}
		if !under {
			_, last, err := s.a.Installs.Jobs(ctx)
			if i := slices.IndexFunc(last, func(j appinstall.AppJob) bool { return j.App == pkg }); err == nil && i >= 0 {
				return jobView(last[i]), nil
			}
			return toolbox.StoreJob{Package: pkg, Status: appinstall.Done, Reason: "already"}, err
		}
		if j.Status == appinstall.Waiting && j.Reason != "source" || !time.Now().Before(end) {
			return j, nil
		}
		select {
		case <-ctx.Done():
			return j, nil
		case <-time.After(toolJobLook):
		}
	}
}

func (s agentStore) Updates(ctx context.Context) (toolbox.StoreUpdates, error) {
	l, err := s.a.Workspaces.UpdateList(ctx)
	if err != nil {
		return toolbox.StoreUpdates{}, err
	}
	out := toolbox.StoreUpdates{Updates: []toolbox.StoreUpdate{}, ByNight: l.Auto}
	for _, u := range l.Items {
		x := toolbox.StoreUpdate{Package: u.Package, Name: u.Label, Source: cmp.Or(u.SourceName, u.Source), Installed: u.InstalledName, Version: cmp.Or(u.VersionName, strconv.FormatInt(u.VersionCode, 10)), WhatsNew: plain(u.WhatsNew, 500)}
		if j := cmp.Or(u.Job, u.Failed); j != nil {
			v := jobView(*j)
			x.Job = &v
		}
		out.Updates = append(out.Updates, x)
	}
	return out, nil
}

// broughtApp tells the owner of an app they did not install themselves.
func (a *App) broughtApp(ctx context.Context, j appinstall.AppJob) {
	if a.Surfaces.Inbox == nil {
		return
	}
	name, source := cmp.Or(j.Name, j.App), j.Source
	if src, ok := a.AppStore.Find(j.Source); ok {
		source = src.Info(ctx).Name
	}
	from := ""
	if source != "" {
		from = " from " + source
	}
	who := cmp.Or(j.Label, "An API client")
	body := fmt.Sprintf("%s installed %s (%s) %s%s.", who, name, j.App, j.VersionName, from)
	if n, err := a.Store.Q.AppHeldCount(ctx, j.App); err == nil && n > 0 {
		body += " It has no permissions until you give them."
	}
	body += "\nIf you did not want it, remove it in Apps. Its history says who brought it."
	title := "New app: " + textcap.Line(name, 80)
	id, err := a.Surfaces.Inbox.Post(ctx, inbox.Message{Kind: inbox.KindInfo, Source: "agent", Sender: who, SenderKey: installsSender, Title: title, Body: body})
	if err == nil && id == "" {
		_ = a.Surfaces.Inbox.Record(ctx, inbox.LogLine{Key: installsSender, Sender: who, Title: "New apps", Line: body})
	}
}
