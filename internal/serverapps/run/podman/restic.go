package podman

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	backup "github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/tunnel/fence"
)

const (
	roleCopy  = "copy"
	labelBoot = labelApp + ".boot"

	copyMemory  = 768 << 20
	copySoft    = 512 << 20
	fenceMemory = 256 << 20
	copyMounts  = "/mnt/"
	copyFiles   = "/run/popcan-files/"
	copyCache   = "/run/popcan-cache"
	cacheName   = "popcan-copies-cache"
	copyStop    = 30 * time.Second
	fenceWait   = 30 * time.Second
	attachEnds  = 10 * time.Second
	// silence is how long a place may answer nothing, as with the backups of a phone elsewhere.
	silence = backup.LineAway
)

// runner runs restic beside the apps. A volume in a command is a list of folders that see fills in.
type runner struct {
	r *Runtime
	// mounts are those of the volume, below its folder.
	mounts []mount
	write  bool
}

func (r *Runtime) copyBox(name, image string, memory int64) container {
	s := box(name, image, roleCopy, memory)
	s.Labels[labelBoot] = r.boot
	s.NetNS, s.Log = &namespace{Mode: "none"}, logConfig{Driver: "none"}
	return s
}

func (r *Runtime) dropLater(ctx context.Context, name string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), copyStop)
	defer cancel()
	if err := r.drop(ctx, name); err != nil {
		r.log.Warn("a container of the copies of server apps stays", "container", name, "err", err)
	}
}

func (x runner) Run(ctx context.Context, c backup.Command) (int, error) {
	if err := c.Check(); err != nil {
		return 0, err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	code, err := x.run(ctx, cancel, c)
	if why := context.Cause(ctx); why != nil && !errors.Is(why, errOver) {
		return 0, why
	}
	return code, err
}

// errOver is the end of a run before its containers go, so that the end of the fence cuts nothing.
var errOver = errors.New("run: the copy is over")

func (x runner) run(ctx context.Context, cancel context.CancelCauseFunc, c backup.Command) (int, error) {
	r := x.r
	cannot := func(step string, err error) (int, error) {
		if ctx.Err() == nil {
			r.log.Warn("a copy of a server app did not start", "step", step, "err", err)
		}
		return 0, backup.ErrCannotRun
	}
	image, err := r.helperImage(ctx)
	if err != nil {
		return cannot("image", err)
	}
	name := "popcan-copy-" + rand.Text()
	s := r.copyBox(name, image, copyMemory)
	s.Limits.Unified = map[string]string{"memory.high": strconv.Itoa(copySoft)}
	s.CapAdd = []string{"DAC_OVERRIDE"}
	if x.write {
		s.CapAdd = []string{"CHOWN", "DAC_OVERRIDE", "FOWNER", "FSETID", "SETFCAP"}
	}
	s.Grace, s.WorkDir, s.MakeDir = 10, "/", true
	s.Volumes = []volume{{Name: cacheName, Dest: copyCache}}
	s.Env = map[string]string{"GOGC": "20", "GOMEMLIMIT": "256MiB", "GOMAXPROCS": "2", "TMPDIR": copyCache, "RESTIC_CACHE_DIR": copyCache + "/restic"}
	at := map[string]string{}
	for i, f := range c.Files {
		at[f.Name] = copyFiles + f.Name
		secret := name + "-" + strconv.Itoa(i)
		if err := r.putSecret(ctx, secret, "", r.boot, f.Data.Open()); err != nil {
			return cannot("files", err)
		}
		defer r.dropSecret(ctx, secret)
		s.Secrets = append(s.Secrets, secretMount{Source: secret, Target: at[f.Name], Mode: 0o400})
	}
	for _, m := range c.Mounts {
		if m.Volume == "" {
			return 0, backup.ErrInvalid
		}
		at[m.Name] = copyMounts + m.Name
		for _, v := range x.mounts {
			v.Destination = at[m.Name] + "/" + backup.VolumeFolder + v.Destination
			s.Mounts = append(s.Mounts, v)
		}
		if m.Name == c.Dir {
			s.WorkDir = at[m.Name]
		}
	}
	word := func(w backup.Word) string {
		if w.Path == "" {
			return w.Text
		}
		return w.Text + at[w.Path]
	}
	s.Command = []string{"sidecar", "restic"}
	for _, a := range c.Args {
		s.Command = append(s.Command, word(a))
	}
	for _, v := range c.Env {
		s.Env[v.Name] = word(v.Value)
	}
	if len(c.Ends) > 0 {
		wall := name + "-fence"
		defer r.dropLater(ctx, wall)
		if err := x.fence(ctx, cancel, wall, image, c); err != nil {
			return cannot("fence", err)
		}
		s.NetNS = &namespace{Mode: "container", Value: wall}
		s.Env["HTTPS_PROXY"], s.Env["HTTP_PROXY"] = fence.ProxyURL, fence.ProxyURL
	}
	defer r.dropLater(ctx, name)
	defer cancel(errOver)
	if err := r.create(ctx, s); err != nil {
		return cannot("create", err)
	}
	return x.follow(ctx, cancel, name, c, cannot)
}

func (x runner) follow(ctx context.Context, cancel context.CancelCauseFunc, name string, c backup.Command, cannot func(string, error) (int, error)) (int, error) {
	r := x.r
	alive, end := context.WithCancel(context.WithoutCancel(ctx))
	defer end()
	said, err := r.e.Duplex(alive, "/containers/"+url.PathEscape(name)+"/attach", url.Values{"stream": {"1"}, "stdout": {"1"}, "stderr": {"1"}})
	if err != nil {
		return cannot("attach", r.mapErr("attach "+name, err))
	}
	defer said.Close()
	if err := r.act(ctx, name, "start", nil); err != nil {
		return cannot("start", err)
	}
	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(stopped)
		defer end()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), copyStop)
		defer cancel()
		_ = r.act(ctx, name, "stop", url.Values{"timeout": {"10"}})
		_ = said.Close()
	})
	defer func() {
		if !stop() {
			<-stopped
		}
	}()
	cut := func(step string, code int, err error) (int, error) {
		if ctx.Err() == nil {
			r.log.Warn("a copy of a server app was cut", "step", step, "code", code, "err", err)
		}
		return 0, backup.ErrInterrupted
	}
	if err := apart(taker{c.Out, cancel}, taker{c.Err, cancel}, said); err != nil {
		return cut("read", 0, err)
	}
	code, err := r.wait(alive, name)
	if err != nil || code < 0 || code > 128 {
		if state := r.ending(alive, name); err == nil && ctx.Err() == nil && strings.HasSuffix(state, " memory") {
			r.log.Warn("a copy of a server app needed more memory than it may have", "state", state)
			return 0, backup.ErrFailed
		}
		return cut("wait", code, err)
	}
	return code, nil
}

