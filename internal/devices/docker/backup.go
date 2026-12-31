package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	backup "github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/tunnel/fence"
)

const (
	labelBackup     = "app.popcan.backup"
	labelBackupRole = labelBackup + ".role"
	labelBackupArea = labelBackup + ".area"

	backupUser   = 65532
	backupMemory = 768 << 20
	backupSoft   = 512 << 20
	backupPids   = 64
	backupCPUs   = 2_000_000_000
	backupDir    = "/run/popcan"
	backupCache  = "/run/popcan-cache"
	backupMounts = "/mnt/"
	backupGrace  = 10
	backupStop   = 30 * time.Second
	fenceWait    = 30 * time.Second
)

var backupEnv = []string{"GOGC=20", "GOMEMLIMIT=256MiB", "GOMAXPROCS=2", "TMPDIR=" + backupDir + "/tmp", "RESTIC_CACHE_DIR=" + backupCache + "/restic"}

// readCaps let the user of a run read every file of a volume. Podman makes capabilities ambient for a user that is not
// root, so what a run writes into an area belongs to the server from the start.
var readCaps = []string{"DAC_READ_SEARCH"}

// Backups runs restic in containers of the server's own image.
type Backups struct {
	p     *Provider
	owner string
	away  time.Duration
	dial  func(ctx context.Context, address string) (net.Conn, error)
}

// NewBackups takes the name of this server for good, as NewRunners does.
func NewBackups(owner string, cfg func(context.Context) Config) *Backups {
	return &Backups{p: New(cfg, time.Now), owner: owner}
}

// Through leads every run to its ends with dial, and lets them be silent for away.
func (b *Backups) Through(dial func(ctx context.Context, address string) (net.Conn, error), away time.Duration) *Backups {
	b.dial, b.away = dial, away
	return b
}

var _ backup.Runner = (*Backups)(nil)

func (b *Backups) labels(role, area string) map[string]string {
	return map[string]string{labelBackup: b.owner, labelBackupRole: role, labelBackupArea: area}
}

func (b *Backups) cache() string { return "popcan-backup-cache-" + b.owner }

// Sweep removes the containers an earlier run of this server left behind, and any that still run.
func (b *Backups) Sweep(ctx context.Context) error { return b.p.sweep(ctx, labelBackup, b.owner) }

func (b *Backups) Run(ctx context.Context, c backup.Command) (int, error) {
	if err := c.Check(); err != nil {
		return 0, err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	name := randomID("popcan-backup-")
	cfg, e := b.p.config(ctx)
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), backupStop)
		defer cancel()
		err := b.p.removeContainer(ctx, e, name)
		if len(c.Ends) > 0 {
			err = errors.Join(err, b.p.removeContainer(ctx, e, name+"-fence"))
		}
		if err != nil {
			cfg.Log.Warn("a backup container stays and may still run", "area", c.Area, "container", name, "err", err)
		}
	}()
	code, err := b.run(ctx, cancel, cfg, e, name, c)
	if ctx.Err() != nil {
		return 0, context.Cause(ctx)
	}
	return code, err
}

func (b *Backups) run(ctx context.Context, cancel context.CancelCauseFunc, cfg Config, e *engine, name string, c backup.Command) (int, error) {
	cannot := func(step string, err error) (int, error) {
		if ctx.Err() == nil {
			cfg.Log.Warn("a backup container did not start", "area", c.Area, "step", step, "err", err)
		}
		return 0, backup.ErrCannotRun
	}
	image, err := b.p.wantedSidecar(ctx, cfg, e, true)
	if err != nil {
		return cannot("image", err)
	}
	cc, err := b.container(ctx, cfg, e, image.ref, c)
	if err != nil {
		return cannot("mounts", err)
	}
	if len(c.Ends) > 0 {
		if err := b.fence(ctx, cancel, e, name+"-fence", image.ref, c); err != nil {
			return cannot("fence", err)
		}
		cc.HostConfig.NetworkMode = "container:" + name + "-fence"
		cc.Env = append(cc.Env, "HTTPS_PROXY="+fence.ProxyURL, "HTTP_PROXY="+fence.ProxyURL)
	}
	if err := b.p.createVolume(ctx, e, b.cache(), map[string]string{labelBackup: b.owner}); err != nil && !b.p.hasVolume(ctx, e, b.cache()) {
		return cannot("cache", err)
	}
	if err := b.p.createContainer(ctx, e, name, cc); err != nil {
		return cannot("create", err)
	}
	for dir, files := range map[string][]byte{backupDir: backupFiles(c.Files, "tmp/", "files/"), backupCache: backupFiles(nil, "restic/")} {
		if err := fill(ctx, e, name, dir, files); err != nil {
			return cannot("files", mapErr(err))
		}
	}
	return b.follow(ctx, cancel, cfg, e, name, c, cannot)
}

