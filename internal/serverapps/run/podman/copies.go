package podman

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	backup "github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/folders"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	noteName  = "popcan.json"
	loadGrace = 120
	loadWait  = 5 * time.Minute
	// loadMemory is the least a database gets to read its dump. MySQL runs out of 512 MiB there, though it works with them.
	loadMemory = 1 << 30
)

var _ run.Copies = (*Runtime)(nil)

// note lies in every copy and says what in it is not a plain folder.
type note struct {
	Databases []saved            `json:"databases,omitempty"`
	Lite      []folders.LiteFile `json:"sqlite,omitempty"`
	// Left are folders that are not in the copy.
	Left []string `json:"left,omitempty"`
}

type saved struct {
	Service string `json:"service"`
	Kind    string `json:"kind"`
	// Folder holds the open files of the database, which are not in the copy.
	Folder string `json:"folder"`
}

func dumps(app string) string { return app + ".copy" }

func beside(app, job string) (string, error) {
	if job == "" || strings.ContainsAny(job, "./\x00") || len(job) > 64 {
		return "", run.ErrInvalid
	}
	return app + "." + job, nil
}

// work runs a job on the folders of a disk that may take long, with the mounts given or all folders of the apps there.
func (r *Runtime) work(ctx context.Context, g ground, j folders.Job, mounts []mount, fill io.Reader) (folders.Result, error) {
	return r.workWith(ctx, g, j, mounts, fill, nil)
}

func (r *Runtime) workWith(ctx context.Context, g ground, j folders.Job, mounts []mount, fill io.Reader, change func(*container)) (folders.Result, error) {
	out, err := r.works(ctx, g, j, mounts, fill, change)
	return out, r.unlessAway(g.seat, err)
}

func (r *Runtime) works(ctx context.Context, g ground, j folders.Job, mounts []mount, fill io.Reader, change func(*container)) (folders.Result, error) {
	var out folders.Result
	j.Device = g.device
	image, err := r.helperImage(ctx)
	if err != nil {
		return out, err
	}
	b, err := json.Marshal(j)
	if err != nil {
		return out, run.ErrInvalid
	}
	s := r.copyBox("popcan-folders-"+rand.Text(), image, helperMemory*2)
	s.Command, s.CapAdd = []string{"sidecar", "folders", string(b)}, []string{"CHOWN", "DAC_OVERRIDE", "FOWNER"}
	if s.Mounts = mounts; mounts == nil {
		s.Mounts = []mount{bind(g.dir+"/data", folders.Apps, false)}
	}
	if change != nil {
		change(&s)
	}
	defer r.dropLater(ctx, s.Name)
	rw, err := r.open(ctx, s)
	if err != nil {
		return out, err
	}
	defer rw.Close()
	defer context.AfterFunc(ctx, func() { _ = rw.Close() })()
	if fill != nil {
		if err := chunked(rw, fill); err != nil {
			return out, err
		}
	}
	said, err := io.ReadAll(io.LimitReader(rw, 4<<20))
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	if err != nil {
		return out, run.ErrUnavailable
	}
	if json.Unmarshal(said, &out) != nil {
		r.log.Warn("the work on the folders of server apps said nothing useful", "said", string(said[:min(len(said), 500)]))
		return out, run.ErrRefused
	}
	return out, folderErr(out.Fault())
}

func chunked(to io.Writer, from io.Reader) error {
	b := make([]byte, 256<<10)
	for {
		n, err := from.Read(b)
		if n > 0 {
			if _, err := to.Write(folders.Chunk(b[:n])); err != nil {
				return run.ErrUnavailable
			}
		}
		if errors.Is(err, io.EOF) {
			_, err = to.Write(folders.Chunk(nil))
		}
		if err != nil || n == 0 {
			return err
		}
	}
}

// serving is the container of a service of the plan that runs.
func (r *Runtime) serving(ctx context.Context, x record, app, service string) (spec.Plan, spec.Service, string, error) {
	p, err := r.f.plan(app, or(x.Runs, x.Next))
	if err != nil {
		return p, spec.Service{}, "", run.ErrNotFound
	}
	v, ok := p.Service(service)
	if !ok {
		return p, v, "", run.ErrNotFound
	}
	there, err := r.list(ctx)
	if err != nil {
		return p, v, "", err
	}
	name := named(app, x.RunsMark, service)
	if c, ok := there[name]; x.Runs == "" || !ok || !c.runs() {
		return p, v, "", run.ErrState
	}
	return p, v, name, nil
}

