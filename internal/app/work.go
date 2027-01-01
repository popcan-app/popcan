package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/browsersessions"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/digest"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/trace"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/traffic/sketch"
	"github.com/popcan-app/popcan/internal/work"
)

const (
	runLeaseWait  = 2 * time.Minute
	flowSketchReq = 600
)

func (a *App) wireWork(ctx context.Context) {
	a.Traces = trace.New(a.Store.Q, filepath.Join(a.Config.DataDir, "traces"), time.Now)
	a.Traces.Hide = a.hide
	trace.Register(a.API, a.Traces)
	record := func(wk, kind string, data any) {
		_ = a.Traces.Add(context.WithoutCancel(ctx), wk, kind, data, nil)
	}
	a.Sessions = browsersessions.New(browsersessions.Options{Store: a.Store.Q, Phone: a.Fleet, Now: time.Now, Log: a.Log})
	browsersessions.Register(a.API, a.Sessions)
	a.background(ctx, a.Sessions.Run)
	a.Works = work.New(work.Options{
		Slots:  a.Slots,
		Now:    time.Now,
		Record: record,
		Ended: func(wk string) {
			if a.Network != nil {
				a.Network.LeaseEnded(wk)
			}
		},
		Over:    a.Sessions.End,
		Granted: a.workGranted,
		Ending:  a.workEnding,
		Waits: func(chat string) {
			if a.Agents.Agent != nil {
				a.Agents.Agent.Ring(chat)
			}
		},
	})
	work.Register(a.API, a.Works)
	if a.Network != nil {
		a.Network.Holds = func(pkg, lease string) bool { return a.Works.HolderOf(pkg) == lease }
	}
	a.background(ctx, func(ctx context.Context) {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		n := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			a.Works.Sweep()
			if a.Surfaces.Calls != nil {
				a.Surfaces.Calls.EndTaskWaits(func(wk string) bool {
					return slices.ContainsFunc(a.Works.List(), func(v work.View) bool { return v.ID == wk })
				})
			}
			if n++; n%120 == 1 {
				_ = a.Traces.Prune(ctx, trace.Limits{
					Keep:     time.Duration(a.Settings.Int(ctx, "traces.keepDays")) * 24 * time.Hour,
					MaxBytes: int64(a.Settings.Int(ctx, "traces.maxMiB")) << 20,
				})
			}
		}
	})
	if a.Network != nil {
		a.background(ctx, func(ctx context.Context) { a.traceFlows(ctx, record) })
	}
}

func (a *App) traceFlows(ctx context.Context, record work.Recorder) {
	ch, stop := a.Network.Ring.Subscribe()
	defer stop()
	for {
		select {
		case <-ctx.Done():
			return
		case f := <-ch:
			if f.Work != "" {
				record(f.Work, "flow", flowRecord(f))
			}
		}
	}
}

func flowRecord(f traffic.Flow) map[string]any {
	r := map[string]any{"flow": f.ID, "package": f.Package, "host": f.Host, "method": f.Method, "status": f.Status, "decrypted": f.Decrypted, "reqSize": f.ReqSize, "respSize": f.RespSize}
	if !f.Decrypted {
		return r
	}
	r["endpoint"] = sketch.Endpoint(f.Method, f.Host, f.URL)
	if req := sketch.Decoded(f, false); len(req.Body) > 0 {
		r["req"] = sketch.Of(req, sketch.Options{Samples: true, Max: flowSketchReq}).Text
	}
	if resp := sketch.Decoded(f, true); len(resp.Body) > 0 {
		r["resp"] = sketch.Of(resp, sketch.Options{Samples: true, Max: sketch.MaxContract}).Text
	}
	return r
}

