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
	"github.com/popcan-app/popcan/internal/tunnel/fence"
)

const (
	labelTunnel     = "app.popcan.tunnel"
	labelTunnelRole = labelTunnel + ".role"

	tunnelUser   = "65532:65532"
	tunnelMemory = 256 << 20
	tunnelPids   = 256
	tunnelCPUs   = 1_000_000_000
	tunnelDir    = "/run/popcan"
	tunnelKey    = "key"
	tunnelStop   = 30 * time.Second
)

// Tunnel runs the helper of the owner's tunnel, cloudflared, behind its fence: the helper shares the network of a second
// container that has none but its loopback, and all that leads out of there are the fence's standard streams.
type Tunnel struct {
	p     *Provider
	owner string
	image string
}

// NewTunnel takes the name of this server for good, as NewRunners does.
func NewTunnel(owner, image string, cfg func(context.Context) Config) *Tunnel {
	return &Tunnel{p: New(cfg, time.Now), owner: owner, image: image}
}

func tunnelConfig(owner, role, image, network string) containerConfig {
	return confined(image, network, map[string]string{labelTunnel: owner, labelTunnelRole: role})
}

// confined is a container that does one piece of work of the server and is trusted with nothing else.
func confined(image, network string, labels map[string]string) containerConfig {
	cc := containerConfig{Image: image, User: tunnelUser, WorkingDir: "/", Labels: labels}
	hc := &cc.HostConfig
	hc.NetworkMode = network
	hc.CapDrop = []string{"ALL"}
	hc.SecurityOpt = []string{"no-new-privileges"}
	hc.ReadonlyRootfs = true
	hc.PidsLimit = tunnelPids
	hc.Memory = tunnelMemory
	hc.MemorySwap = hc.Memory
	hc.NanoCpus = tunnelCPUs
	hc.LogConfig = &logConfig{Type: "none"}
	hc.RestartPolicy.Name = "no"
	return cc
}

// Prepare downloads the helper's image.
func (t *Tunnel) Prepare(ctx context.Context) error {
	_, e := t.p.config(ctx)
	return t.p.ensureImage(ctx, e, t.image)
}

// Run starts both containers, gives the fence's streams to carry and takes the containers away when carry or the helper
// ends. The key is in a file of the helper's own volume.
func (t *Tunnel) Run(ctx context.Context, key string, carry func(context.Context, io.ReadWriteCloser) error) error {
	c, e := t.p.config(ctx)
	image, err := t.p.wantedSidecar(ctx, c, e, true)
	if err != nil {
		return err
	}
	if err := t.p.ensureImage(ctx, e, t.image); err != nil {
		return err
	}
	name := randomID("popcan-tunnel-")
	walls, helper := name+"-fence", name
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), tunnelStop)
		defer cancel()
		_ = t.p.removeContainer(ctx, e, helper)
		_ = t.p.removeContainer(ctx, e, walls)
	}()
	streams, err := t.p.wall(ctx, e, walls, tunnelConfig(t.owner, "fence", image.ref, "none"), "sidecar", "fence")
	if err != nil {
		return err
	}
	defer func() { _ = streams.Close() }()

	hc := tunnelConfig(t.owner, "helper", t.image, "container:"+walls)
	hc.Cmd = fence.HelperArgs(tunnelDir + "/" + tunnelKey)
	hc.HostConfig.Mounts = []mount{{Type: "volume", Target: tunnelDir}}
	if err := t.p.createContainer(ctx, e, helper, hc); err != nil {
		return err
	}
	for _, files := range [][]byte{folderOf(""), filesArchive(map[string][]byte{tunnelKey: []byte(key)})} {
		if err := fill(ctx, e, helper, tunnelDir, files); err != nil {
			return mapErr(err)
		}
	}
	if err := t.p.startContainer(ctx, e, helper); err != nil {
		return mapErr(err)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ended := make(chan error, 2)
	go func() { ended <- carry(ctx, streams) }()
	go func() {
		err := e.do(ctx, http.MethodPost, "/containers/"+url.PathEscape(helper)+"/wait", nil, nil, nil)
		if err = mapErr(err); err == nil {
			err = devices.ErrState
		}
		ended <- err
	}()
	return <-ended
}

// wall starts a container with no network but its loopback and hands over its standard streams.
func (p *Provider) wall(ctx context.Context, e *engine, name string, cc containerConfig, cmd ...string) (io.ReadWriteCloser, error) {
	cc.Cmd, cc.OpenStdin, cc.StdinOnce = cmd, true, true
	if err := p.createContainer(ctx, e, name, cc); err != nil {
		return nil, err
	}
	rw, err := e.duplex(ctx, "/containers/"+url.PathEscape(name)+"/attach", url.Values{"stream": {"1"}, "stdin": {"1"}, "stdout": {"1"}})
	if err != nil {
		return nil, mapErr(err)
	}
	out, in := io.Pipe()
	streams := &runnerConn{Reader: out, Writer: rw, close: sync.OnceValue(func() error {
		_ = out.Close()
		return rw.Close()
	})}
	if err := p.startContainer(ctx, e, name); err != nil {
		_ = streams.Close()
		return nil, mapErr(err)
	}
	go func() { _ = in.CloseWithError(demux(in, rw)) }()
	return streams, nil
}

// Sweep removes the containers an earlier run of this server left behind.
func (t *Tunnel) Sweep(ctx context.Context) error {
	return t.p.sweep(ctx, labelTunnel, t.owner)
}

// sweep removes helpers before the fences they stand in.
func (p *Provider) sweep(ctx context.Context, label, owner string) error {
	_, e := p.config(ctx)
	var errs []error
	for _, role := range []string{"helper", "fence"} {
		var found []struct {
			ID string `json:"Id"`
		}
		q := mergeQ(filters(map[string][]string{"label": {label + "=" + owner, label + ".role=" + role}}), url.Values{"all": {"1"}})
		if err := e.do(ctx, http.MethodGet, "/containers/json", q, nil, &found); err != nil {
			return mapErr(err)
		}
		for _, c := range found {
			if err := p.removeContainer(ctx, e, c.ID); !errors.Is(err, devices.ErrExists) {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}