// softMemory sets where the kernel begins to slow a container down. Podman's own API alone knows it.
func (e *engine) softMemory(ctx context.Context, name string, n int) error {
	soft := map[string]any{"unified": map[string]string{"memory.high": strconv.Itoa(n)}}
	return e.do(ctx, http.MethodPost, "/libpod/containers/"+url.PathEscape(name)+"/update", nil, soft, nil)
}

// follow starts the container and hands on what it says until it ends. ctx ends it with TERM first.
func (b *Backups) follow(ctx context.Context, cancel context.CancelCauseFunc, cfg Config, e *engine, name string, c backup.Command, cannot func(string, error) (int, error)) (int, error) {
	path := "/containers/" + url.PathEscape(name)
	alive, end := context.WithCancel(context.WithoutCancel(ctx))
	defer end()
	res, err := e.request(alive, http.MethodPost, path+"/attach", url.Values{"stream": {"1"}, "stdout": {"1"}, "stderr": {"1"}}, nil, "")
	if err != nil {
		return cannot("attach", mapErr(err))
	}
	defer func() { _ = res.Body.Close() }()
	if err := e.softMemory(ctx, name, backupSoft); err != nil && ctx.Err() == nil {
		cfg.Log.Warn("a backup container has no soft limit of memory", "area", c.Area, "err", err)
	}
	if err := b.p.startContainer(ctx, e, name); err != nil {
		return cannot("start", mapErr(err))
	}
	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(stopped)
		defer end()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), backupStop)
		defer cancel()
		_ = b.p.stopContainer(ctx, e, name, backupGrace)
	})
	defer func() {
		if !stop() {
			<-stopped
		}
	}()
	cut := func(step string, code int, err error) (int, error) {
		if ctx.Err() == nil {
			cfg.Log.Warn("a backup container was cut", "area", c.Area, "step", step, "code", code, "err", err)
		}
		return 0, backup.ErrInterrupted
	}
	if err := demuxBoth(taker{c.Out, cancel}, taker{c.Err, cancel}, res.Body); err != nil {
		return cut("read", 0, err)
	}
	var w struct {
		StatusCode *int `json:"StatusCode"`
	}
	if err := e.do(alive, http.MethodPost, path+"/wait", nil, nil, &w); err != nil || w.StatusCode == nil || *w.StatusCode < 0 {
		return cut("wait", 0, err)
	}
	if *w.StatusCode > 128 {
		if ci, err := b.p.inspect(alive, e, name); err == nil && ctx.Err() == nil && ci.State.OOMKilled {
			cfg.Log.Warn("a backup container needed more memory than it may have", "area", c.Area, "code", *w.StatusCode)
			return 0, backup.ErrFailed
		}
		return cut("ended", *w.StatusCode, nil)
	}
	return *w.StatusCode, nil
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