// wait answers the code a container ended with.
func (r *Runtime) wait(ctx context.Context, name string) (int, error) {
	if err := r.e.Do(ctx, http.MethodPost, at(name, "wait"), url.Values{"condition": {"stopped", "exited"}}, nil, nil); err != nil {
		return 0, r.mapErr("wait", err)
	}
	var c struct {
		State struct{ ExitCode int }
	}
	err := r.e.Do(ctx, http.MethodGet, at(name, "json"), nil, nil, &c)
	return c.State.ExitCode, r.mapErr("wait", err)
}

// ending is what the engine says about a container that ended on its own.
func (r *Runtime) ending(ctx context.Context, name string) string {
	var c struct {
		State struct {
			Status    string
			ExitCode  int
			OOMKilled bool
		}
	}
	if err := r.e.Do(ctx, http.MethodGet, at(name, "json"), nil, nil, &c); err != nil {
		return "unknown"
	}
	out := c.State.Status + " " + strconv.Itoa(c.State.ExitCode)
	if c.State.OOMKilled {
		out += " memory"
	}
	return out
}

// taker ends the run when its writer fails and drops the rest, so that the container never waits for a reader.
type taker struct {
	w      io.Writer
	cancel context.CancelCauseFunc
}

func (t taker) Write(b []byte) (int, error) {
	if t.w != nil {
		if _, err := t.w.Write(b); err != nil {
			t.cancel(err)
		}
	}
	return len(b), nil
}

// apart sorts the engine's one stream into the two outputs of a program.
func apart(out, said io.Writer, in io.Reader) error {
	var head [8]byte
	for {
		if _, err := io.ReadFull(in, head[:]); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		to := out
		if head[0] != 1 {
			to = said
		}
		if _, err := io.CopyN(to, in, int64(binary.BigEndian.Uint32(head[4:]))); err != nil {
			return err
		}
	}
}

// tail keeps the last words.
type tail struct{ b []byte }

