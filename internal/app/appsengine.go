package app

import (
	"cmp"
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/calls"
	appdoor "github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/machines/copies"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/run/podman"
	"github.com/popcan-app/popcan/internal/textcap"
)

// appsEngine is the engine for server apps on this machine. Until the part is on for the first time there is none.
type appsEngine struct {
	a      *App
	events chan podman.Event
	// resets has one value after the server was erased.
	resets chan struct{}
	// restarts has one value when the engine should be restarted.
	restarts chan struct{}
	// open answers what erases the apps, the engine itself when it is nil.
	open func(ctx context.Context) (appsEraser, error)
	// wishing is held while root is told.
	wishing sync.Mutex
	mu      sync.Mutex
	rt      *podman.Runtime
	// inward takes what apps open to Popcan. It is set before the engine is asked for, and without it no app reaches Popcan.
	inward objects.Inward
	// way leads the copies of the apps here to the door of the backups.
	way *copies.Local
	// erasing is true from a reset until nothing of the apps is left.
	erasing bool
	// comes is until when an engine that was just asked for is waited for.
	comes time.Time
	// began is when it was asked for, zero once it answered.
	began time.Time
}

type appsEraser interface {
	Here() bool
	Erase(ctx context.Context) error
}

const (
	eraseEvery = 2 * time.Second
	eraseTell  = 10 * time.Minute
	againEvery = 10 * time.Second
	// goneWithin is how long root may take to end an engine that is restarted.
	goneWithin = 2 * time.Minute
	// comesWithin is how long the engine may take to come after the part was turned on, or with the server.
	comesWithin = time.Minute
	comesLook   = 250 * time.Millisecond
	// startsWithin is how long the first start of the engine may take on a slow disk before something is wrong.
	startsWithin = 15 * time.Minute
)

func newAppsEngine(a *App) *appsEngine {
	return &appsEngine{a: a, events: make(chan podman.Event, 16), resets: make(chan struct{}, 1), restarts: make(chan struct{}, 1), way: copies.NewLocal()}
}

func (e *appsEngine) eraseFile() string { return filepath.Join(e.a.Config.DataDir, "apps.erase") }

func (e *appsEngine) runtime() *podman.Runtime {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.erasing {
		return nil
	}
	return e.rt
}

// reset asks for the end of every app with its data and images. The file outlives a restart of the server.
func (e *appsEngine) reset() error {
	if _, err := os.Stat(filepath.Join(wishesDir(e.a.Config), "apps")); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if err := os.WriteFile(e.eraseFile(), nil, 0o600); err != nil {
		return err
	}
	e.mu.Lock()
	e.erasing = true
	e.mu.Unlock()
	select {
	case e.resets <- struct{}{}:
	default:
	}
	return nil
}

