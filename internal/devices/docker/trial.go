package docker

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

const (
	trialPrefix = "trial-"
	trialSuffix = ".json"
	trialLook   = 2 * time.Second
	trialStop   = time.Minute
	maxTrial    = 24 * time.Hour

	bootFile   = "/proc/sys/kernel/random/boot_id"
	uptimeFile = "/proc/uptime"
)

var _ devices.Trier = (*Provider)(nil)

// clock is what the end of a trial is measured with. Up goes on while the machine sleeps and nobody can set it.
type clock struct {
	boot func() (string, error)
	up   func() (time.Duration, error)
}

func hostClock() clock {
	return clock{
		boot: func() (string, error) {
			b, err := os.ReadFile(bootFile)
			return strings.TrimSpace(string(b)), err
		},
		up: func() (time.Duration, error) {
			b, err := os.ReadFile(uptimeFile)
			if err != nil {
				return 0, err
			}
			word, _, _ := strings.Cut(string(b), " ")
			s, err := strconv.ParseFloat(word, 64)
			return time.Duration(s * float64(time.Second)), err
		},
	}
}

// trial is a phone that stops at Up of the boot it was started in, and not later than Until of the machine's own clock,
// which also counts while a virtual machine is paused.
type trial struct {
	Boot  string        `json:"boot"`
	Up    time.Duration `json:"up"`
	Until time.Time     `json:"until"`
}

// left is how long a trial still has, nothing when that cannot be known.
func (p *Provider) left(x trial) time.Duration {
	boot, err := p.clock.boot()
	if err != nil || boot == "" || boot != x.Boot {
		return 0
	}
	up, err := p.clock.up()
	if err != nil {
		return 0
	}
	return max(0, min(x.Up-up, x.Until.Sub(p.now().Round(0))))
}

func (c Config) trial(id string) string {
	return filepath.Join(c.Dir, trialPrefix+id+trialSuffix)
}

// trialOf says whether there is one. A file that cannot be read is a trial that is over.
func (c Config) trialOf(id string) (x trial, on bool) {
	if c.Dir == "" {
		return trial{}, false
	}
	b, err := os.ReadFile(c.trial(id))
	if errors.Is(err, fs.ErrNotExist) {
		return trial{}, false
	}
	if err != nil || json.Unmarshal(b, &x) != nil {
		x = trial{}
	}
	return x, true
}

func (c Config) keepTrial(id string, x trial) error { return c.keep(c.trial(id), x) }

// keep is on the disk when it returns, whole or not at all.
func (c Config) keep(path string, x any) error {
	b, err := json.Marshal(x)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(c.Dir, "new-*")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return err
	}
	return errors.Join(synced(c.Dir), synced(filepath.Dir(c.Dir)))
}

