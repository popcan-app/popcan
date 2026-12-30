package docker

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

const (
	labelRunner = "app.popcan.runner"

	runnerUser = "65532:65532"
	runnerPids = 1024
	runnerCPUs = 2_000_000_000
	runnerTmp  = "rw,nosuid,nodev,noexec,mode=1777,size=256m"
	runnerStop = 30 * time.Second
)

// Runners starts the container skills run in and links the server to its standard streams.
type Runners struct {
	p     *Provider
	owner string

	mu   sync.Mutex
	live map[string]bool
}

// NewRunners takes the image from Config.Image. owner names this server for good, so servers that
// share an engine do not sweep each other's containers.
func NewRunners(owner string, cfg func(context.Context) Config) *Runners {
	return &Runners{p: New(cfg, time.Now), owner: owner, live: map[string]bool{}}
}

func runnerConfig(image, owner string, hostRAM int64) containerConfig {
	cc := containerConfig{Image: image, User: runnerUser, WorkingDir: "/tmp", Labels: map[string]string{labelRunner: owner}, OpenStdin: true, StdinOnce: true}
	hc := &cc.HostConfig
	hc.NetworkMode = "none"
	hc.CapDrop = []string{"ALL"}
	hc.SecurityOpt = []string{"no-new-privileges"}
	hc.ReadonlyRootfs = true
	hc.Tmpfs = map[string]string{"/tmp": runnerTmp}
	hc.PidsLimit = runnerPids
	hc.Memory = runnerLimit(hostRAM)
	hc.MemorySwap = hc.Memory
	hc.NanoCpus = runnerCPUs
	hc.AutoRemove = true
	hc.LogConfig = &logConfig{Type: "none"}
	hc.RestartPolicy.Name = "no"
	return cc
}

var (
	errRunnerImage  = errors.New("the image in the setting agents.image is not a valid image name")
	errRunnerPull   = errors.New("the image in the setting agents.image cannot be downloaded; check the setting and the server's internet access")
	errRunnerSigned = errors.New("the signature of the image in the setting agents.image does not fit, so it was not fetched; set it back to the default, or give an image of your own another name")
	errRunnerEngine = errors.New("Podman does not answer; popcan doctor says how to mend that") //nolint:staticcheck // a product name
	errRunnerStart  = errors.New("Podman did not start the container skills run in")            //nolint:staticcheck // a product name
)

func (r *Runners) Dial(ctx context.Context) (io.ReadWriteCloser, error) {
	c, e := r.p.config(ctx)
	if !validImageRef(c.Image) {
		return nil, errRunnerImage
	}
	if err := e.do(ctx, http.MethodGet, "/_ping", nil, nil, nil); err != nil {
		return nil, errRunnerEngine
	}
	if err := r.p.ensureImage(ctx, e, c.Image); errors.Is(err, devices.ErrUnsigned) {
		return nil, errRunnerSigned
	} else if err != nil {
		return nil, errRunnerPull
	}
	name := randomID("popcan-runner-")
	r.mu.Lock()
	r.live[name] = true
	r.mu.Unlock()
	if err := r.p.createContainer(ctx, e, name, runnerConfig(c.Image, r.owner, e.hostMemory(ctx))); err != nil {
		r.drop(e, name)
		return nil, errRunnerStart
	}
	path := "/containers/" + url.PathEscape(name)
	rw, err := e.duplex(ctx, path+"/attach", url.Values{"stream": {"1"}, "stdin": {"1"}, "stdout": {"1"}})
	if err != nil {
		r.drop(e, name)
		return nil, errRunnerStart
	}
	if err := r.p.startContainer(ctx, e, name); err != nil {
		_ = rw.Close()
		r.drop(e, name)
		return nil, errRunnerStart
	}
	out, in := io.Pipe()
	go func() { _ = in.CloseWithError(demux(in, rw)) }()
	return &runnerConn{Reader: out, Writer: rw, close: sync.OnceValue(func() error {
		_ = out.Close()
		err := rw.Close()
		r.drop(e, name)
		return err
	})}, nil
}

type runnerConn struct {
	io.Reader
	io.Writer
	close func() error
}

func (c *runnerConn) Close() error { return c.close() }

func (r *Runners) drop(e *engine, name string) {
	ctx, cancel := context.WithTimeout(context.Background(), runnerStop)
	defer cancel()
	_ = r.p.removeContainer(ctx, e, name)
	r.mu.Lock()
	delete(r.live, name)
	r.mu.Unlock()
}

// Sweep removes the containers an earlier run of this server left behind.
func (r *Runners) Sweep(ctx context.Context) error {
	_, e := r.p.config(ctx)
	var found []struct {
		ID    string   `json:"Id"`
		Names []string `json:"Names"`
	}
	q := mergeQ(filters(map[string][]string{"label": {labelRunner + "=" + r.owner}}), url.Values{"all": {"1"}})
	if err := e.do(ctx, http.MethodGet, "/containers/json", q, nil, &found); err != nil {
		return mapErr(err)
	}
	var errs []error
	for _, c := range found {
		if r.mine(c.Names) {
			continue
		}
		if err := r.p.removeContainer(ctx, e, c.ID); !errors.Is(err, devices.ErrExists) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (r *Runners) mine(names []string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, n := range names {
		if len(n) > 1 && r.live[n[1:]] {
			return true
		}
	}
	return false
}
