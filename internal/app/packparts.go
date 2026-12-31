package app

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/appinstall"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/packs"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/takes"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	packAsksEvery  = time.Second
	packInstallFor = 30 * time.Minute
	packServerFor  = 2 * time.Hour
	packRunFor     = 5 * time.Minute
	// packLanguageWait is short, since the list of packs waits for it.
	packLanguageWait = 2 * time.Second
	packLanguageFor  = time.Minute
	// packLanguageAgain is how long a phone that did not answer is left alone.
	packLanguageAgain = 10 * time.Second
	// packAppUser stands for whoever an app runs as. Nothing it wishes for hangs on the number.
	packAppUser = "1000"
)

// packWaits asks until done says so. What it asks is of this server and costs nothing.
func packWaits(ctx context.Context, most time.Duration, done func(ctx context.Context) (bool, error)) error {
	ctx, stop := context.WithTimeout(ctx, most)
	defer stop()
	t := time.NewTicker(packAsksEvery)
	defer t.Stop()
	for {
		if ok, err := done(ctx); ok || err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

type packFiles struct{ a *App }

func (f packFiles) Files(_ context.Context, folders []string) (map[string]string, error) {
	return f.of("", folders)
}

func (f packFiles) of(actor string, folders []string) (map[string]string, error) {
	repo := f.a.Agents.Skills.Repo()
	v, err := repo.View(actor)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for p, b := range v.Files {
		if !slices.ContainsFunc(folders, func(dir string) bool { return strings.HasPrefix(p, dir+"/") }) {
			continue
		}
		if out[p], err = repo.Blob(b); err != nil {
			return nil, err
		}
	}
	return out, nil
}

type packPhone struct{ a *App }

func (p packPhone) App(ctx context.Context, pkg string) (packs.AppHere, error) {
	all := p.a.Workspaces.Installed(ctx)
	i := slices.IndexFunc(all, func(x deviceapi.Package) bool { return x.Package == pkg })
	if i < 0 {
		return packs.AppHere{}, nil
	}
	x := all[i]
	return packs.AppHere{There: true, Version: x.VersionName, Code: x.VersionCode, Language: p.a.phoneLanguage(ctx), Signers: slices.Concat(x.Signers, x.Lineage)}, nil
}

type knownLanguage struct {
	mu   sync.Mutex
	at   time.Time
	text string
	lost time.Time
}

// phoneLanguage is the one apps run in, empty while the phone does not answer. A list of packs asks for each of them, so the
// answer holds for a minute.
func (a *App) phoneLanguage(ctx context.Context) string {
	if a.Fleet == nil || !a.Fleet.Ready() {
		return ""
	}
	k := &a.language
	k.mu.Lock()
	defer k.mu.Unlock()
	if time.Since(k.at) < packLanguageFor {
		return k.text
	}
	if time.Since(k.lost) < packLanguageAgain {
		return ""
	}
	within, stop := context.WithTimeout(ctx, packLanguageWait)
	defer stop()
	var st deviceapi.DeviceState
	err := a.Fleet.Do(within, func(c *deviceapi.Client) (err error) {
		st, err = c.State(within)
		return err
	})
	if err != nil {
		if !errors.Is(ctx.Err(), context.Canceled) {
			k.lost = time.Now()
		}
		return ""
	}
	first, _, _ := strings.Cut(st.Locales, ",")
	first, _, _ = strings.Cut(strings.TrimSpace(first), "-")
	k.at, k.text = time.Now(), strings.ToLower(first)
	return k.text
}

// appNow is what a take says about the app it was made with.
func (a *App) appNow(ctx context.Context, pkg string) (takes.App, error) {
	here, err := packPhone{a}.App(ctx, pkg)
	switch {
	case err != nil:
		return takes.App{}, err
	case !here.There:
		return takes.App{}, fmt.Errorf("app: %s is not on the phone", pkg)
	case here.Language == "":
		return takes.App{}, errors.New("app: the phone does not say its language")
	}
	return takes.App{Version: here.Version, Code: here.Code, Language: here.Language}, nil
}

func (p packPhone) Install(ctx context.Context, pkg, _ string) error {
	if p.a.AppStore == nil || p.a.Installs == nil {
		return packs.ErrNoStore
	}
	job, err := p.job(ctx, pkg)
	if err != nil {
		return err
	}
	if job == "" {
		if job, err = p.begin(ctx, pkg); err != nil {
			return err
		}
	}
	return packWaits(ctx, packInstallFor, func(ctx context.Context) (bool, error) {
		row, err := p.a.Store.Q.AppJobGet(ctx, job)
		if err != nil {
			return false, err
		}
		switch row.Status {
		case appinstall.Done:
			return true, p.a.Workspaces.Refresh(ctx)
		case appinstall.Failed, appinstall.Cancelled:
			return false, fmt.Errorf("app: the app of a pack was not installed: %s", row.Reason)
		}
		return false, nil
	})
}

func (p packPhone) job(ctx context.Context, pkg string) (string, error) {
	active, _, err := p.a.Installs.Jobs(ctx)
	if i := slices.IndexFunc(active, func(j appinstall.AppJob) bool { return j.App == pkg }); i >= 0 {
		return active[i].ID, err
	}
	return "", err
}

func (p packPhone) begin(ctx context.Context, pkg string) (string, error) {
	from, err := p.a.AppStore.Sources(ctx)
	if err != nil {
		return "", err
	}
	for _, src := range from {
		if !src.Available {
			continue
		}
		page, err := p.a.AppStore.App(ctx, src.ID, pkg)
		if err != nil || page.App == nil || page.App.Package != pkg || !page.App.Installable {
			continue
		}
		j, err := p.a.AppStore.Install(ctx, src.ID, page.App.ID, 0, appinstall.By{Kind: "owner", Actor: "owner"}, appinstall.How{})
		if errors.Is(err, appinstall.ErrActive) {
			return p.job(ctx, pkg)
		}
		return j.ID, err
	}
	return "", packs.ErrNoStore
}

type packRuns struct{ a *App }

func (r packRuns) run(ctx context.Context, ref string, dry bool) (runs.SkillRun, error) {
	x, err := r.a.Agents.Runs.Submit(ctx, runs.Request{Ref: ref, Caller: skills.Caller{Kind: "owner"}, CallerLabel: "Popcan", DryRun: dry})
	if err != nil {
		return x, err
	}
	if x, err = r.a.Agents.Runs.Wait(ctx, x.ID, packRunFor); err != nil {
		return x, err
	}
	if x.Status == runs.StatusRunning || x.Status == runs.StatusQueued {
		_, err = r.a.Agents.Runs.Cancel(context.WithoutCancel(ctx), x.ID)
		return x, errors.Join(errors.New("app: a function of a pack does not end"), ctx.Err(), err)
	}
	return x, nil
}

func (r packRuns) Ready(ctx context.Context, ref string) (bool, error) {
	x, err := r.run(ctx, ref, false)
	if err != nil || x.Status == runs.StatusWaiting || x.Status == runs.StatusContinued {
		return false, err
	}
	if x.Status != runs.StatusDone {
		return false, fmt.Errorf("app: %s failed: %s", ref, x.Error)
	}
	return string(x.Result) == "true", nil
}

func (r packRuns) First(ctx context.Context, ref string) error {
	x, err := r.run(ctx, ref, true)
	if err == nil && x.Status != runs.StatusDone {
		err = fmt.Errorf("app: %s failed: %s", ref, x.Error)
	}
	return err
}

// packServer follows what the server apps do for a pack to its end. Each step looks first what is done already, since a restart
// may have cut the last try.
type packServer struct{ a *App }

var asOwner = serverapps.By{Key: "owner", Owner: true}

func (s packServer) manager(ctx context.Context) (*serverapps.Manager, error) {
	if m := s.a.setupsOf(); m != nil && s.a.serverAppsOn(ctx) {
		return m, nil
	}
	return nil, packs.ErrWaits
}

func (s packServer) Has(ctx context.Context, app string) (bool, error) {
	row, err := s.a.Store.Q.ServerAppGet(ctx, app)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil && serverapps.State(row.State) != serverapps.Removed, err
}

// files are those of the owner beside the file of the pack.
func (s packServer) files(ctx context.Context, app string) (serverapps.ServerAppFiles, error) {
	f, err := s.a.serverSide.ground.files.Get(ctx, app, "")
	if errors.Is(err, serverapps.ErrNotFound) {
		err = nil
	}
	return f, err
}

func (s packServer) read(ctx context.Context, app string, f serverapps.ServerAppFiles) (spec.Plan, []spec.Line) {
	own := make(map[string]compose.Own, len(f.Own))
	for name, x := range f.Own {
		own[name] = x.Own
	}
	return compose.Read(
		compose.Files{Compose: []byte(f.Compose), Override: []byte(f.Override), Own: own},
		compose.Vars{App: app, TZ: cmp.Or(s.a.Settings.Get(ctx, "server.timeZone"), "UTC"), PUID: packAppUser, PGID: packAppUser, Answers: f.Answers},
	)
}

// Look reads the file alone. It asks no registry, and all of what the app may do is in the answer, also what it may already.
func (s packServer) Look(ctx context.Context, app string, from serverapps.PackFiles) (packs.ServerLook, error) {
	f, err := s.files(ctx, app)
	if err != nil {
		return packs.ServerLook{}, err
	}
	var runs *spec.Plan
	if f.Compose != "" {
		p, _ := s.read(ctx, app, f)
		runs = &p
	}
	f.Compose, f.Own = from.Compose, serverapps.OwnOf(from.Own, f.Own)
	read := func(override string) (spec.Plan, string) {
		f.Override = override
		p, lines := s.read(ctx, app, f)
		if i := slices.IndexFunc(lines, func(l spec.Line) bool { return l.Answer == spec.Refused }); i >= 0 {
			return p, fmt.Sprintf("line %d: %s", lines[i].Line, lines[i].Code)
		}
		if open := spec.Unanswered(lines); len(open) > 0 {
			return p, "no value for " + strings.Join(open, ", ")
		}
		return p, ""
	}
	f.Override = serverapps.Carried(f, runs)
	override, parts := f.Override, serverapps.PartsAlone(f.Override)
	p, bad := read(override)
	out := packs.ServerLook{Refused: bad}
	if bad != "" && override != parts {
		out.Misfit = true
		p, out.Refused = read(parts)
	}
	out.Wishes = p.Wishes()
	return out, nil
}

func withFiles(f serverapps.ServerAppFiles, from serverapps.PackFiles) serverapps.ServerAppFiles {
	f.Compose, f.Own = from.Compose, serverapps.OwnOf(from.Own, f.Own)
	return f
}

// wants says whether the app runs with the file of the pack already.
func (s packServer) wants(ctx context.Context, m *serverapps.Manager, app string) (from serverapps.PackFiles, runs bool, err error) {
	from, ok := s.a.packs.Load().Merged(ctx, app)
	if !ok {
		return from, false, fmt.Errorf("app: the pack of %s has no file", app)
	}
	d, err := m.Get(ctx, app)
	if errors.Is(err, serverapps.ErrNotFound) || err == nil && d.Plan == "" {
		return from, false, nil
	}
	if err != nil {
		return from, false, err
	}
	f, err := s.files(ctx, app)
	if err != nil {
		return from, false, err
	}
	f = withFiles(f, from)
	c, err := m.Check(ctx, app, f, asOwner)
	return from, err == nil && c.Plan != nil && c.Plan.Hash == d.Plan, err
}

// follow waits for the job that runs for the app, if any.
func (s packServer) follow(ctx context.Context, m *serverapps.Manager, app string) error {
	d, err := m.Get(ctx, app)
	if errors.Is(err, serverapps.ErrNotFound) {
		return nil
	}
	if err != nil || d.Job == nil || d.Job.Status != serverapps.JobRunning {
		return err
	}
	return s.ends(ctx, m, d.Job.ID)
}

func (s packServer) ends(ctx context.Context, m *serverapps.Manager, id string) error {
	return packWaits(ctx, packServerFor, func(ctx context.Context) (bool, error) {
		j, err := m.Job(ctx, id)
		if err != nil {
			return false, err
		}
		if j.Status == serverapps.JobFailed || j.Status == serverapps.JobBack {
			return false, fmt.Errorf("app: the job %s of a server app failed: %s", j.Kind, j.Code)
		}
		return j.Status == serverapps.JobDone, nil
	})
}

func (s packServer) Install(ctx context.Context, app string) error {
	m, err := s.manager(ctx)
	if err != nil {
		return err
	}
	from, there, err := s.wants(ctx, m, app)
	if err != nil {
		return err
	}
	is, err := m.Setup(ctx, app)
	if err != nil {
		return err
	}
	if is.State == serverapps.SetupDone && there {
		return nil
	}
	seen, err := s.Look(ctx, app, from)
	if err != nil {
		return err
	}
	if is, err = m.BeginPack(ctx, app, asOwner); err != nil {
		return err
	}
	return packWaits(ctx, packServerFor, func(ctx context.Context) (bool, error) {
		if is, err = m.Setup(ctx, app); err != nil {
			return false, err
		}
		switch is.State {
		case serverapps.SetupDone:
			return true, nil
		case serverapps.SetupStopped:
			return false, fmt.Errorf("app: the setup of a server app stopped: %s", is.Why)
		case serverapps.SetupWaits:
			d, err := m.Get(ctx, app)
			if err != nil {
				return false, err
			}
			// The yes was given to these wishes. Anything else the owner sees on the page of the app.
			if d.Draft == nil || d.Draft.Hash != is.Plan || !slices.Equal(d.Draft.Wishes, seen.Wishes) {
				return false, packs.ErrWaits
			}
			_, err = m.Apply(ctx, app, serverapps.ServerAppApply{Plan: is.Plan, Yes: true}, asOwner)
			if errors.Is(err, serverapps.ErrBusy) {
				err = nil
			}
			return false, err
		}
		return false, nil
	})
}

func (s packServer) Update(ctx context.Context, app string) error {
	m, err := s.manager(ctx)
	if err != nil {
		return err
	}
	if err := s.follow(ctx, m, app); err != nil {
		return err
	}
	if _, runs, err := s.wants(ctx, m, app); err != nil || runs {
		return err
	}
	v, err := m.LookForVersions(ctx, app, asOwner)
	if err != nil {
		return err
	}
	if v.Plan == nil {
		return errors.New("app: the server app has no plan for the version of its pack")
	}
	from, _, err := s.wants(ctx, m, app)
	if err != nil {
		return err
	}
	seen, err := s.Look(ctx, app, from)
	if err != nil {
		return err
	}
	// The yes was given to these wishes. Anything else the owner sees on the page of the app.
	if !slices.Equal(v.Plan.Wishes, seen.Wishes) {
		return packs.ErrWaits
	}
	j, err := m.Update(ctx, app, serverapps.ServerAppUpdate{Plan: v.Plan.Hash, Yes: true}, asOwner)
	if err != nil {
		return err
	}
	return s.ends(ctx, m, j.ID)
}

func (s packServer) Back(ctx context.Context, app string) error {
	m, err := s.manager(ctx)
	if err != nil {
		return err
	}
	if err := s.follow(ctx, m, app); err != nil {
		return err
	}
	from, runs, err := s.wants(ctx, m, app)
	if err != nil || runs {
		return err
	}
	f, err := s.files(ctx, app)
	if err != nil {
		return err
	}
	old := withFiles(f, from)
	now, _ := s.read(ctx, app, f)
	old.Override = serverapps.Carried(old, &now)
	then, _ := s.read(ctx, app, old)
	if !serverapps.OtherImages(now, then) {
		return s.put(ctx, m, app, old)
	}
	// Older programs may not read what newer ones wrote, so another image goes back with the copy made before it alone.
	d, err := m.Get(ctx, app)
	if err != nil {
		return err
	}
	if d.Back == nil || d.Back.Kind != serverapps.WayUpdate {
		return errors.New("app: the copy from before the update of a server app is gone")
	}
	j, err := m.GoBack(ctx, app, asOwner)
	if err != nil {
		return err
	}
	return s.ends(ctx, m, j.ID)
}

func (s packServer) put(ctx context.Context, m *serverapps.Manager, app string, f serverapps.ServerAppFiles) error {
	c, err := m.PutDraft(ctx, app, f, asOwner)
	if err != nil {
		return err
	}
	if c.Plan == nil {
		return errors.New("app: the earlier file of a server app makes no plan")
	}
	a, err := m.Apply(ctx, app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, asOwner)
	if err != nil {
		return err
	}
	if a.Job == nil {
		return packs.ErrWaits
	}
	return s.ends(ctx, m, a.Job.ID)
}

func (s packServer) Remove(ctx context.Context, app string, data bool) error {
	m := s.a.setupsOf()
	if m == nil {
		return packs.ErrWaits
	}
	j, err := m.Remove(ctx, app, data, asOwner)
	if err != nil {
		return err
	}
	return s.ends(ctx, m, j.ID)
}

type packChats struct{ a *App }

func packDraftOf(chat string) skills.Caller {
	return skills.Caller{Kind: "agent", ID: agent.CallerID, Draft: chat}
}

func (c packChats) Begin(ctx context.Context, j packs.Joining) (string, error) {
	svc := c.a.Agents.Agent
	if err := svc.Check(agent.OwnerWrote(ctx), ""); err != nil {
		return "", err
	}
	chat, err := svc.Create(ctx, j.Title, agent.SourceChat, "")
	if err != nil {
		return "", err
	}
	if err = c.draft(ctx, chat.ID, j); err == nil {
		_, err = svc.Send(agent.OwnerWrote(ctx), chat.ID, j.Text)
	}
	if err != nil {
		return "", errors.Join(err, svc.Delete(context.WithoutCancel(ctx), chat.ID))
	}
	return chat.ID, nil
}

func (c packChats) draft(ctx context.Context, chat string, j packs.Joining) error {
	have, err := c.Draft(ctx, "", packs.Folders(j.Files))
	if err != nil {
		return err
	}
	by, rest := map[string][]skills.FileChange{}, []skills.FileChange{}
	put := func(p string, ch skills.FileChange) {
		if m, rel, ok := workspace.Split(p); ok && m.Slug != "" {
			ch.Path = rel
			by[m.Slug] = append(by[m.Slug], ch)
			return
		}
		ch.Path = p
		rest = append(rest, ch)
	}
	for p, text := range j.Files {
		if old, ok := have[p]; !ok || old != text {
			put(p, skills.FileChange{Content: &text})
		}
	}
	for _, p := range j.Gone {
		put(p, skills.FileChange{Delete: true})
	}
	who, sk := packDraftOf(chat), c.a.Agents.Skills
	for _, slug := range slices.Sorted(maps.Keys(by)) {
		if _, _, err := sk.SaveDraft(ctx, who, agent.CallerLabel, slug, by[slug], false, j.Title); err != nil {
			return err
		}
	}
	if len(rest) > 0 {
		_, err = sk.EditWorkspace(ctx, who, agent.CallerLabel, rest, false, j.Title)
	}
	return err
}

func (c packChats) Draft(_ context.Context, chat string, folders []string) (map[string]string, error) {
	actor := ""
	if chat != "" {
		actor = skills.ActorOf(packDraftOf(chat))
	}
	return packFiles(c).of(actor, folders)
}
