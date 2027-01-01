package helper

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/pipe"
	apprun "github.com/popcan-app/popcan/internal/serverapps/run"
)

const (
	maxDoors  = 1024
	doorWait  = 20 * time.Second
	eraseAsk  = 2 * time.Second
	eraseWait = 5 * time.Minute
	// maxLogs leaves room for the rest of the answer.
	maxLogs = wire.MaxAnswer - 64<<10
)

// Apps runs server apps on this machine. They go on when the helper ends, and Run takes them up again.
type Apps interface {
	apprun.Runtime
	Run(ctx context.Context)
	Dial(ctx context.Context, app, service string, port int) (net.Conn, error)
	// Here says that the engine may be used now, Known that something of an app may be on this machine.
	Here() bool
	Known() bool
	// Belong comes before Run, with what the main machine calls this one. Apps of an earlier bond never run again.
	Belong(machine string) error
	Room(ctx context.Context) (memory, disk int64)
}

func (h *Helper) app(ctx context.Context, e *entry, a wire.App) (any, error) {
	r, placement := h.o.Apps, e.Order.Placement
	if r == nil {
		return nil, apprun.ErrUnavailable
	}
	switch e.Order.Kind {
	case wire.AppCarry, wire.AppCarryEnd:
		return nil, h.carryApp(ctx, e, a)
	case wire.AppSave, wire.AppBring, wire.AppSwap, wire.AppDrop, wire.AppSettle:
		return h.appCopies(ctx, e, a)
	case wire.AppPull:
		return nil, r.Pull(ctx, a.Images, func(f devices.Fetched) { h.said(e, f) })
	case wire.AppFile:
		return nil, r.PutFile(ctx, a.App, a.Sum, a.Content)
	case wire.AppData:
		d, err := apprun.DataOf(r)
		if err != nil {
			return nil, err
		}
		return d.Data(ctx, a.App, placement, *a.Order)
	case wire.AppPrepare:
		return nil, r.Prepare(ctx, *a.Slot)
	case wire.AppStart:
		return nil, r.Start(ctx, a.App, placement, a.Trial)
	case wire.AppConfirm:
		return nil, r.Confirm(ctx, a.App, placement)
	case wire.AppStop:
		return nil, r.Stop(ctx, a.App, placement)
	case wire.AppRemove:
		return nil, r.Remove(ctx, a.App, placement, a.Data)
	case wire.AppDump:
		return nil, r.Dump(ctx, a.App, placement, *a.Database)
	case wire.AppDo:
		return r.Do(ctx, a.App, placement, *a.Command)
	case wire.AppSweep:
		return nil, r.Sweep(ctx, a.Images)
	case wire.AppErase:
		return nil, r.Erase(ctx)
	}
	return nil, wire.ErrMessage
}

func (h *Helper) askApps(ctx context.Context, q wire.Question) (any, error) {
	if h.o.Apps == nil {
		return nil, apprun.ErrUnavailable
	}
	if q.Kind == wire.AskAppPlan {
		p, ok := h.o.Apps.(AppPlans)
		if !ok {
			return nil, errors.ErrUnsupported
		}
		return p.Plan(ctx, q.App)
	}
	if q.Kind == wire.AskAppFiles {
		return h.o.Apps.MissingFiles(ctx, q.App, q.Sums)
	}
	if q.Kind == wire.AskApps {
		return h.o.Apps.State(ctx)
	}
	l := q.Logs
	if l == nil {
		return nil, wire.ErrMessage
	}
	lines, err := h.o.Apps.Logs(ctx, l.App, l.Service, l.Since, l.Most)
	return newest(lines), err
}

// newest are the last lines that fit into one answer.
func newest(lines []apprun.Line) []apprun.Line {
	size := 0
	for i, line := range slices.Backward(lines) {
		b, err := json.Marshal(line)
		if size += len(b) + 1; err != nil || size > maxLogs {
			return lines[i+1:]
		}
	}
	return lines
}

// dialApp reads from c which app the main machine means. Only what the app opened for its page can be reached.
func (h *Helper) dialApp(ctx context.Context, c net.Conn) (net.Conn, error) {
	ctx, stop := context.WithTimeout(ctx, doorWait)
	defer stop()
	_ = c.SetDeadline(time.Now().Add(doorWait))
	line, err := pipe.Line(c)
	if err != nil {
		return nil, err
	}
	to, err := wire.ParseAppPort(line)
	if h.o.Apps == nil {
		err = apprun.ErrUnavailable
	}
	var up net.Conn
	if err == nil {
		up, err = h.o.Apps.Dial(ctx, to.App, to.Service, to.Port)
	}
	word := byte(pipe.Yes)
	if err != nil {
		word = pipe.No
	}
	if _, werr := c.Write([]byte{word}); werr != nil && err == nil {
		_ = up.Close()
		return nil, werr
	}
	_ = c.SetDeadline(time.Time{})
	return up, err
}

// endApps stops the apps and with data erases them. An engine that is off comes for that once more.
func (h *Helper) endApps(ctx context.Context, data bool) error {
	r := h.o.Apps
	if r == nil {
		return h.o.AppsLost
	}
	if !r.Known() && !r.Here() {
		return nil
	}
	if !data {
		if !r.Here() {
			return nil
		}
		list, err := r.State(ctx)
		if err != nil {
			return err
		}
		for _, a := range list {
			if err := r.Stop(ctx, a.App, a.Placement); err != nil && !errors.Is(err, apprun.ErrNotFound) {
				return err
			}
		}
		return nil
	}
	ctx, stop := context.WithTimeout(ctx, eraseWait)
	defer stop()
	if err := files(h.o.Wishes).put(wishApps, []byte("on\n")); err != nil {
		return err
	}
	t := time.NewTicker(eraseAsk)
	defer t.Stop()
	for {
		err := apprun.ErrUnavailable
		if r.Here() {
			err = r.Erase(ctx)
		}
		if !errors.Is(err, apprun.ErrUnavailable) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-t.C:
		}
	}
}