func (c Config) dropTrial(id string) error {
	if c.Dir == "" {
		return nil
	}
	err := os.Remove(c.trial(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil {
		err = synced(c.Dir)
	}
	if err != nil {
		c.Log.Warn("a trial of the phone could not be taken off the disk", "device", id, "err", err)
		return devices.ErrUnavailable
	}
	return nil
}

func synced(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

// StartOnTrial does nothing while WatchTrials does not run: nobody would end the trial then.
func (p *Provider) StartOnTrial(ctx context.Context, id string, most time.Duration) error {
	if !devices.ValidID(id) {
		return devices.ErrNotFound
	}
	if most <= 0 || most > maxTrial {
		return devices.ErrInvalid
	}
	c, e := p.config(ctx)
	if c.Dir == "" {
		return errors.ErrUnsupported
	}
	if !p.watching.Load() {
		return devices.ErrUnavailable
	}
	boot, err := p.clock.boot()
	if err != nil || boot == "" {
		return errors.ErrUnsupported
	}
	up, err := p.clock.up()
	if err != nil {
		return errors.ErrUnsupported
	}
	// Waiting for the turn counts: the main machine does not know of it.
	x := trial{Boot: boot, Up: up + most, Until: p.now().Round(0).Add(most)}
	defer p.lock(id)()
	if _, err := p.inspect(ctx, e, androidName(id)); err != nil {
		return err
	}
	if err := c.keepTrial(id, x); err != nil {
		c.Log.Warn("a trial of the phone could not be written down", "device", id, "err", err)
		return devices.ErrUnavailable
	}
	within, stop := context.WithTimeout(ctx, p.left(x))
	defer stop()
	err = within.Err()
	if err == nil {
		if err = p.guardTrial(within, c, e, id, x); err != nil && ctx.Err() == nil {
			c.Log.Warn("nothing would end the trial of a phone without this process, so it does not begin", "device", id, "err", err)
			err = devices.ErrUnavailable
		}
	}
	if err == nil {
		err = p.start(within, c, e, id)
	}
	if err == nil && p.left(x) > 0 {
		return nil
	}
	if err == nil || ctx.Err() == nil && within.Err() != nil {
		err = devices.ErrState
	}
	// It is over from here on, so that WatchTrials goes on when this ends or fails.
	if err := c.keepTrial(id, trial{}); err != nil {
		c.Log.Warn("the end of a trial of the phone could not be written down", "device", id, "err", err)
	}
	return errors.Join(err, p.endTrial(context.WithoutCancel(ctx), c, e, id))
}

// ConfirmTrial is ErrState for a phone that is off by now.
func (p *Provider) ConfirmTrial(ctx context.Context, id string) error {
	if !devices.ValidID(id) {
		return devices.ErrNotFound
	}
	defer p.lock(id)()
	c, e := p.config(ctx)
	a, err := p.inspect(ctx, e, androidName(id))
	if err != nil {
		return err
	}
	x, on := c.trialOf(id)
	if !a.State.Running || on && p.left(x) <= 0 {
		return devices.ErrState
	}
	return p.dropTrial(ctx, c, e, id)
}

// OnTrial says that a phone stops by itself unless ConfirmTrial comes.
func (p *Provider) OnTrial(id string) bool {
	if !devices.ValidID(id) {
		return false
	}
	c, _ := p.config(context.Background())
	_, on := c.trialOf(id)
	return on
}

func (p *Provider) endTrial(ctx context.Context, c Config, e *engine, id string) error {
	if err := p.haltTrial(ctx, e, id); err != nil {
		return err
	}
	return p.dropTrial(ctx, c, e, id)
}

// WatchTrials ends the trials nobody confirmed until ctx ends, first of all those of before a restart. It needs nothing
// but the engine of this machine.
func (p *Provider) WatchTrials(ctx context.Context) {
	p.watching.Store(true)
	defer p.watching.Store(false)
	t := time.NewTicker(trialLook)
	defer t.Stop()
	failed := map[string]bool{}
	for {
		p.endTrials(ctx, failed)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (p *Provider) endTrials(ctx context.Context, failed map[string]bool) {
	c, e := p.config(ctx)
	if c.Dir == "" {
		return
	}
	list, err := os.ReadDir(c.Dir)
	if err != nil {
		return
	}
	for _, f := range list {
		name, ok := strings.CutPrefix(f.Name(), trialPrefix)
		id, isTrial := strings.CutSuffix(name, trialSuffix)
		if !ok || !isTrial || !devices.ValidID(id) {
			continue
		}
		err := func() error {
			defer p.lock(id)()
			x, on := c.trialOf(id)
			if !on || p.left(x) > 0 {
				return nil
			}
			c.Log.Warn("nobody confirmed the trial of a phone, so it stops", "device", id)
			return p.endTrial(ctx, c, e, id)
		}()
		if err != nil && !failed[id] && ctx.Err() == nil {
			c.Log.Warn("a phone on trial did not stop, which is tried again", "device", id, "err", err)
		}
		failed[id] = err != nil
	}
}
