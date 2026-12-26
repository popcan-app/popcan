package docker

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"

	"github.com/popcan-app/popcan/internal/devices"
)

const (
	halfPrefix = "half-"
	// roleHalf is an empty volume beside data that is being written over by a copy. The folder of this server can be put
	// back to an older state without the data, and the engine's volumes not.
	roleHalf = "half"
)

var _ devices.CopyMarker = (*Provider)(nil)

func halfVolume(id string) string { return "popcan-" + id + "-half" }

func (c Config) half(id string) string { return filepath.Join(c.Dir, halfPrefix+id+trialSuffix) }

type halfMark struct {
	Job string `json:"job"`
}

// begin is on the disk when it returns, before anything is written over.
func (p *Provider) begin(ctx context.Context, c Config, e *engine, id, job string) error {
	if err := c.keep(c.half(id), halfMark{job}); err != nil {
		c.Log.Warn("a copy of the phone could not be written down, so it does not begin", "device", id, "err", err)
		return devices.ErrUnavailable
	}
	return p.createVolume(ctx, e, halfVolume(id), map[string]string{labelDevice: id, labelRole: roleHalf})
}

// halfOf answers whose copy it is, and nothing for a mark without a job. A mark that cannot be read is an error and not a
// half copy: an old side that is one gets deleted.
func (p *Provider) halfOf(ctx context.Context, c Config, e *engine, id string) (job string, half bool, err error) {
	if c.Dir == "" {
		return "", false, nil
	}
	b, err := os.ReadFile(c.half(id))
	if err == nil {
		var m halfMark
		_ = json.Unmarshal(b, &m)
		return m.Job, true, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		c.Log.Warn("the mark of a copy of the phone could not be read", "device", id, "err", err)
		return "", false, devices.ErrUnavailable
	}
	err = e.do(ctx, http.MethodGet, "/volumes/"+url.PathEscape(halfVolume(id)), nil, nil, nil)
	if errors.Is(err, errMissing) {
		return "", false, nil
	}
	return "", err == nil, mapErr(err)
}

// whole refuses data that is not.
func (p *Provider) whole(ctx context.Context, c Config, e *engine, id string) error {
	_, half, err := p.halfOf(ctx, c, e, id)
	if err == nil && half {
		return devices.ErrUnfinished
	}
	return err
}

func (p *Provider) dropHalf(ctx context.Context, c Config, e *engine, id string) error {
	if c.Dir == "" {
		return nil
	}
	if err := p.removeVolume(ctx, e, halfVolume(id)); err != nil {
		return err
	}
	err := os.Remove(c.half(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil {
		err = synced(c.Dir)
	}
	if err != nil {
		c.Log.Warn("the mark of a copy of the phone could not be taken off", "device", id, "err", err)
		return devices.ErrUnavailable
	}
	return nil
}

func (p *Provider) Half(ctx context.Context, id string) (bool, error) {
	if !devices.ValidID(id) {
		return false, devices.ErrNotFound
	}
	c, e := p.config(ctx)
	_, half, err := p.halfOf(ctx, c, e, id)
	return half, err
}

func (p *Provider) Whole(ctx context.Context, id, job string) error {
	if !devices.ValidID(id) {
		return devices.ErrNotFound
	}
	defer p.lock(id)()
	c, e := p.config(ctx)
	of, half, err := p.halfOf(ctx, c, e, id)
	if err != nil || !half {
		return err
	}
	if of != job {
		return devices.ErrState
	}
	if err := p.dropTaker(ctx, c, e, id); err != nil {
		return err
	}
	return p.dropHalf(ctx, c, e, id)
}

func (p *Provider) DropCarry(ctx context.Context, id string) error {
	if !devices.ValidID(id) {
		return devices.ErrNotFound
	}
	defer p.lock(id)()
	c, e := p.config(ctx)
	return p.dropCarry(ctx, c, e, id)
}