func (a *App) chatWork(ctx context.Context, c agent.Chat) (context.Context, func()) {
	if c.Source == agent.SourceTask || c.Source == agent.SourceRepair {
		ctx = skills.AsBackground(ctx)
	}
	if a.Works == nil {
		return ctx, func() {}
	}
	by := browsersessions.Maker{Kind: browsersessions.MakerChat, ID: c.ID, Name: c.Title}
	if c.TaskID != "" {
		by.Kind, by.ID = browsersessions.MakerTask, c.TaskID
	}
	ctx, over := a.Sessions.Begin(ctx, by)
	if a.Agents.Repairs != nil {
		if w, ok := a.Agents.Repairs.WorkFor(c.ID); ok {
			a.Works.ForChat(w, c.ID, c.Asked)
			return work.With(ctx, w), over
		}
	}
	kind := work.KindChat
	if c.Source == agent.SourceTask {
		kind = work.KindTask
	}
	w, err := a.Works.Begin(kind, callerKey("agent", c.CallerID()), c.Title, 0)
	if err != nil {
		return ctx, over
	}
	if m, ok := digest.ParseMode(c.Observe); ok {
		digest.Of(w).SetMode(m)
	}
	a.Works.ForChat(w, c.ID, c.Asked)
	w.SetChain(a.chatChain(ctx, c))
	wctx := work.WithTurn(ctx, w)
	ended := make(chan struct{})
	stop := context.AfterFunc(wctx, func() {
		defer close(ended)
		if cur, ok := work.From(wctx); ok {
			a.Works.End(cur)
		}
	})
	return wctx, func() {
		if !stop() {
			<-ended
		} else if cur, ok := work.From(wctx); ok {
			a.Works.Finish(cur)
		}
		over()
	}
}

func (a *App) screenWait(chat string) *agent.ScreenWait {
	w, ok := a.Works.OwnerWait(chat)
	if !ok {
		return nil
	}
	out := &agent.ScreenWait{Kept: w.Kept}
	if !w.Until.IsZero() {
		out.Until = w.Until.Unix()
	}
	return out
}

type runLeases struct {
	works    *work.Service
	skills   *skills.Service
	sessions *browsersessions.Service
	// begun hears which run a new work is for, before it has or waits for the phone.
	begun func(w *work.Work, run string, req runs.Request)
	// chain names the automation a run belongs to, and leaves says whether its task keeps its app open.
	chain  func(ctx context.Context, req runs.Request) string
	leaves func(ctx context.Context, task string) bool
}

func callerKey(kind, id string) string { return kind + ":" + id }

// Hold takes the run's lease before its worker starts: the skill's apps and the device
// resources its code uses (skills.Lease) on the run's display.
func (r runLeases) Hold(ctx context.Context, req runs.Request, label string) (context.Context, string, func(), error) {
	if r.skills != nil && !req.Draft {
		if err := r.skills.Ready(ctx, req.Caller, req.Ref); err != nil {
			return nil, "", nil, err
		}
	}
	kind := work.KindRun
	if req.TaskID != "" {
		kind = work.KindTask
	}
	w, acquire := req.Work, r.works.Extend
	release, joined := func() {}, false
	if w != nil {
		release, joined = r.works.Borrow(w)
	}
	if !joined {
		var err error
		if w, err = r.works.Begin(kind, callerKey(req.Caller.Kind, req.Caller.ID), label, 0); err != nil {
			return nil, "", nil, err
		}
		if r.chain != nil {
			w.SetChain(r.chain(ctx, req))
		}
		acquire, release = r.works.Acquire, func() { r.works.Finish(w) }
		if r.begun != nil {
			r.begun(w, label, req)
		}
	}
	err := acquire(ctx, w, r.need(ctx, req), runLeaseWait)
	if err != nil {
		release()
		if q, ok := errors.AsType[*work.Queued](err); ok {
			if !joined {
				q.Once()
			}
			if req.TaskID != "" {
				q.Next = ""
			}
			return nil, "", nil, runs.QueueTimeout(req.Display, q)
		}
		return nil, "", nil, err
	}
	if r.sessions == nil {
		return work.With(ctx, w), w.ID, release, nil
	}
	slug, _, _ := strings.Cut(req.Ref, "#")
	ctx, over := r.sessions.Begin(ctx, browsersessions.Maker{Kind: browsersessions.MakerSkill, ID: slug, Name: slug})
	return work.With(ctx, w), w.ID, func() { release(); over() }, nil
}

