package docker

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
)

const (
	labelCarry     = "app.popcan.carry"
	labelCarrySide = "app.popcan.carry.side"
	roleCarry      = "carry"

	carrySocket = "carry.sock"
	carryMemory = 512 << 20
	carrySoft   = carryMemory * 2 / 3
	carryPids   = 256
	carryUp     = 30 * time.Second
	// carryMost is longer than any copy may take. A container that was forgotten ends then.
	carryMost = 26 * time.Hour
)

var _ devices.DataCarrier = (*Provider)(nil)

func carryName(id string) string { return "popcan-" + id + "-carry" }

func (c Config) carryDir(id string) string { return filepath.Join(c.Dir, "carry-"+id) }

// StartCarry runs the carrier in a container of Popcan's own with the data, the folder of its socket and no network. The
// side that gives can only read, and the phone may run beside it.
func (p *Provider) StartCarry(ctx context.Context, id string, x devices.Carry) (devices.Dial, error) {
	if !devices.ValidID(id) {
		return nil, devices.ErrNotFound
	}
	if x.Job == "" || x.Side != devices.Give && x.Side != devices.Take {
		return nil, devices.ErrInvalid
	}
	defer p.lock(id)()
	c, e := p.config(ctx)
	if c.Dir == "" || !canOpen {
		return nil, errors.ErrUnsupported
	}
	if !p.hasVolume(ctx, e, dataVolume(id)) {
		return nil, devices.ErrNotFound
	}
	if x.Side == devices.Take {
		if err := p.stoppedDevice(ctx, e, id); err != nil {
			return nil, err
		}
		if err := p.begin(ctx, c, e, id, x.Job); err != nil {
			return nil, err
		}
	} else if err := p.whole(ctx, c, e, id); err != nil {
		return nil, err
	}
	name, dir := carryName(id), c.carryDir(id)
	dial := func(ctx context.Context) (net.Conn, error) { return openSocket(ctx, dir, carrySocket) }
	there, err := p.inspect(ctx, e, name)
	if err != nil && !errors.Is(err, devices.ErrNotFound) {
		return nil, err
	}
	if l := there.Config.Labels; there.State.Running && l[labelCarry] == x.Job && l[labelCarrySide] == string(x.Side) {
		if n, err := dial(ctx); err == nil {
			_ = n.Close()
			return dial, nil
		}
	}
	// One of an earlier job must not go on writing beside this one.
	if err := p.dropCarry(ctx, c, e, id); err != nil {
		return nil, err
	}
	image, err := p.availableSidecar(ctx, c, e, id)
	if err != nil {
		return nil, err
	}
	run, err := p.socketFolder(ctx, c, e, dir)
	if err != nil {
		c.Log.Warn("the folder for a copy between machines cannot be made", "device", id, "err", err)
		return nil, devices.ErrUnavailable
	}
	if err := p.createContainer(ctx, e, name, carryConfig(image.ref, id, run, x)); err != nil {
		return nil, err
	}
	if err := e.softMemory(ctx, name, carrySoft); err != nil && ctx.Err() == nil {
		c.Log.Warn("a container that copies the phone has no soft limit of memory", "device", id, "err", err)
	}
	err = mapErr(p.startContainer(ctx, e, name))
	if err == nil {
		err = p.answers(ctx, e, name, dial)
	}
	if err != nil {
		_ = p.dropCarry(context.WithoutCancel(ctx), c, e, id)
		return nil, err
	}
	return dial, nil
}

