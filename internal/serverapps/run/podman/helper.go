package podman

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/serverapps/folders"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	helperMemory = 128 << 20
	pipeMemory   = 128 << 20
	helperTime   = 5 * time.Minute
	program      = "/usr/local/bin/popcan"
	pipeProgram  = "/usr/local/bin/popcan-pipe"
)

// Image is the image with Popcan's own program, for the pipes and the work on folders. The apps' engine keeps its images
// apart from the machine's, so it is carried over once.
type Image interface {
	ID(ctx context.Context) (string, error)
	Save(ctx context.Context) (io.ReadCloser, error)
}

// pipeRoom is what the connections of a pipe need in both of its directions.
func pipeRoom(p spec.Plan) int64 {
	if p.Web != nil && len(p.Ways()) > 0 {
		return 2 * pipeMemory
	}
	return pipeMemory
}

type own struct {
	root *engine.Engine
	self string
}

// Own is the image this process runs in, taken from the machine's engine. self is the name or id of its container.
func Own(root *engine.Engine, self string) Image { return own{root, self} }

func (o own) ID(ctx context.Context) (string, error) {
	var c engine.ContainerInfo
	if err := o.root.Do(ctx, http.MethodGet, "/containers/"+url.PathEscape(o.self)+"/json", nil, nil, &c); err != nil {
		return "", err
	}
	return c.ImageID, nil
}

func (o own) Save(ctx context.Context) (io.ReadCloser, error) {
	id, err := o.ID(ctx)
	if err != nil {
		return nil, err
	}
	res, err := o.root.Request(ctx, http.MethodGet, "/libpod/images/"+url.PathEscape(id)+"/get", url.Values{"format": {"oci-archive"}}, nil, "")
	if err != nil {
		return nil, err
	}
	return res.Body, nil
}

// ownErr is an error about the image of Popcan itself. One that is not there is no app that is not there.
func (r *Runtime) ownErr(err error) error {
	if _, ok := errors.AsType[*engine.Error](err); !ok && !errors.Is(err, engine.ErrMissing) {
		return run.ErrUnavailable
	}
	if err = r.mapErr("ownimage", err); errors.Is(err, run.ErrNotFound) {
		return run.ErrRefused
	}
	return err
}

func (r *Runtime) helperImage(ctx context.Context) (string, error) {
	r.carry.Lock()
	defer r.carry.Unlock()
	id, err := r.c.Image.ID(ctx)
	if err != nil {
		return "", r.ownErr(err)
	}
	err = r.e.Do(ctx, http.MethodGet, "/libpod/images/"+url.PathEscape(id)+"/json", nil, nil, nil)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, engine.ErrMissing) {
		return "", r.mapErr("helperimage", err)
	}
	b, err := r.c.Image.Save(ctx)
	if err != nil {
		return "", r.ownErr(err)
	}
	defer b.Close()
	res, err := r.e.Request(ctx, http.MethodPost, "/libpod/images/load", nil, b, "application/x-tar")
	if err != nil {
		return "", r.mapErr("helperimage", err)
	}
	_ = res.Body.Close()
	if err := r.e.Do(ctx, http.MethodGet, "/libpod/images/"+url.PathEscape(id)+"/json", nil, nil, nil); err != nil {
		return "", r.ownErr(err)
	}
	return id, nil
}

// folders runs one job on the apps' folders of a disk and on the shared ones, in a container without a network.
func (r *Runtime) folders(ctx context.Context, g ground, j folders.Job, images []string, pid int) (folders.Result, error) {
	return r.foldersWith(ctx, g, j, images, pid, helperTime, nil)
}

func (r *Runtime) foldersWith(ctx context.Context, g ground, j folders.Job, images []string, pid int, within time.Duration, change func(*container)) (folders.Result, error) {
	out, err := r.help(ctx, g, j, images, pid, within, change)
	return out, r.unlessAway(g.seat, err)
}

func (r *Runtime) help(ctx context.Context, g ground, j folders.Job, images []string, pid int, within time.Duration, change func(*container)) (folders.Result, error) {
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
	name := "popcan-folders-" + rand.Text()
	s := box(name, image, roleHelper, helperMemory)
	s.Command = []string{"sidecar", "folders", string(b)}
	s.CapAdd = []string{"CHOWN", "DAC_OVERRIDE", "FOWNER"}
	s.NetNS = &namespace{Mode: "none"}
	s.Mounts = []mount{
		bind(g.dir+"/data", folders.Apps, false),
		bind(r.c.Folders+"/shared", folders.Shared, false),
		bind(r.c.Doors, folders.Doors, false),
	}
	if pid > 0 {
		s.CapAdd = nil
		s.PidNS = &namespace{Mode: "path", Value: "/proc/" + strconv.Itoa(pid) + "/ns/pid"}
	}
	for i, image := range images {
		s.Images = append(s.Images, imageMount{Source: image, Destination: folders.Images + "/" + strconv.Itoa(i)})
	}
	if change != nil {
		change(&s)
	}
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		_ = r.drop(ctx, name)
	}()
	if err := r.create(ctx, s); err != nil {
		return out, err
	}
	if err := r.act(ctx, name, "start", nil); err != nil {
		return out, err
	}
	if err := r.e.Do(ctx, http.MethodPost, at(name, "wait"), url.Values{"condition": {"stopped"}}, nil, nil); err != nil {
		return out, r.mapErr("folders", err)
	}
	res, err := r.e.Request(ctx, http.MethodGet, at(name, "logs"), url.Values{"stdout": {"true"}, "stderr": {"true"}}, nil, "")
	if err != nil {
		return out, r.mapErr("folders", err)
	}
	defer res.Body.Close()
	said, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return out, run.ErrUnavailable
	}
	said = engine.Unframe(said)
	if json.Unmarshal(bytes.TrimSpace(said), &out) != nil {
		r.log.Warn("the work on the folders of server apps said nothing useful", "said", string(said[:min(len(said), 500)]))
		return out, run.ErrRefused
	}
	return out, out.Fault()
}