// shape is the screen the skill declared, for a run that did not choose a display itself. One that goes on after a wait gets
// a new display: the old one may be gone.
func (r runLeases) shape(ctx context.Context, req runs.Request) (slots.Shape, bool) {
	if req.Work != nil || req.Display != 0 && req.ResumeOf == "" {
		return slots.Shape{}, false
	}
	// What is to stay open belongs on the main screen, where the owner finds it.
	if r.leaves != nil && r.leaves(ctx, req.TaskID) {
		return slots.Shape{}, false
	}
	slug, _, err := skills.ParseRef(req.Ref)
	if err != nil {
		return slots.Shape{}, false
	}
	d, ok := r.skills.Geometry(ctx, slug)
	return slots.Shape{Width: d.Width, Height: d.Height, DPI: d.DPI}, ok
}

func (r runLeases) Display(ctx context.Context) (int, bool) {
	w, ok := work.From(ctx)
	if !ok {
		return 0, false
	}
	return r.works.DisplayOf(w)
}

func (r runLeases) need(ctx context.Context, req runs.Request) work.Need {
	n := work.Need{Display: req.Display, DisplaySet: true}
	if r.skills == nil {
		return n
	}
	if s, ok := r.shape(ctx, req); ok {
		n = work.Need{Shape: s}
	}
	apps, res, err := r.skills.Lease(ctx, req.Ref)
	if err != nil {
		return n
	}
	n.Apps = apps
	for _, x := range res {
		n.Resources = append(n.Resources, slots.Resource(x))
	}
	return n
}

type leasedWeb struct {
	inner agenttools.WebContent
	dev   agentDevices
	// asks counts the requests under way, which hold no display.
	asks *atomic.Int32
}

func (l leasedWeb) Pages(ctx context.Context, display *int) ([]agenttools.WebPage, error) {
	n := l.dev.anyDisplay(ctx)
	if display != nil {
		n = *display
	}
	if err := l.dev.lease(ctx, n, "web.pages", nil, nil); err != nil {
		return nil, err
	}
	ps, err := l.inner.Pages(ctx, display)
	if err != nil {
		return nil, err
	}
	private, err := l.private(ctx)
	if err != nil {
		return nil, err
	}
	ps = slices.DeleteFunc(ps, func(p agenttools.WebPage) bool { return l.dev.bundled.page(p) || private[p.Session] })
	l.name(ctx, ps)
	return signin.Value(l.dev.mask, ps), nil
}

// private are the sessions that belong to other runs.
func (l leasedWeb) private(ctx context.Context) (map[string]bool, error) {
	if l.dev.sessions == nil {
		return nil, nil
	}
	return l.dev.sessions.Others(ctx, sessionScope(ctx))
}

// name puts the names agents and the owner use on the sessions the phone knows by another one.
func (l leasedWeb) name(ctx context.Context, ps []agenttools.WebPage) {
	if l.dev.sessions == nil || !slices.ContainsFunc(ps, func(p agenttools.WebPage) bool { return p.Session != "" }) {
		return
	}
	names, _ := l.dev.sessions.Names(ctx)
	for i, p := range ps {
		if p.Session != "" {
			ps[i].Session = cmp.Or(names[p.Session], "unknown")
		}
	}
}

// others refuses a page named by its id when it is the owner's sign-in or of another run's session: an id reaches a page on
// any display.
func (l leasedWeb) others(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	private, err := l.private(ctx)
	if err != nil || len(private) == 0 && !l.dev.bundled.signingIn() {
		return err
	}
	ps, err := l.inner.Pages(ctx, nil)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(ps, func(p agenttools.WebPage) bool { return p.ID == id && private[p.Session] }) {
		return fmt.Errorf("%w: this page is in a browser session that this call does not hold: of another run, or of a work the call did not name", agenttools.ErrDenied)
	}
	if l.dev.bundled.signingIn() && !slices.ContainsFunc(ps, func(p agenttools.WebPage) bool { return p.ID == id && !l.dev.bundled.page(p) }) {
		return fmt.Errorf("%w: %s", agenttools.ErrUnavailable, ownerSigningIn)
	}
	return nil
}