func (t *tail) Write(b []byte) (int, error) {
	t.b = append(t.b, b...)
	t.b = t.b[max(0, len(t.b)-500):]
	return len(b), nil
}

type streams struct {
	io.Reader
	io.Writer
	close func() error
}

func (s streams) Close() error { return s.close() }

// open starts a container and answers its standard streams. Closing them ends the container first: an engine whose reader
// goes while the container runs takes that for an error and writes it into the log of the machine.
func (r *Runtime) open(ctx context.Context, s container) (io.ReadWriteCloser, error) {
	s.Stdin = true
	if err := r.create(ctx, s); err != nil {
		return nil, err
	}
	rw, err := r.e.Duplex(ctx, "/containers/"+url.PathEscape(s.Name)+"/attach", url.Values{"stream": {"1"}, "stdin": {"1"}, "stdout": {"1"}, "stderr": {"1"}, "detachKeys": {""}})
	if err != nil {
		return nil, r.mapErr("attach", err)
	}
	if err := r.act(ctx, s.Name, "start", nil); err != nil {
		_ = rw.Close()
		return nil, err
	}
	out, in := io.Pipe()
	ended := make(chan struct{})
	both := streams{out, rw, sync.OnceValue(func() error {
		_ = out.Close()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), attachEnds)
		defer cancel()
		select {
		case <-ended:
		default:
			_ = r.act(ctx, s.Name, "kill", nil)
		}
		select {
		case <-ended:
		case <-ctx.Done():
		}
		return rw.Close()
	})}
	go func() {
		defer close(ended)
		said := &tail{}
		err := apart(in, said, rw)
		if len(said.b) > 0 {
			r.log.Warn("a container of the copies of server apps complains", "container", s.Name, "said", string(said.b))
		}
		_ = in.CloseWithError(err)
		if err != nil {
			_, _ = io.Copy(io.Discard, rw)
		}
	}()
	return both, nil
}

func (x runner) fence(ctx context.Context, cancel context.CancelCauseFunc, name, image string, c backup.Command) error {
	s := x.r.copyBox(name, image, fenceMemory)
	s.Command = []string{"sidecar", "fence", "proxy"}
	rw, err := x.r.open(ctx, s)
	if err != nil {
		return err
	}
	ready, ended := make(chan struct{}), make(chan struct{})
	a := fence.Addresses{Away: silence, Dial: x.r.way(), Ready: sync.OnceFunc(func() { close(ready) })}
	for _, end := range c.Ends {
		a.Allowed = append(a.Allowed, net.JoinHostPort(end.Host, strconv.Itoa(end.Port)))
	}
	go func() {
		defer close(ended)
		defer rw.Close()
		err := a.Serve(ctx, rw)
		select {
		case <-ready:
		default:
			return
		}
		if ctx.Err() == nil {
			x.r.log.Warn("the way of a copy of a server app ended", "err", err, "state", x.r.ending(ctx, name))
		}
		if errors.Is(err, fence.ErrAway) {
			cancel(backup.ErrPlaceGone)
		} else {
			cancel(backup.ErrInterrupted)
		}
	}()
	t := time.NewTimer(fenceWait)
	defer t.Stop()
	select {
	case <-ready:
		return nil
	case <-ended:
		return fence.ErrEnded
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-t.C:
		return context.DeadlineExceeded
	}
}

func (r *Runtime) dropSecret(ctx context.Context, name string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), copyStop)
	defer cancel()
	_ = r.e.Do(ctx, http.MethodDelete, "/libpod/secrets/"+url.PathEscape(name), nil, nil, nil)
}

// Through sets the way to the backups. Until then no app is copied or put back.
func (r *Runtime) Through(dial func(ctx context.Context, address string) (net.Conn, error)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.c.Backups = dial
}

func (r *Runtime) way() func(ctx context.Context, address string) (net.Conn, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.c.Backups
}

// strays are containers and secrets of copies an earlier run of this server left behind.
func (r *Runtime) strays(ctx context.Context, there map[string]found) {
	left := false
	for name, c := range there {
		if c.Labels[labelRole] == roleCopy && c.Labels[labelBoot] != r.boot {
			left = true
			_ = r.drop(ctx, name)
		}
	}
	if left {
		_ = r.dropSecrets(ctx, func(l map[string]string) bool {
			app, ok := l[labelApp]
			return ok && app == "" && l[labelMark] != r.boot
		})
	}
}