func carryConfig(image, id, run string, x devices.Carry) containerConfig {
	cc := containerConfig{
		Image: image, User: "0:0",
		Cmd:    append([]string{"sidecar", "carry", string(x.Side), "-most", carryMost.String(), "-socket", carry.Sockets + "/" + carrySocket, "--"}, x.Deep...),
		Labels: map[string]string{labelDevice: id, labelRole: roleCarry, labelCarry: x.Job, labelCarrySide: string(x.Side)},
	}
	hc := &cc.HostConfig
	hc.NetworkMode = "none"
	hc.CapDrop = []string{"ALL"}
	hc.CapAdd = slices.Clone(carry.GiveRights)
	if x.Side == devices.Take {
		hc.CapAdd = slices.Clone(carry.TakeRights)
	}
	hc.SecurityOpt = []string{"no-new-privileges"}
	hc.ReadonlyRootfs = true
	hc.Tmpfs = map[string]string{"/tmp": "rw,noexec,nosuid,nodev,size=64m"}
	hc.Memory, hc.MemorySwap, hc.PidsLimit = carryMemory, carryMemory, carryPids
	hc.Mounts = []mount{
		{Type: "volume", Source: dataVolume(id), Target: carry.Data, ReadOnly: x.Side == devices.Give},
		{Type: "bind", Source: run, Target: carry.Sockets},
	}
	hc.LogConfig = cappedLog()
	hc.RestartPolicy.Name = "no"
	return cc
}

// socketFolder makes the folder both sides see and answers where it lies on the host. What the container makes in it
// gets the group of this process, which could not open the socket of root otherwise.
func (p *Provider) socketFolder(ctx context.Context, c Config, e *engine, dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := os.Chown(dir, -1, os.Getgid()); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, os.ModeSetgid|0o700); err != nil {
		return "", err
	}
	if c.Self == "" {
		return filepath.Abs(dir)
	}
	self, err := p.inspect(ctx, e, c.Self)
	if err != nil {
		return "", err
	}
	return onHost(self, dir)
}

func (p *Provider) answers(ctx context.Context, e *engine, name string, dial devices.Dial) error {
	ctx, stop := context.WithTimeout(ctx, carryUp)
	defer stop()
	for {
		if n, err := dial(ctx); err == nil {
			return n.Close()
		}
		select {
		case <-ctx.Done():
			return devices.ErrUnavailable
		case <-time.After(100 * time.Millisecond):
		}
		if there, err := p.inspect(ctx, e, name); err != nil {
			return err
		} else if !there.State.Running {
			return devices.ErrUnavailable
		}
	}
}

// EndCarry leaves the container of another job alone.
func (p *Provider) EndCarry(ctx context.Context, id, job string) error {
	if !devices.ValidID(id) {
		return devices.ErrNotFound
	}
	defer p.lock(id)()
	c, e := p.config(ctx)
	there, err := p.inspect(ctx, e, carryName(id))
	if errors.Is(err, devices.ErrNotFound) {
		return nil
	}
	if err != nil || there.Config.Labels[labelCarry] != job {
		return err
	}
	return p.dropCarry(ctx, c, e, id)
}

func (p *Provider) dropCarry(ctx context.Context, c Config, e *engine, id string) error {
	if err := p.removeContainer(ctx, e, carryName(id)); err != nil {
		return err
	}
	if c.Dir == "" {
		return nil
	}
	if err := os.RemoveAll(c.carryDir(id)); err != nil {
		// The container is gone and writes no more. What it left must not keep the phone from starting or going.
		c.Log.Warn("the folder of a copy between machines stays", "device", id, "err", err)
	}
	return nil
}

// dropTaker comes before anything else that writes into the data or runs on it.
func (p *Provider) dropTaker(ctx context.Context, c Config, e *engine, id string) error {
	there, err := p.inspect(ctx, e, carryName(id))
	if errors.Is(err, devices.ErrNotFound) {
		return nil
	}
	if err != nil || there.Config.Labels[labelCarrySide] != string(devices.Take) {
		return err
	}
	return p.dropCarry(ctx, c, e, id)
}

var errSocket = errors.New("docker: not a socket of this container")

func dialUnix(ctx context.Context, path string) (net.Conn, error) {
	var n net.Dialer
	return n.DialContext(ctx, "unix", path)
}