func (l leasedWeb) Page(ctx context.Context, display int, opts agenttools.PageOptions) (agenttools.Page, error) {
	if err := l.dev.lease(ctx, display, "web.page", nil, nil); err != nil {
		return agenttools.Page{}, err
	}
	if err := l.others(ctx, opts.Page); err != nil {
		return agenttools.Page{}, err
	}
	p, err := l.inner.Page(ctx, display, opts)
	if err == nil && opts.Page == "" {
		// A display that was just handed on may still show a page of the run before.
		if err := l.others(ctx, p.ID); err != nil {
			return agenttools.Page{}, err
		}
	}
	return signin.Value(l.dev.mask, p), err
}

func (l leasedWeb) Navigate(ctx context.Context, display int, page, url string) (agenttools.Navigation, error) {
	top, err := l.dev.top(ctx, display, false, true)
	if err != nil {
		return agenttools.Navigation{}, err
	}
	if err := l.dev.leaseAgain(ctx, display, "web.navigate", []string{top}, nil, func() error { return l.dev.ruled(ctx, top) }); err != nil {
		return agenttools.Navigation{}, err
	}
	if page == "" {
		page, err = l.own(ctx, display)
	} else {
		err = l.others(ctx, page)
	}
	if err != nil {
		return agenttools.Navigation{}, err
	}
	return l.inner.Navigate(ctx, display, page, url)
}

// own is the page a navigation without one goes to when a page of another run is still on the display, else nothing.
func (l leasedWeb) own(ctx context.Context, display int) (string, error) {
	private, err := l.private(ctx)
	if err != nil || len(private) == 0 {
		return "", err
	}
	ps, err := l.inner.Pages(ctx, &display)
	if err != nil {
		return "", err
	}
	n := len(ps)
	ps = slices.DeleteFunc(ps, func(p agenttools.WebPage) bool { return private[p.Session] })
	switch {
	case len(ps) == n:
		return "", nil
	case len(ps) == 0:
		return "", fmt.Errorf("%w: only pages of another run are open on display %d", agenttools.ErrNotFound, display)
	}
	return ps[max(0, slices.IndexFunc(ps, func(p agenttools.WebPage) bool { return p.Visible }))].ID, nil
}

// mayBrowse is the owner's word on agents and the browser as an app.
func (l leasedWeb) mayBrowse(ctx context.Context) error {
	if l.dev.policy == nil {
		return nil
	}
	if ok, err := l.dev.policy.AgentsAllowed(ctx, agenttools.Browser); err != nil {
		return l.dev.unsure(ctx, "the owner's rule for Chromium", err)
	} else if !ok {
		return fmt.Errorf("%w: agents may not open Chromium on the phone (Apps settings)", agenttools.ErrDenied)
	}
	return l.dev.may(ctx, agenttools.Browser)
}

// session finds the browser session a call names, or makes it when a page is to be opened. No sessions are wired where
// there is no phone.
func (l leasedWeb) session(ctx context.Context, want agenttools.Session, open bool) (browsersessions.Use, func(error), error) {
	return l.dev.session(ctx, want, open)
}

func (d agentDevices) session(ctx context.Context, want agenttools.Session, open bool) (browsersessions.Use, func(error), error) {
	switch {
	case want.Name == "":
		return browsersessions.Use{}, func(error) {}, nil
	case d.sessions == nil:
		return browsersessions.Use{}, nil, agenttools.ErrUnavailable
	}
	take, act := d.sessions.Ask, "request"
	if open {
		take, act = d.sessions.Open, "page"
	}
	sc := sessionScope(ctx)
	use, done, err := take(ctx, sc, want)
	if w, ok := work.From(ctx); ok && w.ID == sc.ID && w.Ended() {
		d.sessions.End(sc.ID)
	}
	if err != nil {
		return browsersessions.Use{}, nil, err
	}
	return use, func(err error) {
		done(err)
		if w, ok := work.From(ctx); ok && err == nil && d.record != nil {
			d.record(w.ID, "session", map[string]any{"session": use.Name, "for": act})
		}
	}, nil
}

