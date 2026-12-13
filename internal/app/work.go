package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/digest"
	"github.com/popcan-app/popcan/internal/runs"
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
	trace.Register(a.API, a.Traces)
	record := func(wk, kind string, data any) {
		_ = a.Traces.Add(context.WithoutCancel(ctx), wk, kind, data, nil)
	}
	a.Works = work.New(work.Options{
		Slots:  a.Slots,
		Now:    time.Now,
		Record: record,
		Ended: func(device, wk string) {
			if a.Network != nil {
				a.Network.LeaseEnded(device, wk)
			}
		},
	})
	work.Register(a.API, a.Works)
	if a.Network != nil {
		a.Network.Holds = func(device, pkg, lease string) bool { return a.Works.HolderOf(device, pkg) == lease }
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
	r := map[string]any{"flow": f.ID, "device": f.Device, "package": f.Package, "host": f.Host, "method": f.Method, "status": f.Status, "decrypted": f.Decrypted, "reqSize": f.ReqSize, "respSize": f.RespSize}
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
	if a.Works == nil {
		return ctx, func() {}
	}
	if a.Agents.Repairs != nil {
		if w, ok := a.Agents.Repairs.WorkFor(c.ID); ok {
			return work.With(ctx, w), func() {}
		}
	}
	kind := work.KindChat
	if c.Source == agent.SourceTask {
		kind = work.KindTask
	}
	w, err := a.Works.Begin(kind, callerKey("agent", agent.CallerID), c.Title, 0)
	if err != nil {
		return ctx, func() {}
	}
	if m, ok := digest.ParseMode(c.Observe); ok {
		digest.Of(w).SetMode(m)
	}
	wctx := work.WithTurn(ctx, w)
	return wctx, func() {
		if cur, ok := work.From(wctx); ok {
			a.Works.Finish(cur)
		}
	}
}

type runLeases struct {
	works  *work.Service
	skills *skills.Service
}

func callerKey(kind, id string) string { return kind + ":" + id }

// Hold takes the run's lease before its worker starts: the skill's apps and the device
// resources its code uses (skills.Lease) on the run's display.
func (r runLeases) Hold(ctx context.Context, req runs.Request, label string) (context.Context, string, func(), error) {
	if r.skills != nil && !req.Draft {
		if err := r.skills.Ready(ctx, req.Caller, req.Ref, req.Device); err != nil {
			return nil, "", nil, err
		}
	}
	kind := work.KindRun
	if req.TaskID != "" {
		kind = work.KindTask
	}
	w, acquire := req.Work, r.works.Extend
	release, ok := func() {}, false
	if w != nil {
		release, ok = r.works.Borrow(w)
	}
	if !ok {
		var err error
		if w, err = r.works.Begin(kind, callerKey(req.Caller.Kind, req.Caller.ID), label, 0); err != nil {
			return nil, "", nil, err
		}
		acquire, release = r.works.Acquire, func() { r.works.End(w) }
	}
	var err error
	if req.Device != "" {
		err = acquire(ctx, w, work.Need{Devices: []work.DeviceNeed{r.need(ctx, req)}}, runLeaseWait)
	}
	if err != nil {
		release()
		if q, ok := errors.AsType[*work.Queued](err); ok {
			return nil, "", nil, runs.QueueTimeout(req.Device, req.Display, q)
		}
		return nil, "", nil, err
	}
	return work.With(ctx, w), w.ID, release, nil
}

func (r runLeases) need(ctx context.Context, req runs.Request) work.DeviceNeed {
	d := work.DeviceNeed{Device: req.Device, Display: req.Display}
	if r.skills == nil {
		return d
	}
	apps, res, err := r.skills.Lease(ctx, req.Ref)
	if err != nil {
		return d
	}
	d.Apps = apps
	for _, x := range res {
		d.Resources = append(d.Resources, slots.Resource(x))
	}
	return d
}

type leasedWeb struct {
	inner agenttools.WebContent
	dev   agentDevices
}

func (l leasedWeb) Pages(ctx context.Context, id string, display *int) ([]agenttools.WebPage, error) {
	n := l.dev.anyDisplay(ctx, id)
	if display != nil {
		n = *display
	}
	if err := l.dev.lease(ctx, id, n, "web.pages", nil, nil); err != nil {
		return nil, err
	}
	return l.inner.Pages(ctx, id, display)
}

func (l leasedWeb) Page(ctx context.Context, id string, display int, opts agenttools.PageOptions) (agenttools.Page, error) {
	if err := l.dev.lease(ctx, id, display, "web.page", nil, nil); err != nil {
		return agenttools.Page{}, err
	}
	return l.inner.Page(ctx, id, display, opts)
}

func (l leasedWeb) Navigate(ctx context.Context, id string, display int, page, url string) (agenttools.Navigation, error) {
	top, err := l.dev.top(ctx, id, display, false, true)
	if err != nil {
		return agenttools.Navigation{}, err
	}
	if err := l.dev.lease(ctx, id, display, "web.navigate", []string{top}, nil); err != nil {
		return agenttools.Navigation{}, err
	}
	return l.inner.Navigate(ctx, id, display, page, url)
}

func (l leasedWeb) OpenBrowser(ctx context.Context, id string, display int) (string, error) {
	if l.dev.policy != nil {
		if ok, err := l.dev.policy.AgentsAllowed(ctx, id, agenttools.Browser); err != nil || !ok {
			return "", fmt.Errorf("%w: agents may not open Chromium on this device (Apps settings)", agenttools.ErrDenied)
		}
	}
	top, err := l.dev.top(ctx, id, display, false, true)
	if err != nil {
		return "", err
	}
	if err := l.dev.lease(ctx, id, display, "web.open", []string{top, agenttools.Browser}, nil); err != nil {
		return "", err
	}
	return l.inner.OpenBrowser(ctx, id, display)
}

type leasedLogs struct {
	inner agenttools.Logs
	dev   agentDevices
}

func (l leasedLogs) Read(ctx context.Context, id string, q agenttools.LogQuery) (agenttools.LogResult, error) {
	var apps []string
	if q.Package != "" {
		if !agenttools.ValidPackage(q.Package) {
			return agenttools.LogResult{}, agenttools.ErrInvalid
		}
		apps = []string{q.Package}
	}
	if err := l.dev.lease(ctx, id, l.dev.anyDisplay(ctx, id), "logs", apps, nil); err != nil {
		return agenttools.LogResult{}, err
	}
	return l.inner.Read(ctx, id, q)
}