// erase waits for the engine as long as it takes, since an app of the former owner would go on otherwise.
func (e *appsEngine) erase(ctx context.Context) {
	if _, err := os.Stat(e.eraseFile()); err != nil {
		return
	}
	e.mu.Lock()
	e.erasing = true
	e.mu.Unlock()
	e.wish(ctx, true)
	t := time.NewTicker(eraseEvery)
	defer t.Stop()
	var told time.Time
	for {
		err := e.eraseOnce(ctx)
		if err == nil {
			break
		}
		if ctx.Err() == nil && time.Since(told) >= eraseTell {
			told = time.Now()
			e.a.Log.Warn("the server apps are not erased yet", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
	if err := os.Remove(e.eraseFile()); err != nil {
		e.a.Log.Error("the server apps are erased again at the next start", "err", err)
	}
	e.mu.Lock()
	e.erasing = false
	e.mu.Unlock()
	e.a.Log.Info("the server apps, their data and images are erased")
}

func (e *appsEngine) eraseOnce(ctx context.Context) error {
	e.mu.Lock()
	open := e.open
	e.mu.Unlock()
	if open == nil {
		open = func(ctx context.Context) (appsEraser, error) { return e.engine(ctx) }
	}
	x, err := open(ctx)
	if err != nil {
		return err
	}
	if !x.Here() {
		return run.ErrUnavailable
	}
	return x.Erase(ctx)
}

func (e *appsEngine) Apps(ctx context.Context, machine string) (run.Runtime, error) {
	if machine != "" {
		return e.a.farApps(ctx, machine)
	}
	if api.RequestFrom(ctx).Host == "" {
		e.await(ctx)
	}
	e.starting(ctx)
	if rt := e.runtime(); rt != nil {
		return rt, nil
	}
	return nil, serverapps.ErrUnavailable
}

func (e *appsEngine) coming() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.began = time.Now()
	e.comes = e.began.Add(comesWithin)
}

// starting says that the engine was asked for and has not answered since.
func (e *appsEngine) starting(ctx context.Context) bool {
	rt := e.runtime()
	here := rt != nil && rt.Here()
	e.mu.Lock()
	defer e.mu.Unlock()
	if here {
		e.began = time.Time{}
	}
	return !e.began.IsZero() && time.Since(e.began) < startsWithin && e.a.serverAppsOn(ctx)
}

// await gives an engine that is on its way the time to come, so that a job begun at once does not call it away. Nobody at
// the panel waits here.
func (e *appsEngine) await(ctx context.Context) {
	t := time.NewTicker(cmp.Or(e.a.serverSide.retry, comesLook))
	defer t.Stop()
	for {
		e.mu.Lock()
		rt, waits := e.rt, !e.erasing && time.Now().Before(e.comes)
		e.mu.Unlock()
		if !waits || rt != nil && rt.Here() || !e.a.serverAppsOn(ctx) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (e *appsEngine) room(ctx context.Context, machine string) serverapps.ServerAppRoom {
	if machine != "" {
		return e.a.farRoom(ctx, machine)
	}
	rt := e.runtime()
	if rt == nil {
		return serverapps.ServerAppRoom{}
	}
	memory, disk := rt.Room(ctx)
	return serverapps.ServerAppRoom{Memory: memory, Disk: disk}
}

func (e *appsEngine) disk(ctx context.Context, machine string) (free, total int64) {
	if rt := e.runtime(); rt != nil && machine == "" {
		return rt.Disk(ctx)
	}
	return 0, 0
}

func (e *appsEngine) Dial(ctx context.Context, app, service string, port int) (net.Conn, error) {
	if row, err := e.a.Store.Q.ServerAppGet(ctx, app); err == nil && row.Machine != "" {
		return e.a.dialFarApp(ctx, row.Machine, wire.AppPort{App: app, Service: service, Port: port})
	}
	rt := e.runtime()
	if rt == nil || !rt.Here() {
		return nil, appdoor.ErrAway
	}
	return rt.Dial(ctx, app, service, port)
}

// run asks root for the engine while the part is on. When the server ends the apps go on.
func (e *appsEngine) run(ctx context.Context) {
	e.coming()
	for ctx.Err() == nil {
		if e.erase(ctx); ctx.Err() != nil {
			return
		}
		if _, err := os.Stat(filepath.Join(wishesDir(e.a.Config), "apps")); err == nil && !e.a.serverAppsOn(context.WithoutCancel(ctx)) {
			e.wish(ctx, false)
		}
		at, stop := context.WithCancel(ctx)
		gone := make(chan struct{})
		go func() {
			defer close(gone)
			defer stop()
			select {
			case <-e.resets:
			case <-at.Done():
			}
		}()
		e.a.whileServerApps(at, func(ctx context.Context) {
			told := make(chan struct{})
			go func() {
				defer close(told)
				e.wish(ctx, true)
			}()
			e.serve(ctx)
			<-told
			if !e.a.serverAppsOn(context.WithoutCancel(ctx)) {
				e.wish(at, false)
			}
		})
		stop()
		<-gone
	}
}

// addressed tells root of another public address of the machine, which the apps must not reach.
func (e *appsEngine) addressed(ctx context.Context) {
	e.wishing.Lock()
	defer e.wishing.Unlock()
	if _, err := os.Stat(filepath.Join(wishesDir(e.a.Config), "apps")); err == nil && e.a.serverAppsOn(ctx) {
		if err := e.tellRoot(true); err != nil {
			e.a.Log.Error("the machine was not told about its new address", "err", err)
		}
	}
}

// wish tells root whether the engine should run, again and again while that cannot be written.
func (e *appsEngine) wish(ctx context.Context, on bool) {
	for told := false; ; told = true {
		e.wishing.Lock()
		err := e.tellRoot(on)
		e.wishing.Unlock()
		if err != nil && !told {
			e.a.Log.Error("the machine was not told about the engine for server apps", "err", err)
		}
		if err == nil || !e.a.serverSide.again(ctx) || !on && e.a.serverAppsOn(ctx) {
			return
		}
	}
}

// again waits a while and is false when ctx ended.
func (s *serverSide) again(ctx context.Context) bool {
	t := time.NewTimer(cmp.Or(s.retry, againEvery))
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// again orders a restart of the engine of this machine. Another machine has its own.
func (e *appsEngine) again(_ context.Context, machine string) error {
	if machine != "" {
		return errors.ErrUnsupported
	}
	select {
	case e.restarts <- struct{}{}:
	default:
	}
	return nil
}

func (e *appsEngine) restart(ctx context.Context, here func() bool) {
	e.wish(ctx, false)
	within, stop := context.WithTimeout(ctx, goneWithin)
	defer stop()
	t := time.NewTicker(cmp.Or(e.a.serverSide.retry, time.Second))
	defer t.Stop()
	for here() && within.Err() == nil {
		select {
		case <-within.Done():
		case <-t.C:
		}
	}
	if ctx.Err() == nil {
		e.wish(ctx, true)
	}
}

func (e *appsEngine) tellRoot(on bool) error {
	w := wire.Wants{Apps: on}
	if at, err := netip.ParseAddr(e.a.Settings.Get(context.Background(), calls.KeyPublic)); err == nil {
		w.Public = []netip.Addr{at}
	}
	return helper.Wish(wishesDir(e.a.Config), w)
}

// engine makes the runtime with the first call.
func (e *appsEngine) engine(ctx context.Context) (*podman.Runtime, error) {
	e.mu.Lock()
	rt := e.rt
	e.mu.Unlock()
	if rt != nil {
		return rt, nil
	}
	c := e.a.engineConfig()(ctx)
	rt, err := podman.New(podman.Config{
		Dir: machineDir(e.a.Config), Image: podman.Own(engine.New(c.Socket), c.Self), Log: e.a.Log, Restic: resticBy, Backups: e.way.Dial,
		Said: func(v podman.Event) {
			select {
			case e.events <- v:
			default:
			}
		},
		Inward: e.inward, Disks: disksForApps(e.a.diskFiles),
	})
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	e.rt = rt
	e.mu.Unlock()
	return rt, nil
}

func (e *appsEngine) serve(ctx context.Context) {
	rt, err := e.engine(ctx)
	if err != nil {
		e.a.Log.Error("the engine for server apps cannot be used", "err", err)
	}
	for err != nil {
		if !e.a.serverSide.again(ctx) {
			return
		}
		rt, err = e.engine(ctx)
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		rt.Run(ctx)
	}()
	select {
	case <-e.restarts:
		// It was ordered for an engine that is off since.
	default:
	}
	for {
		select {
		case <-ended:
			return
		case v := <-e.events:
			e.tell(ctx, v)
		case <-e.restarts:
			e.restart(ctx, rt.Here)
		}
	}
}

// tell is about the machine alone: what ends an app the service finds by itself.
func (e *appsEngine) tell(ctx context.Context, v podman.Event) {
	m := inbox.Message{Kind: inbox.KindInfo, Source: "system", Sender: "Server apps", SenderKey: "server-apps:disk", Push: inbox.PushFailure}
	switch v.Code {
	case podman.DiskLow:
		m.Title = "The disk for your server apps is getting full"
		m.Body = "No app can be installed or changed until there is room. If it gets worse, Popcan stops the app that grows most."
	case podman.LocksLow:
		m.SenderKey = "server-apps:locks"
		m.Title = "Your server apps leave a lot behind"
		m.Body = "Parts of them keep files outside their folders, and each change leaves more. Everything still works, but in some time no app would start any more. Remove apps you do not need, together with their data."
		if title := e.titleOf(ctx, v.App); title != "" {
			m.Body += " The most is from " + title + ". Its files outside its folders are in no copy, so save what you need from it before."
		}
	default:
		return
	}
	if _, err := e.a.Surfaces.Inbox.Post(ctx, m); err != nil {
		e.a.Log.Warn("the owner was not told about the machine of the server apps", "code", string(v.Code), "err", err)
	}
}

func (e *appsEngine) titleOf(ctx context.Context, app string) string {
	if app == "" {
		return ""
	}
	row, err := e.a.Store.Q.ServerAppGet(ctx, app)
	if err != nil || row.Title == "" {
		return textcap.Quote(app, 80)
	}
	return textcap.Quote(row.Title, 80)
}
