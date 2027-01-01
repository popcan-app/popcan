package app

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"strconv"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/care"
	"github.com/popcan-app/popcan/internal/objects/desk"
	"github.com/popcan-app/popcan/internal/objects/files"
	appgate "github.com/popcan-app/popcan/internal/objects/gate"
	"github.com/popcan-app/popcan/internal/objects/move"
	"github.com/popcan-app/popcan/internal/objects/objectsapi"
	"github.com/popcan-app/popcan/internal/objects/s3"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/shell"
)

// objectsSide is the storages, buckets and moves of server apps. Tests set built before Build.
type objectsSide struct {
	built bool
	desk  *desk.Desk
	gate  objects.Gate
	files objects.FileService
	mover *move.Mover
	care  *care.Care
	// inward takes what apps open to Popcan.
	inward objects.Inwards
}

// makeObjects makes the parts before the engine and the manager of the apps, which both need them.
func (a *App) makeObjects(g serverAppGround) {
	o := &a.objects
	if o.built = o.built || objects.Built; !o.built {
		return
	}
	inBackups := func(address, bucket string) bool {
		return a.watch.places != nil && a.watch.places.HasBucket(address, bucket)
	}
	d := desk.New(desk.Options{
		Store: a.Store, Secrets: stash.New(a.Surfaces.Stash), Runtimes: g.runtimes, Log: a.Log,
		Client: func(s objects.Storage, dial func(context.Context) (net.Conn, error)) objects.Client {
			return s3.New(s3.Options{Address: s.Address, Region: s.Region, Key: s.AccessKey, Secret: s.Secret, Dial: dial, Log: a.Log})
		},
		Title: func(ctx context.Context, app string) string {
			if id, away := spec.AwayIn(app); away {
				if row, err := a.Store.Q.ServerAppAwayGet(ctx, id); err == nil {
					return row.Title
				}
				return ""
			}
			if row, err := a.Store.Q.ServerAppGet(ctx, app); err == nil && row.Title != "" {
				return row.Title
			}
			return app
		},
		Dial: func(ctx context.Context, machine, app, service string, port int) (net.Conn, error) {
			if machine != "" || g.dialer == nil {
				return nil, objects.ErrUnsupported
			}
			return g.dialer.Dial(ctx, app, service, port)
		},
		Room:  g.roomOn,
		Disks: a.Disks.Rooms,
		DiskName: func(ctx context.Context, disk string) string {
			row, err := a.Store.Q.DiskGet(ctx, disk)
			if err != nil {
				return ""
			}
			return row.Name
		},
		InBackups: inBackups,
		Backed: func(ctx context.Context, bucket, disk string) (objects.BucketBackup, objects.Warning) {
			return a.objects.care.Backed(ctx, bucket, disk)
		},
		New:   a.newBucketWarning,
		Gone:  func(ctx context.Context, bucket string) { a.objects.care.Forget(ctx, bucket) },
		Moves: func() objects.MoveService { return a.objects.mover },
		Gate:  func() objects.Gate { return a.objects.gate },
	})
	o.desk = d
	o.gate = appgate.New(appgate.Options{Table: d, Storages: d, Dialer: d, Clients: d, Log: a.Log})
	o.files = files.New(files.Options{Gate: o.gate})
	o.mover = move.New(move.Options{
		Store: a.Store, Gate: o.gate, Clients: d, Storages: d, Desk: d, Dir: filepath.Join(a.Config.DataDir, dirMoves), Changed: d.Reread, Flush: d.Flush, Now: time.Now, Log: a.Log,
		Free: func(ctx context.Context, storage string) int64 {
			c, err := d.Card(ctx, storage)
			if err != nil {
				return 0
			}
			return c.Free
		},
		Room: func() int64 {
			free, err := a.diskFree()
			if err != nil {
				return 0
			}
			return free
		},
		InBackups: inBackups,
	})
	o.care = a.makeCare(g, d)
	apps := appgate.NewInward(o.gate, inwardHosts, a.Log)
	a.closers = append(a.closers, apps.Close)
	o.inward = objects.Inwards{spec.WayStorage: apps}
}

// roomOn asks the runtime of the apps about every disk but the one the server starts from, since that looks at the disk itself.
func (g serverAppGround) roomOn(ctx context.Context, machine, disk string) (free, total int64, err error) {
	if disk == "" {
		free, total = g.disk(ctx, machine)
		return free, total, nil
	}
	rt, err := g.runtimes.Apps(ctx, machine)
	if err != nil {
		return 0, 0, errors.Join(objects.ErrAway, err)
	}
	r, err := run.RoomOf(ctx, rt, disk)
	switch {
	case errors.Is(err, run.ErrAway):
		return 0, 0, errors.Join(objects.ErrDiskAway, err)
	case errors.Is(err, errors.ErrUnsupported):
		return 0, 0, errors.Join(objects.ErrUnsupported, err)
	case err != nil:
		return 0, 0, errors.Join(objects.ErrAway, err)
	}
	return max(r.Free, 0), r.All, nil
}

// dirMoves has the list of names of each move that runs or can go back. It is in no backup.
const dirMoves = "moves"

// inwardHosts are the addresses an app may sign for.
func inwardHosts() []string {
	out := []string{}
	for _, w := range spec.AllWays() {
		if w.Name == spec.WayStorage {
			out = append(out, net.JoinHostPort(spec.PopcanHost, strconv.Itoa(w.Port)))
		}
	}
	return out
}

func (o *objectsSide) hasBucket(address, bucket string) bool {
	return o.desk != nil && o.desk.HasBucket(address, bucket)
}

func (o *objectsSide) services() objects.Services {
	if !o.built {
		return objects.Services{}
	}
	return objects.Services{Storages: o.desk, Buckets: o.desk, Files: o.files, Moves: o.mover}
}

// run looks after the storages while server apps are on.
func (o *objectsSide) run(ctx context.Context) {
	ended := make(chan struct{}, 2)
	for _, work := range []func(context.Context){o.mover.Run, o.care.Run} {
		go func() { work(ctx); ended <- struct{}{} }()
	}
	o.desk.Run(ctx)
	<-ended
	<-ended
}

func (a *App) wireObjects() {
	objectsapi.Register(a.API, a.objects.services(), a.serverAppsOn, a.recentOwner)
	a.Shell.Add(shell.SourceFunc(func(ctx context.Context, s *shell.Status) {
		s.Storage = a.objects.built && a.serverAppsOn(ctx)
	}))
}
