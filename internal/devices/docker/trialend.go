package docker

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

// roleTrial is the container that ends a trial.
const roleTrial = "trial"

// trialSocket is where the container that ends a trial finds the engine.
const trialSocket = "/engine.sock"

func trialName(id string) string { return "popcan-" + id + "-trial" }

type trialJob struct {
	ID string `json:"id"`
	trial
}

// guardTrial starts a container that ends the trial also when this process does not live until then.
func (p *Provider) guardTrial(ctx context.Context, c Config, e *engine, id string, x trial) error {
	if strings.HasPrefix(c.Socket, "http://") {
		c.Log.Warn("the engine has no socket on this machine, so only this process ends the trial of a phone", "device", id)
		return nil
	}
	socket, err := filepath.EvalSymlinks(strings.TrimPrefix(c.Socket, "unix://"))
	if c.Self != "" {
		self, serr := p.inspect(ctx, e, c.Self)
		if serr != nil {
			return serr
		}
		socket, err = onHost(self, strings.TrimPrefix(c.Socket, "unix://"))
	}
	if err != nil {
		return err
	}
	image, err := p.availableSidecar(ctx, c, e, id)
	if err != nil {
		return err
	}
	job, err := json.Marshal(trialJob{id, x})
	if err != nil {
		return err
	}
	cc := containerConfig{Image: image.ref, Cmd: []string{"sidecar", "trial", string(job)}, User: "0:0", Labels: map[string]string{labelDevice: id, labelRole: roleTrial}}
	hc := &cc.HostConfig
	hc.NetworkMode = "none"
	hc.CapDrop = []string{"ALL"}
	hc.SecurityOpt = []string{"no-new-privileges"}
	hc.ReadonlyRootfs = true
	hc.PidsLimit = 64
	hc.Mounts = []mount{{Type: "bind", Source: socket, Target: trialSocket}}
	hc.LogConfig = cappedLog()
	hc.RestartPolicy.Name = "no"
	if err := p.removeContainer(ctx, e, trialName(id)); err != nil {
		return err
	}
	if err := p.createContainer(ctx, e, trialName(id), cc); err != nil {
		return err
	}
	return p.startContainer(ctx, e, trialName(id))
}

// dropTrial keeps the file until the container is gone, which would stop a phone nobody wants to stop.
func (p *Provider) dropTrial(ctx context.Context, c Config, e *engine, id string) error {
	if _, on := c.trialOf(id); !on {
		return nil
	}
	if err := p.removeContainer(ctx, e, trialName(id)); err != nil {
		return err
	}
	return c.dropTrial(id)
}

// EndTrial waits for the end of one trial inside a container of its own and stops the phone then.
func EndTrial(ctx context.Context, job string, log *slog.Logger) error {
	p := New(func(context.Context) Config { return Config{Socket: trialSocket, Log: log} }, nil)
	return p.awaitTrial(ctx, job, trialLook)
}

func (p *Provider) awaitTrial(ctx context.Context, job string, look time.Duration) error {
	var j trialJob
	if err := json.Unmarshal([]byte(job), &j); err != nil || !devices.ValidID(j.ID) {
		return errors.Join(devices.ErrInvalid, err)
	}
	c, e := p.config(ctx)
	for {
		if left := p.left(j.trial); left > 0 {
			look = min(look, left)
		} else if err := p.haltTrial(ctx, e, j.ID); err == nil {
			return nil
		} else {
			c.Log.Warn("a phone on trial did not stop, which is tried again", "device", j.ID, "err", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(look):
		}
	}
}

// haltTrial stops the phone itself first: a sidecar that hangs must not keep it going.
func (p *Provider) haltTrial(ctx context.Context, e *engine, id string) error {
	ctx, cancel := context.WithTimeout(ctx, trialStop)
	defer cancel()
	return errors.Join(p.stopContainer(ctx, e, androidName(id), androidStop), p.stopContainer(ctx, e, sidecarName(id), 2))
}