func (b *Backups) fence(ctx context.Context, cancel context.CancelCauseFunc, e *engine, name, image string, c backup.Command) error {
	streams, err := b.p.wall(ctx, e, name, confined(image, "none", b.labels("fence", c.Area)), "sidecar", "fence", "proxy")
	if err != nil {
		return err
	}
	ready, ended := make(chan struct{}), make(chan struct{})
	a := fence.Addresses{Away: b.away, Dial: b.dial, Ready: sync.OnceFunc(func() { close(ready) })}
	for _, end := range c.Ends {
		a.Allowed = append(a.Allowed, net.JoinHostPort(end.Host, strconv.Itoa(end.Port)))
	}
	go func() {
		defer close(ended)
		defer func() { _ = streams.Close() }()
		err := a.Serve(ctx, streams)
		select {
		case <-ready:
		default:
			return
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

func (b *Backups) container(ctx context.Context, cfg Config, e *engine, image string, c backup.Command) (containerConfig, error) {
	cc := confined(image, "none", b.labels("helper", c.Area))
	cc.WorkingDir, cc.StopTimeout = backupDir+"/tmp", backupGrace
	hc := &cc.HostConfig
	hc.Memory, hc.MemorySwap, hc.PidsLimit, hc.NanoCpus = backupMemory, backupMemory, backupPids, backupCPUs
	hc.Mounts = []mount{{Type: "volume", Target: backupDir}, {Type: "volume", Source: b.cache(), Target: backupCache}}
	at := map[string]string{}
	for _, f := range c.Files {
		at[f.Name] = backupDir + "/files/" + f.Name
	}
	var self containerInfo
	if cfg.Self != "" && slices.ContainsFunc(c.Mounts, func(m backup.Mount) bool { return m.Folder != "" }) {
		var err error
		if self, err = b.p.inspect(ctx, e, cfg.Self); err != nil {
			return cc, err
		}
	}
	for _, m := range c.Mounts {
		at[m.Name] = backupMounts + m.Name
		to := mount{Type: "volume", Source: m.Volume, Target: at[m.Name], ReadOnly: !m.Write}
		if m.Volume != "" {
			to.Target += "/" + backup.VolumeFolder
			if !b.p.hasVolume(ctx, e, m.Volume) {
				return cc, errMissing
			}
			if m.Write {
				hc.CapAdd = slices.Clone(copyCaps)
			} else if len(hc.CapAdd) == 0 {
				hc.CapAdd = slices.Clone(readCaps)
			}
		} else {
			here, err := folderHere(m)
			if err != nil {
				return cc, err
			}
			if !here && m.Name == c.Dir {
				return cc, fs.ErrNotExist
			}
			if !here {
				continue
			}
			if to.Type, to.Source = "bind", m.Folder; cfg.Self != "" {
				if to.Source, err = onHost(self, m.Folder); err != nil {
					return cc, err
				}
			}
		}
		hc.Mounts = append(hc.Mounts, to)
	}
	word := func(w backup.Word) string {
		if w.Path == "" {
			return w.Text
		}
		return w.Text + at[w.Path]
	}
	if c.Dir != "" {
		cc.WorkingDir = at[c.Dir]
	}
	cc.Cmd = []string{"sidecar", "restic"}
	for _, a := range c.Args {
		cc.Cmd = append(cc.Cmd, word(a))
	}
	cc.Env = slices.Clone(backupEnv)
	for _, v := range c.Env {
		cc.Env = append(cc.Env, v.Name+"="+word(v.Value))
	}
	return cc, nil
}

// folderHere makes a folder that is written to. One that is only read may be missing: the run then finds nothing there
// and says so itself.
func folderHere(m backup.Mount) (bool, error) {
	if m.Write {
		if err := os.MkdirAll(m.Folder, 0o700); err != nil {
			return false, err
		}
	}
	fi, err := os.Stat(m.Folder)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err == nil && !fi.IsDir() {
		err = fs.ErrInvalid
	}
	return err == nil, err
}

// onHost turns a folder of the server's container into the host's. Podman follows links on the host, so there may be none.
func onHost(self containerInfo, folder string) (string, error) {
	folder = filepath.Clean(folder)
	from, to := "", ""
	for _, m := range self.Mounts {
		if d := path.Clean(m.Destination); (folder == d || strings.HasPrefix(folder, strings.TrimSuffix(d, "/")+"/")) && len(d) > len(to) {
			from, to = m.Source, d
		}
	}
	if from == "" {
		return "", fs.ErrNotExist
	}
	root, err := filepath.EvalSymlinks(to)
	if err != nil {
		return "", err
	}
	below := strings.TrimPrefix(folder, to)
	if real, err := filepath.EvalSymlinks(folder); err != nil || real != filepath.Join(root, below) {
		return "", fs.ErrInvalid
	}
	return path.Join(from, below), nil
}

// backupFiles leaves the folder of the volume itself to root: Podman takes its owner from here only the second time.
func backupFiles(files []backup.File, dirs ...string) []byte {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: "./", Mode: 0o755, ModTime: time.Unix(0, 0)})
	for _, dir := range dirs {
		_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: dir, Mode: 0o700, Uid: backupUser, Gid: backupUser, ModTime: time.Unix(0, 0)})
	}
	for _, f := range files {
		data := f.Data.Open()
		_ = tw.WriteHeader(&tar.Header{Name: "files/" + f.Name, Mode: 0o400, Size: int64(len(data)), Uid: backupUser, Gid: backupUser, ModTime: time.Unix(0, 0)})
		_, _ = io.WriteString(tw, data)
	}
	_ = tw.Close()
	return buf.Bytes()
}
