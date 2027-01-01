package podman

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/carry"
	"github.com/popcan-app/popcan/internal/serverapps/folders"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	roleCarry  = "carry"
	labelCarry = labelApp + ".carry"
	labelSide  = labelApp + ".side"

	carryMemory    = 512 << 20
	carrySoft      = carryMemory * 2 / 3
	carryProcesses = 256
	// carryMost is longer than any copy may take. What is older was forgotten.
	carryMost = 26 * time.Hour
)

var _ run.Carries = (*Runtime)(nil)

func carryName(app, job string, part int) string {
	return "popcan-carry-" + app + "-" + carry.PartOf(strings.TrimPrefix(job, "sjob_"), part)
}

func partOf(p spec.Plan, i int) (run.Part, error) {
	all := run.Parts(p)
	if i < 0 || i >= len(all) {
		return run.Part{}, run.ErrInvalid
	}
	return all[i], nil
}

func (r *Runtime) StartCarry(ctx context.Context, app string, placement int64, c run.Carry) (run.Dial, error) {
	ctx, _, done, err := r.take(ctx, app, false)
	if err != nil {
		return nil, err
	}
	defer done()
	x, err := r.find(app, placement)
	if err != nil {
		return nil, err
	}
	there, err := r.list(ctx)
	if err != nil {
		return nil, err
	}
	if c.Side == run.Take && (x.Wanted || r.running(there, app, x.RunsMark)) {
		return nil, run.ErrState
	}
	g, err := r.ground(x.Seat)
	if err != nil {
		return nil, err
	}
	if c.Side == run.Take && r.almostFull(g.seat) {
		return nil, run.ErrDisk
	}
	p, err := r.f.plan(app, x.Next)
	if err != nil {
		return nil, run.ErrNotFound
	}
	part, err := partOf(p, c.Part)
	if err != nil {
		return nil, err
	}
	name := carryName(app, c.Job, c.Part)
	socket := name + ".sock"
	dial := func(ctx context.Context) (net.Conn, error) { return open(ctx, r.c.Doors, app+"/"+socket, r.c.Owner) }
	if there[name].runs() && there[name].Labels[labelSide] == string(c.Side) {
		return dial, nil
	}
	// One of an earlier job must not go on writing beside this one.
	if err := r.dropCarries(ctx, there, func(other, side string) bool { return other == app && side != string(c.Side) }); err != nil {
		return nil, err
	}
	if err := r.drop(ctx, name); err != nil {
		return nil, err
	}
	if err := r.folderOfDoor(ctx, app); err != nil {
		return nil, err
	}
	image, err := r.helperImage(ctx)
	if err != nil {
		return nil, err
	}
	b := carryBox(name, image, app, c)
	path := ownPath(app, part.Shared, or(part.Path, "."))
	from := g.data(path)
	if part.Shared {
		g = r.main()
		from = g.dir + "/shared/" + path
	}
	from = strings.TrimSuffix(from, "/.")
	b.Mounts = []mount{
		bind(from, carry.Data, c.Side == run.Give), bind(r.c.Doors+"/"+app, carry.Sockets, false),
		{Destination: "/tmp", Type: "tmpfs", Source: "tmpfs", Options: []string{"nosuid", "nodev", "noexec", "size=64m"}},
	}
	if err := r.create(ctx, b); err != nil {
		return nil, err
	}
	if err := r.beginCarry(ctx, g, name, folders.Mounted{Shared: part.Shared, Path: path}); err != nil {
		_ = r.drop(context.WithoutCancel(ctx), name)
		return nil, err
	}
	for {
		n, err := dial(ctx)
		if err == nil {
			_ = n.Close()
			return dial, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
		if there, err := r.list(ctx); err != nil {
			return nil, err
		} else if !there[name].runs() {
			_ = r.drop(ctx, name)
			return nil, run.ErrRefused
		}
	}
}

func carryBox(name, image, app string, c run.Carry) container {
	b := box(name, image, roleCarry, carryMemory)
	b.Labels[labelCarry], b.Labels[labelSide] = app, string(c.Side)
	b.Command = append([]string{"sidecar", "carry", string(c.Side), "-socket", carry.Sockets + "/" + name + ".sock", "--"}, c.Deep...)
	b.CapAdd = carry.GiveRights
	if c.Side == run.Take {
		b.CapAdd = carry.TakeRights
	}
	b.NetNS = &namespace{Mode: "none"}
	b.Limits.Pids.Limit = carryProcesses
	b.Limits.Unified = map[string]string{"memory.high": strconv.Itoa(carrySoft)}
	return b
}

// beginCarry looks at what was mounted before anything runs, as startOne does.
func (r *Runtime) beginCarry(ctx context.Context, g ground, name string, m folders.Mounted) error {
	if err := r.act(ctx, name, "init", nil); err != nil {
		return err
	}
	var c struct{ State struct{ Pid int } }
	if err := r.e.Do(ctx, http.MethodGet, at(name, "json"), nil, nil, &c); err != nil {
		return r.mapErr("carry", err)
	}
	if c.State.Pid <= 1 {
		return run.ErrRefused
	}
	if _, err := r.folders(ctx, g, folders.Job{Mounted: []folders.Mounted{m}}, nil, c.State.Pid); err != nil {
		return folderErr(err)
	}
	return r.act(ctx, name, "start", url.Values{})
}

func (r *Runtime) dropCarries(ctx context.Context, there map[string]found, which func(app, side string) bool) error {
	for name, c := range there {
		if c.Labels[labelRole] == roleCarry && which(c.Labels[labelCarry], c.Labels[labelSide]) {
			if err := r.drop(ctx, name); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *Runtime) EndCarry(ctx context.Context, app string, _ int64, c run.Carry) error {
	ctx, _, done, err := r.take(ctx, app, false)
	if err != nil {
		return err
	}
	defer done()
	if err := r.ready(); err != nil {
		return err
	}
	if err := r.drop(ctx, carryName(app, c.Job, c.Part)); err != nil {
		return err
	}
	if len(c.Drop) == 0 {
		return nil
	}
	r.admit.Lock()
	defer r.admit.Unlock()
	drop := slices.DeleteFunc(slices.Clone(c.Drop), r.shared)
	if len(drop) == 0 {
		return nil
	}
	_, err = r.folders(ctx, r.main(), folders.Job{Unshare: drop}, nil, 0)
	return folderErr(err)
}

// shared says that an app that is here has the shared folder, one in it or one around it.
func (r *Runtime) shared(name string) bool {
	in := func(x, y string) bool { return y == "." || x == y || strings.HasPrefix(x, y+"/") }
	for app, x := range r.records() {
		for _, hash := range []string{x.Next, x.Runs} {
			if hash == "" || x.Removed {
				continue
			}
			p, err := r.f.plan(app, hash)
			if err != nil {
				return true
			}
			for _, f := range p.Folders {
				if f.Kind == spec.Shared && (in(f.Name, name) || in(name, f.Name)) {
					return true
				}
			}
		}
	}
	return false
}