// sessionScope is the run or chat turn of a call, else the lease of an MCP client. A call without either stands alone.
func sessionScope(ctx context.Context) browsersessions.Scope {
	if sc, ok := browsersessions.From(ctx); ok {
		return sc
	}
	w, ok := work.From(ctx)
	if !ok {
		return browsersessions.Scope{By: browsersessions.Maker{Kind: browsersessions.MakerClient}}
	}
	_, id, _ := strings.Cut(w.Owner, ":")
	sc := browsersessions.Scope{By: browsersessions.Maker{Kind: browsersessions.MakerClient, ID: id, Name: w.Label}}
	if w.Idle > 0 {
		sc.ID = w.ID
	}
	return sc
}

type browserFetcher interface {
	Fetch(ctx context.Context, req fetch.BrowserRequest) (fetch.Response, error)
}

// CanFetch says whether a request through the browser is worth a try. It asks the owner nothing.
func (l leasedWeb) CanFetch(ctx context.Context) bool {
	f, ok := l.inner.(interface{ CanFetch(context.Context) bool })
	if !ok || !f.CanFetch(ctx) {
		return false
	}
	if l.dev.policy == nil {
		return true
	}
	allowed, err := l.dev.policy.AgentsAllowed(ctx, agenttools.Browser)
	return err == nil && allowed
}

// Fetch asks with the cookies of the shared session of the phone, or of the one the request names. It takes no display.
func (l leasedWeb) Fetch(ctx context.Context, req fetch.BrowserRequest) (fetch.Response, error) {
	f, ok := l.inner.(browserFetcher)
	if !ok {
		return fetch.Response{}, agenttools.ErrUnavailable
	}
	if err := l.mayBrowse(ctx); err != nil {
		return fetch.Response{}, err
	}
	use, done, err := l.session(ctx, req.Session, false)
	if err != nil {
		return fetch.Response{}, err
	}
	req.Session.Name = use.Profile
	if l.asks != nil {
		l.asks.Add(1)
		defer l.asks.Add(-1)
	}
	res, err := f.Fetch(ctx, req)
	done(err)
	if use.Name != "" && errors.Is(err, fetch.ErrNoSession) {
		err = l.dev.sessions.Gone(ctx, sessionScope(ctx), use.Name)
	}
	return signin.Value(l.dev.mask, res), err
}

func (l leasedWeb) OpenBrowser(ctx context.Context, display int, want agenttools.Session) (string, bool, error) {
	if err := l.mayBrowse(ctx); err != nil {
		return "", false, err
	}
	top, err := l.dev.top(ctx, display, false, true)
	if err != nil {
		return "", false, err
	}
	if err := l.dev.leaseAgain(ctx, display, "web.open", []string{top, agenttools.Browser}, nil, func() error { return l.dev.ruled(ctx, top, agenttools.Browser) }); err != nil {
		return "", false, err
	}
	use, done, err := l.session(ctx, want, true)
	if err != nil {
		return "", false, err
	}
	want.Name = use.Profile
	page, opened, err := l.inner.OpenBrowser(ctx, display, want)
	done(err)
	return page, opened, err
}

type leasedLogs struct {
	inner agenttools.Logs
	dev   agentDevices
}

func (l leasedLogs) Read(ctx context.Context, q agenttools.LogQuery) (agenttools.LogResult, error) {
	var apps []string
	if q.Package != "" {
		if !agenttools.ValidPackage(q.Package) {
			return agenttools.LogResult{}, agenttools.ErrInvalid
		}
		apps = []string{deviceapi.FormatAppTarget(q.Package, q.Profile)}
	}
	if err := l.dev.lease(ctx, l.dev.anyDisplay(ctx), "logs", apps, nil); err != nil {
		return agenttools.LogResult{}, err
	}
	r, err := l.inner.Read(ctx, q)
	return signin.Value(l.dev.mask, r), err
}
