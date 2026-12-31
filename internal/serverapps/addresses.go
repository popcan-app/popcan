package serverapps

import (
	"bufio"
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// takenPorts are those of all apps and of their further pages.
func takenPorts(ctx context.Context, q *db.Queries) (map[int64]bool, error) {
	out := map[int64]bool{}
	apps, err := q.ServerAppList(ctx)
	if err != nil {
		return nil, err
	}
	pages, err := q.ServerAppPagePorts(ctx)
	for _, a := range apps {
		out[a.Port] = true
	}
	for _, x := range pages {
		out[x.Port] = true
	}
	return out, err
}

func freePort(taken map[int64]bool) (int64, bool) {
	for port := int64(config.FirstAppPort); port <= config.LastAppPort; port++ {
		if !taken[port] {
			taken[port] = true
			return port, true
		}
	}
	return 0, false
}

// givePorts gives an app, and each further page of the plan, the smallest port nobody has, unless it has one. When none is
// left it opens by its name alone. The page of a part that is off keeps the port it had.
func givePorts(ctx context.Context, q *db.Queries, app string, p spec.Plan) error {
	if p.Web == nil {
		return nil
	}
	row, err := q.ServerAppGet(ctx, app)
	if err != nil {
		return err
	}
	has, err := q.ServerAppPagePortsOf(ctx, app)
	if err != nil {
		return err
	}
	taken, err := takenPorts(ctx, q)
	if err != nil {
		return err
	}
	if row.Port == 0 {
		if port, ok := freePort(taken); ok {
			if _, err := q.ServerAppPortSet(ctx, db.ServerAppPortSetParams{Port: port, ID: app}); err != nil {
				return err
			}
		}
	}
	for _, x := range p.Pages {
		if slices.ContainsFunc(has, func(r db.ServerAppPagePort) bool { return r.Service == x.Service }) {
			continue
		}
		port, ok := freePort(taken)
		if !ok {
			return nil
		}
		if err := q.ServerAppPagePortPut(ctx, db.ServerAppPagePortPutParams{App: app, Service: x.Service, Port: port}); err != nil {
			return err
		}
	}
	return nil
}

// switchPlan says which plan of an app runs from now on. It is false when nobody agreed to that one.
func switchPlan(ctx context.Context, q *db.Queries, app, hash string, p spec.Plan) (bool, error) {
	n, err := q.ServerAppPlanSwitch(ctx, db.ServerAppPlanSwitchParams{Plan: hash, Title: p.Title, ID: app})
	if err != nil || n == 0 {
		return false, err
	}
	return true, givePorts(ctx, q, app, p)
}

const refusesFor = 5 * time.Second

// addresses are the new addresses of apps that hold their own. Manager.mu guards seen, tried and told.
type addresses struct {
	// seen are those of the last look: an app is restarted for an address that stays. tried is what each was restarted for.
	seen, tried map[string]string
	// told is when the owner last heard of it.
	told int64
	// round is held while the apps are gone through.
	round sync.Mutex
}

// followAddresses restarts the apps whose containers hold an address that is no longer theirs. Those that refuse whoever
// comes by the new one go first and all at once, since nobody gets in there; the others follow one after another. After the
// last one the owner hears which they were. ended says that such a restart is just over.
func (m *Manager) followAddresses(ctx context.Context, ended bool) {
	if ctx.Err() != nil || !m.o.On(ctx) {
		return
	}
	m.moves.round.Lock()
	defer m.moves.round.Unlock()
	rows, err := m.o.Store.Q.ServerAppList(ctx)
	if err != nil {
		m.warn(ctx, "the server apps were not read", "", err)
		return
	}
	jobs, err := m.o.Store.Q.ServerJobsRunning(ctx)
	if err != nil {
		m.warn(ctx, "the jobs of the server apps were not read", "", err)
		return
	}
	if slices.ContainsFunc(jobs, func(j db.ServerJob) bool { return decodeJob(j.Data).Moved }) {
		return
	}
	restarted := func(row db.ServerApp) bool {
		err := m.restartMoved(ctx, row.ID)
		if err != nil && !errors.Is(err, ErrBusy) && !errors.Is(err, ErrState) && !errors.Is(err, machines.ErrMainMoves) {
			m.warn(ctx, "a server app was not restarted with its new address", row.ID, err)
		}
		return err == nil
	}
	others, shut := []db.ServerApp{}, false
	for _, row := range rows {
		switch change, sure := m.outdated(ctx, row, ended); {
		case change != nil && m.refuses(ctx, row, *change):
			shut = restarted(row) || shut
		case change != nil && sure:
			others = append(others, row)
		}
	}
	if shut || slices.ContainsFunc(others, restarted) {
		return
	}
	if ended {
		m.tellMoved(ctx, rows)
	}
}

type moving struct {
	web spec.Web
	to  string
}

// outdated answers the new address of an app once for each. It is sure when two looks saw it or another app was just
// restarted for one.
func (m *Manager) outdated(ctx context.Context, row db.ServerApp, ended bool) (change *moving, sure bool) {
	if row.Wanted != 1 || row.Plan == "" || !slices.Contains([]State{Running, Starting, Failing}, State(row.State)) {
		return nil, false
	}
	// One that waits for its machine is started by that first. A restart would fail, and for want of memory end the waiting.
	if slices.Contains([]string{CodeMemory, CodeEngine, CodeDisk}, row.Code) {
		return nil, false
	}
	r, err := m.record(ctx, row)
	if err != nil || r.runs == nil || r.runs.plan.Web == nil || !r.runs.plan.HoldsAddress() {
		return nil, false
	}
	at := m.o.Opens(ctx, row.ID, *r.runs.plan.Web)
	m.mu.Lock()
	defer m.mu.Unlock()
	sure = ended || m.moves.seen[row.ID] == at
	m.moves.seen[row.ID] = at
	if at == "" || at == row.Address || m.moves.tried[row.ID] == at || m.away[row.Machine] != nil {
		return nil, false
	}
	return &moving{*r.runs.plan.Web, at}, sure
}

// refuses says whether an app turns away whoever comes by its new address, as the door would bring them. Silence is no
// refusal.
func (m *Manager) refuses(ctx context.Context, row db.ServerApp, x moving) bool {
	to, err := url.Parse(x.to)
	if m.o.Dial == nil || err != nil || x.web.Host != "" || row.InnerHost != "" {
		return false
	}
	ctx, stop := context.WithTimeout(ctx, refusesFor)
	defer stop()
	c, err := m.o.Dial(ctx, row.ID, x.web.Service, x.web.Port)
	if err != nil {
		return false
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { _ = c.Close() })()
	if x.web.TLS {
		c = tls.Client(c, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // a certificate of the app itself, over a socket
	}
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+to.Host+cmp.Or(x.web.Path, "/"), nil)
	if err != nil {
		return false
	}
	for k, v := range x.web.Forwarded(x.to, spec.Unknown) {
		q.Header.Set(k, v)
	}
	q.Close = true
	if q.Write(c) != nil {
		return false
	}
	res, err := http.ReadResponse(bufio.NewReader(io.LimitReader(c, 1<<20)), q) //nolint:bodyclose // its end is that of the connection
	return err == nil && (res.StatusCode == http.StatusBadRequest || res.StatusCode == http.StatusMisdirectedRequest)
}

// restartMoved leaves the app starting until it answers again: its page is of no use before.
func (m *Manager) restartMoved(ctx context.Context, app string) error {
	_, err := m.write(ctx, app, Restart, By{Key: byItself, Owner: true}, func(q *db.Queries, now db.ServerApp) (jobData, error) {
		// The owner may have stopped it since.
		if now.Wanted != 1 || !slices.Contains([]State{Running, Starting, Failing}, State(now.State)) {
			return jobData{}, ErrState
		}
		if _, err := q.ServerAppStateSet(ctx, db.ServerAppStateSetParams{State: string(Starting), Now: m.o.Now().Unix(), ID: app}); err != nil {
			return jobData{}, err
		}
		return jobData{Plan: now.Plan, Placement: now.Placement, Wanted: true, Was: State(now.State), Moved: true}, nil
	})
	if err == nil {
		m.mu.Lock()
		m.moves.tried[app] = m.moves.seen[app]
		m.mu.Unlock()
	}
	return err
}

// tellMoved names the apps of the restarts that are over. It reads them from their jobs, since the server may have stopped
// between two of them.
func (m *Manager) tellMoved(ctx context.Context, rows []db.ServerApp) {
	now := m.o.Now().Unix()
	m.mu.Lock()
	since := max(m.moves.told, now-int64(patience.Seconds())*int64(len(rows)+1))
	m.mu.Unlock()
	n := Notice{Kind: NoticeMoved}
	for _, r := range rows {
		last, err := some(m.o.Store.Q.ServerJobLast(ctx, thingPrefix+r.ID))
		if err != nil {
			m.warn(ctx, "a job of a server app was not read", r.ID, err)
			continue
		}
		if last != nil && last.Status == string(JobDone) && last.EndedAt > since && decodeJob(last.Data).Moved {
			n.Apps = append(n.Apps, r.Title)
		}
	}
	if len(n.Apps) == 0 {
		return
	}
	m.mu.Lock()
	m.moves.told = now
	m.mu.Unlock()
	m.o.Tell(ctx, n)
}

// refusal is an engine that refuses to run anything, from the first time until an app is well there again.
type refusal struct{ restarted bool }

// engineAt tells the owner once of an engine that refuses, and orders one restart when that ends nothing that runs.
func (m *Manager) engineAt(ctx context.Context, machine string, rows []db.ServerApp, all []run.AppState) {
	refuses, runs, known := false, false, false
	for _, r := range rows {
		known = known || r.Code == CodeEngine
	}
	for _, a := range all {
		refuses = refuses || a.Why == run.WhyEngine
		runs = runs || slices.ContainsFunc(a.Services, func(s run.ServiceState) bool { return s.State == run.Healthy || s.State == run.Starting })
		if a.State == run.Healthy {
			m.mu.Lock()
			delete(m.engines, machine)
			m.mu.Unlock()
		}
	}
	if !refuses {
		return
	}
	jobs, err := m.o.Store.Q.ServerJobsRunning(ctx)
	if err != nil {
		m.warn(ctx, "the jobs of the server apps were not read", "", err)
		return
	}
	runs = runs || slices.ContainsFunc(jobs, func(j db.ServerJob) bool { return decodeJob(j.Data).uses(machine) })
	m.mu.Lock()
	e := m.engines[machine]
	first := e == nil
	if first {
		e = &refusal{}
		m.engines[machine] = e
	}
	again := !runs && !e.restarted && m.o.EngineAgain != nil
	e.restarted = e.restarted || again
	m.mu.Unlock()
	if again {
		m.o.Log.Warn("the engine for server apps refuses to run anything and is restarted", "machine", machine)
		if err := m.o.EngineAgain(ctx, machine); err != nil {
			m.warn(ctx, "the engine for server apps was not restarted", "", err)
		}
	}
	if first && !known {
		m.o.Tell(ctx, Notice{Kind: NoticeEngine, Machine: machine})
	}
}
