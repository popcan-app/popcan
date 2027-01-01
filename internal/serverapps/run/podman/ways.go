package podman

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"

	"github.com/popcan-app/popcan/internal/serverapps/pipe"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	waysDir    = "/run/popcan-in"
	waysSocket = "in"
	// waysMost is how many connections one app has open to Popcan at once.
	waysMost = 256
	// firstOpenPort is where ports begin that a program without rights may listen on.
	firstOpenPort = 1024
)

// piped says that a plan needs the container in its network that joins it with Popcan.
func piped(p spec.Plan) bool { return p.Web != nil || len(p.Ways()) > 0 }

// way is the socket through which one app reaches Popcan. The folder it lies in says which app that is.
type way struct {
	l     net.Listener
	stop  context.CancelFunc
	names atomic.Pointer[[]string]
}

func (w *way) close() {
	w.stop()
	_ = w.l.Close()
}

type ways struct {
	mu   sync.Mutex
	open map[string]*way
}

func (r *Runtime) waysOf(app string) string { return filepath.Join(r.c.Ways, app) }

// makeWays makes the folder the pipe mounts. The one above belongs to this process and gives it its group.
func (r *Runtime) makeWays(p spec.Plan) error {
	if len(p.Ways()) == 0 {
		return nil
	}
	if r.c.Inward == nil {
		return run.ErrInvalid
	}
	if err := os.Mkdir(r.waysOf(p.App), 0o750); err != nil && !errors.Is(err, fs.ErrExist) {
		r.log.Error("a server app gets no way to Popcan", "app", p.App, "err", err)
		return wayErr(err)
	}
	return nil
}

// wayErr tells what passes from what only the setup of the machine mends.
func wayErr(err error) error {
	switch {
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
		return run.ErrDisk
	case errors.Is(err, syscall.EMFILE), errors.Is(err, syscall.ENFILE), errors.Is(err, syscall.ENOBUFS), errors.Is(err, syscall.ENOMEM):
		return run.ErrUnavailable
	}
	return run.ErrHost
}

// openWays listens for what the app of the plan opens to Popcan. It can be repeated.
func (r *Runtime) openWays(p spec.Plan) error {
	names := []string{}
	for _, w := range p.Ways() {
		names = append(names, w.Name)
	}
	if len(names) == 0 {
		r.closeWays(p.App)
		return nil
	}
	if err := r.makeWays(p); err != nil {
		return err
	}
	at := filepath.Join(r.waysOf(p.App), waysSocket)
	r.ways.mu.Lock()
	defer r.ways.mu.Unlock()
	if w := r.ways.open[p.App]; w != nil {
		if _, err := os.Lstat(at); err == nil {
			w.names.Store(&names)
			return nil
		}
		w.close()
	}
	l, err := listenWays(at)
	if err != nil {
		r.log.Error("a server app cannot reach Popcan", "app", p.App, "err", err)
		return wayErr(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	w := &way{l: l, stop: stop}
	w.names.Store(&names)
	if r.ways.open == nil {
		r.ways.open = map[string]*way{}
	}
	r.ways.open[p.App] = w
	go r.takeIn(ctx, p.App, w)
	return nil
}

// listenWays lets the group in only after the socket is there: the umask is that of the whole server.
func listenWays(at string) (net.Listener, error) {
	if err := os.Remove(at); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", at)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(at, 0o660); err != nil { //nolint:gosec // the pipe comes in by the group
		_ = l.Close()
		return nil, err
	}
	return l, nil
}

func (r *Runtime) closeWays(app string) {
	r.ways.mu.Lock()
	defer r.ways.mu.Unlock()
	if w := r.ways.open[app]; w != nil {
		w.close()
		delete(r.ways.open, app)
	}
}

func (r *Runtime) closeAllWays() {
	r.ways.mu.Lock()
	defer r.ways.mu.Unlock()
	for _, w := range r.ways.open {
		w.close()
	}
	clear(r.ways.open)
}

// dropWays is only for an app without a pipe: one that runs does not see a new folder of the same name.
func (r *Runtime) dropWays(app string) {
	r.closeWays(app)
	if err := os.RemoveAll(r.waysOf(app)); err != nil {
		r.log.Warn("the way of a server app to Popcan was not removed", "app", app, "err", err)
	}
}

func (r *Runtime) takeIn(ctx context.Context, app string, w *way) {
	places := make(chan struct{}, waysMost)
	for {
		c, err := w.l.Accept()
		if err != nil {
			if ctx.Err() == nil {
				r.log.Error("a server app does not reach Popcan any more", "app", app, "err", err)
				r.closeWay(app, w)
			}
			return
		}
		u, ok := c.(*net.UnixConn)
		if !ok || !comesFrom(u, r.c.Owner) {
			_ = c.Close()
			continue
		}
		select {
		case places <- struct{}{}:
			in := &inward{UnixConn: u, free: func() { <-places }}
			in.end = context.AfterFunc(ctx, func() { _ = in.Close() })
			go func() {
				pipe.Bound(u)
				if service, ok := pipe.Answer(in, *w.names.Load()); ok {
					r.c.Inward.Take(ctx, app, service, in)
				}
			}()
		default:
			_ = c.Close()
		}
	}
}

func (r *Runtime) closeWay(app string, w *way) {
	r.ways.mu.Lock()
	defer r.ways.mu.Unlock()
	w.close()
	if r.ways.open[app] == w {
		delete(r.ways.open, app)
	}
}

// inward gives its place back when whoever took it closes it.
type inward struct {
	*net.UnixConn
	once sync.Once
	free func()
	end  func() bool
}

func (c *inward) Close() error {
	err := c.UnixConn.Close()
	c.once.Do(func() {
		c.end()
		c.free()
	})
	return err
}

// inwards are the arguments, the folder and the settings with which the pipe leads to Popcan.
func (r *Runtime) inwards(c *container, p spec.Plan) {
	all := p.Ways()
	if len(all) == 0 {
		return
	}
	c.Command = append(c.Command, "-to", waysDir+"/"+waysSocket)
	low := firstOpenPort
	for _, w := range all {
		c.Command = append(c.Command, "-way", fmt.Sprintf("%s=%d", w.Name, w.Port))
		low = min(low, w.Port)
	}
	if low < firstOpenPort {
		c.Sysctl = map[string]string{"net.ipv4.ip_unprivileged_port_start": strconv.Itoa(low)}
	}
	c.Mounts = append(c.Mounts, bind(r.waysOf(p.App), waysDir, true))
	c.Networks = map[string]joined{network(p): {Aliases: []string{spec.PopcanHost}}}
}

// before puts the apps of Popcan itself in front: others may need them.
func before(a, b string) int {
	x, y := spec.PopcansOwn(a), spec.PopcansOwn(b)
	switch {
	case x == y:
		return 0
	case x:
		return -1
	}
	return 1
}

// owners are the apps of a list without those of Popcan.
func owners(apps []string) []string {
	return slices.DeleteFunc(apps, spec.PopcansOwn)
}