// alone waits for a run on the same app that was cut and is not over yet.
func (r *Runtime) alone(ctx context.Context, app string) (func(), error) {
	a := r.live(app)
	select {
	case a.copying <- struct{}{}:
		return func() { <-a.copying }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// leftOut are the folders the plan keeps out of the copies, also those that only a part uses which is off. One that holds a
// folder which belongs into them is not left out.
func leftOut(p spec.Plan) []string {
	var out, in []string
	for _, f := range p.Folders {
		if f.Kind != spec.Own {
			continue
		}
		i := slices.IndexFunc(p.Copies.Folders, func(c spec.FolderCopy) bool { return c.Folder == f.Name })
		if i >= 0 && p.Copies.Folders[i].Take != "include" && f.Name != "." {
			out = append(out, f.Name)
		} else {
			in = append(in, f.Name)
		}
	}
	for _, c := range p.Copies.Folders {
		switch {
		case owns(p, c.Folder):
		case c.Take == "include":
			in = append(in, c.Folder)
		case c.Folder != ".":
			out = append(out, c.Folder)
		}
	}
	return tops(slices.DeleteFunc(out, func(name string) bool {
		return slices.ContainsFunc(in, func(f string) bool { return folders.Within(f, []string{name}) })
	}))
}

func owns(p spec.Plan, folder string) bool {
	return slices.ContainsFunc(p.Folders, func(f spec.Folder) bool { return f.Kind == spec.Own && f.Name == folder })
}

// leaves is leftOut without the folders that were never made, since a part of the app was never on.
func (r *Runtime) leaves(ctx context.Context, g ground, p spec.Plan) ([]string, error) {
	out, ask := leftOut(p), []string{}
	for _, name := range out {
		if !owns(p, name) {
			ask = append(ask, p.App+"/"+name)
		}
	}
	if len(ask) == 0 {
		return out, nil
	}
	got, err := r.work(ctx, g, folders.Job{There: ask}, nil, nil)
	return slices.DeleteFunc(out, func(name string) bool { return !owns(p, name) && !slices.Contains(got.Names, p.App+"/"+name) }), err
}

// shares says that something else keeps its files in the folder of a database too, which its dump does not have.
func shares(p spec.Plan, service, folder string) bool {
	return slices.ContainsFunc(p.Folders, func(f spec.Folder) bool {
		return f.Kind == spec.Own && f.Name != folder && folders.Within(f.Name, []string{folder})
	}) || slices.ContainsFunc(p.Services, func(s spec.Service) bool {
		return s.Name != service && slices.ContainsFunc(s.Mounts, func(m spec.Mount) bool { return m.Kind == spec.FromOwn && !m.ReadOnly && m.Name == folder })
	})
}

// tops drops the folders that lie below another one.
func tops(names []string) []string {
	slices.Sort(names)
	var out []string
	for _, n := range names {
		if !folders.Within(n, out) {
			out = append(out, n)
		}
	}
	return out
}

func (r *Runtime) Dump(ctx context.Context, app string, placement int64, d spec.Database) error {
	done, err := r.alone(ctx, app)
	if err != nil {
		return err
	}
	defer done()
	x, err := r.find(app, placement)
	if err != nil {
		return err
	}
	p, v, name, err := r.serving(ctx, x, app, d.Service)
	if err != nil {
		return err
	}
	g, err := r.ground(x.Seat)
	if err != nil {
		return err
	}
	if r.full(g.seat) {
		return run.ErrDisk
	}
	if err := r.fresh(ctx, g, app); err != nil {
		return err
	}
	r.noted(app, func(n *note) {
		n.Databases = slices.DeleteFunc(n.Databases, func(x saved) bool { return x.Service == d.Service })
		n.Lite = slices.DeleteFunc(n.Lite, func(f folders.LiteFile) bool { return strings.HasPrefix(f.Copy, d.Service+".sqlite/") })
	})
	if d.Kind == "sqlite" {
		return r.dumpLite(ctx, g, app, v, leftOut(p))
	}
	k, ok := kinds[d.Kind]
	if !ok {
		return errors.ErrUnsupported
	}
	folder := k.folder(v)
	if folder == "" || shares(p, d.Service, folder) {
		return errors.ErrUnsupported
	}
	out, in := io.Pipe()
	ended := make(chan error, 1)
	go func() {
		err := r.exec(ctx, name, k.dump, in)
		_ = in.CloseWithError(err)
		ended <- err
	}()
	_, err = r.work(ctx, g, folders.Job{Fill: dumps(app) + "/" + d.Service + ".dump"}, nil, out)
	_ = out.CloseWithError(run.ErrUnavailable)
	if said := <-ended; said != nil {
		return said
	}
	if err != nil {
		return err
	}
	r.noted(app, func(n *note) {
		n.Databases = append(n.Databases, saved{d.Service, d.Kind, folder})
	})
	return nil
}

func (r *Runtime) dumpLite(ctx context.Context, g ground, app string, v spec.Service, skip []string) error {
	var in []string
	for _, m := range v.Mounts {
		if m.Kind == spec.FromOwn && !m.ReadOnly {
			in = append(in, m.Name)
		}
	}
	if len(in) == 0 {
		return errors.ErrUnsupported
	}
	into := dumps(app) + "/" + v.Name + ".sqlite"
	got, err := r.work(ctx, g, folders.Job{Lite: &folders.Lite{App: app, Folders: in, Into: into, Skip: skip}}, []mount{
		bind(g.data(app), folders.Apps+"/"+app, false), bind(g.data(dumps(app)), folders.Apps+"/"+dumps(app), false),
	}, nil)
	if err != nil {
		return err
	}
	if len(got.Lite) == 0 {
		return errors.ErrUnsupported
	}
	for i := range got.Lite {
		got.Lite[i].Copy = v.Name + ".sqlite/" + got.Lite[i].Copy
	}
	r.noted(app, func(n *note) {
		n.Lite = append(n.Lite, got.Lite...)
	})
	return nil
}

// fresh empties the folder of the dumps before the first of a copy.
func (r *Runtime) fresh(ctx context.Context, g ground, app string) error {
	r.mu.Lock()
	_, ok := r.dumps[app]
	r.mu.Unlock()
	if ok {
		return nil
	}
	if _, err := r.work(ctx, g, folders.Job{Fresh: dumps(app)}, nil, nil); err != nil {
		return err
	}
	r.noted(app, func(*note) {})
	return nil
}

func (r *Runtime) noted(app string, change func(*note)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := r.dumps[app]
	change(&n)
	r.dumps[app] = n
}

func (r *Runtime) undump(ctx context.Context, g ground, app string) {
	r.mu.Lock()
	delete(r.dumps, app)
	r.mu.Unlock()
	if _, err := r.work(ctx, g, folders.Job{Drop: dumps(app)}, nil, nil); err != nil && ctx.Err() == nil {
		r.log.Warn("the dumps of a server app stay until its next copy", "app", app, "err", err)
	}
}

func (r *Runtime) engine(x runner, v run.Vault) (backup.Engine, backup.Area, error) {
	if r.c.Restic == nil || r.way() == nil {
		return nil, backup.Area{}, errors.ErrUnsupported
	}
	at := netip.AddrPortFrom(wire.Main, wire.PortBackups)
	return r.c.Restic(x), backup.Area{Name: "app", Key: backup.NewSecret(v.Password), Hint: v.Hint, Reach: backup.Reach{
		URL: "rest:http://" + at.String() + "/" + v.Run + "/", Ends: []backup.End{{Host: at.Addr().String(), Port: int(at.Port())}},
	}}, nil
}

func far(said func(devices.Fetched)) func(backup.Progress) {
	return func(p backup.Progress) {
		if said != nil {
			said(devices.Fetched{Bytes: max(p.Bytes, 0), Total: max(p.TotalBytes, 0)})
		}
	}
}

// Save puts an empty folder over each one that does not belong into the copy.
func (r *Runtime) Save(ctx context.Context, app string, placement int64, v run.Vault, said func(devices.Fetched)) (run.Saved, error) {
	if _, ok := spec.SharedIn(app); ok {
		return r.saveShared(ctx, app, v, said)
	}
	done, err := r.alone(ctx, app)
	if err != nil {
		return run.Saved{}, err
	}
	defer done()
	x, err := r.find(app, placement)
	if err != nil {
		return run.Saved{}, err
	}
	p, err := r.f.plan(app, or(x.Runs, x.Next))
	if err != nil {
		return run.Saved{}, run.ErrNotFound
	}
	g, err := r.ground(x.Seat)
	if err == nil {
		err = r.lies(g, app, placement)
	}
	if err != nil {
		return run.Saved{}, err
	}
	there, err := r.list(ctx)
	if err != nil {
		return run.Saved{}, err
	}
	if !r.running(there, app, x.RunsMark) {
		r.mu.Lock()
		delete(r.dumps, app)
		r.mu.Unlock()
	}
	if err := r.fresh(ctx, g, app); err != nil {
		return run.Saved{}, err
	}
	defer r.undump(context.WithoutCancel(ctx), g, app)
	r.mu.Lock()
	n := r.dumps[app]
	r.mu.Unlock()
	if n.Left, err = r.leaves(ctx, g, p); err != nil {
		return run.Saved{}, err
	}
	own := slices.ContainsFunc(p.Folders, func(f spec.Folder) bool { return f.Kind == spec.Own })
	if v.Dumped && own && len(n.Databases)+len(n.Lite) == 0 {
		return run.Saved{}, run.ErrState
	}
	top := bind(g.data(app), "/app", true)
	mounts := []mount{bind(g.data(dumps(app)), "/copy", true)}
	if own {
		mounts = append(mounts, top)
	}
	hidden := slices.Clone(n.Left)
	for _, d := range n.Databases {
		hidden = append(hidden, d.Folder)
	}
	for _, name := range tops(hidden) {
		mounts = append(mounts, mount{Destination: path.Join("/app", name), Type: "tmpfs", Source: "tmpfs", Options: []string{"ro", "nosuid", "nodev", "mode=0755", "size=4k", "notmpcopyup"}})
	}
	b, err := json.Marshal(n)
	if err != nil {
		return run.Saved{}, run.ErrInvalid
	}
	if _, err := r.work(ctx, g, folders.Job{Put: &folders.Text{Path: dumps(app) + "/" + noteName, Text: string(b)}}, nil, nil); err != nil {
		return run.Saved{}, err
	}
	e, area, err := r.engine(runner{r: r, mounts: mounts}, v)
	if err != nil {
		return run.Saved{}, err
	}
	s, err := e.Backup(ctx, area, backup.Source{Volume: app, At: v.At}, v.Tags, far(said))
	if err != nil && !errors.Is(err, backup.ErrPartly) {
		return run.Saved{}, err
	}
	return run.Saved{Snapshot: s.ID, Files: s.Files, Size: s.Size, Unread: s.Unread}, nil
}

func (r *Runtime) Bring(ctx context.Context, app string, placement int64, job string, v run.Vault, said func(devices.Fetched)) error {
	to, err := beside(app, job)
	if err != nil {
		return err
	}
	done, err := r.alone(ctx, app)
	if err != nil {
		return err
	}
	defer done()
	if _, ok := spec.SharedIn(app); ok {
		return r.bringShared(ctx, app, to, v, said)
	}
	x, err := r.find(app, placement)
	if err != nil {
		return err
	}
	p, err := r.f.plan(app, x.Next)
	if err != nil {
		return run.ErrNotFound
	}
	g, err := r.ground(x.Seat)
	if err != nil {
		return err
	}
	if err := r.fits(ctx, g, v.Size); err != nil {
		return err
	}
	if _, err := r.swap(ctx, g, folders.Swap{App: app, Beside: to}, true); err != nil {
		return err
	}
	if _, err := r.work(ctx, g, folders.Job{Fresh: to}, nil, nil); err != nil {
		return err
	}
	e, area, err := r.engine(runner{r: r, write: true, mounts: []mount{bind(g.data(to), "", false)}}, v)
	if err != nil {
		return err
	}
	if err := e.Restore(ctx, area, v.Snapshot, "", backup.Target{Volume: to}, far(said)); err != nil {
		if errors.Is(err, backup.ErrNotFound) {
			return run.ErrNotFound
		}
		return err
	}
	got, err := r.work(ctx, g, folders.Job{Get: to + "/copy/" + noteName}, nil, nil)
	if err != nil {
		return err
	}
	var n note
	if json.Unmarshal([]byte(got.Text), &n) != nil {
		return run.ErrInvalid
	}
	if err := r.furnish(ctx, g, p, to); err != nil {
		return err
	}
	if len(n.Lite) > 0 {
		byFolder := map[string][]folders.LiteFile{}
		for _, f := range n.Lite {
			dir, name := path.Split(f.Copy)
			byFolder[path.Clean(dir)] = append(byFolder[path.Clean(dir)], folders.LiteFile{Path: f.Path, Copy: name})
		}
		for dir, files := range byFolder {
			if _, err := r.work(ctx, g, folders.Job{Place: &folders.Placed{App: to + "/app", From: to + "/copy/" + dir, Files: files}}, nil, nil); err != nil {
				return err
			}
		}
	}
	for _, d := range n.Databases {
		if err := r.load(ctx, g, p, x, to, d); err != nil {
			return err
		}
	}
	_, err = r.work(ctx, g, folders.Job{Mark: &folders.Swap{App: app, Beside: to, Left: tops(n.Left)}}, nil, nil)
	return err
}

// furnish makes the folders of the plan that are not in the copy or were left out of it.
func (r *Runtime) furnish(ctx context.Context, g ground, p spec.Plan, to string) error {
	job := folders.Job{Make: []folders.Folder{{Path: to + "/app", Owner: folders.User{Name: "0:0"}}}}
	index := map[string]int{}
	var refs []string
	var users []string
	for i, x := range p.Services {
		c, err := r.image(ctx, x.Image)
		if err != nil {
			return err
		}
		index[x.Name], refs, users = i, append(refs, c.ID), append(users, c.Config.User)
	}
	for _, f := range p.Folders {
		if i, ok := index[f.From]; ok && f.Kind == spec.Own {
			job.Make = append(job.Make, folders.Folder{Path: join(to+"/app", f.Name), Owner: folders.User{Name: or(f.User, users[i]), Image: i}})
		}
	}
	_, err := r.folders(ctx, g, job, refs, 0)
	return folderErr(err)
}

// swap answers what a try of it would do as an error when the new folders are in place already.
func (r *Runtime) swap(ctx context.Context, g ground, s folders.Swap, look bool) (folders.Result, error) {
	if look {
		s.Look = true
	}
	out, err := r.work(ctx, g, folders.Job{Swap: &s}, nil, nil)
	if errors.Is(err, folders.ErrNone) {
		if look {
			return out, nil
		}
		return out, run.ErrNotFound
	}
	if look && err == nil && out.In {
		return out, run.ErrState
	}
	return out, err
}

func (r *Runtime) Swap(ctx context.Context, app string, placement int64, job string, back bool) error {
	to, err := beside(app, job)
	if err != nil {
		return err
	}
	ctx, _, done, err := r.take(ctx, app, false)
	if err != nil {
		return err
	}
	defer done()
	x, err := r.find(app, placement)
	if err != nil {
		return err
	}
	there, err := r.list(ctx)
	if err != nil {
		return err
	}
	if x.Wanted || r.running(there, app, x.RunsMark) {
		return run.ErrState
	}
	g, err := r.ground(x.Seat)
	if err != nil {
		return err
	}
	_, err = r.swap(ctx, g, folders.Swap{App: app, Beside: to, Back: back}, false)
	if back && errors.Is(err, run.ErrNotFound) {
		return nil
	}
	return err
}

func (r *Runtime) DropBeside(ctx context.Context, app string, placement int64, job string) error {
	to, err := beside(app, job)
	if err != nil {
		return err
	}
	done, err := r.alone(ctx, app)
	if err != nil {
		return err
	}
	defer done()
	if x := r.record(app); placement < x.Placement {
		return run.ErrPlacement
	}
	g, err := r.groundOf(app)
	if err != nil {
		return err
	}
	_, err = r.work(ctx, g, folders.Job{Drop: to}, nil, nil)
	return err
}

// exec runs a script as root in a container that runs.
func (r *Runtime) exec(ctx context.Context, name, script string, out io.Writer) error {
	err := r.ask(ctx, name, script, out)
	if errors.Is(err, run.ErrDatabase) {
		r.log.Warn("a database of a server app refused", "container", name)
	}
	return err
}

func (r *Runtime) ask(ctx context.Context, name, script string, out io.Writer) error {
	code, err := r.session(ctx, name, "0", []string{"sh", "-c", script}, out)
	if err == nil && code != 0 {
		return run.ErrDatabase
	}
	return err
}

// session runs a command in a container and answers its exit code, 127 when the program is not there.
func (r *Runtime) session(ctx context.Context, name, user string, cmd []string, out io.Writer) (int, error) {
	var x struct {
		ID string `json:"Id"`
	}
	err := r.e.Do(ctx, http.MethodPost, "/containers/"+url.PathEscape(name)+"/exec", nil, map[string]any{
		"AttachStdout": true, "AttachStderr": true, "User": user, "Cmd": cmd,
	}, &x)
	if err != nil {
		return 0, r.mapErr("exec", err)
	}
	res, err := r.e.Request(ctx, http.MethodPost, "/exec/"+x.ID+"/start", nil, strings.NewReader(`{"Detach":false,"Tty":false}`), "application/json")
	if err != nil {
		return 0, r.mapErr("exec", err)
	}
	defer res.Body.Close()
	if err := apart(out, io.Discard, res.Body); err != nil {
		return 0, errors.Join(ctx.Err(), run.ErrUnavailable)
	}
	var end struct {
		Running  bool
		ExitCode int
	}
	if err := r.e.Do(ctx, http.MethodGet, "/exec/"+x.ID+"/json", nil, nil, &end); err != nil {
		return 0, r.mapErr("exec", err)
	}
	if end.Running {
		return -1, nil
	}
	return end.ExitCode, nil
}
