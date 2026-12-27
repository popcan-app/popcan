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
	"strconv"

	"github.com/popcan-app/popcan/internal/devices"
)

const (
	halfPrefix = "half-"
	// roleHalf is an empty volume beside data that is being written over by a copy. The folder of this server can be put
	// back to an older state without the data, and the engine's volumes not.
	roleHalf = "half"
	// roleWhole is one beside data that a copy finished, or that was taken into use after one. While it is there, whatever
	// the folder says of a half copy is of an older time.
	roleWhole   = "whole"
	labelNumber = "app.popcan.placement"
)

var _ devices.CopyMarker = (*Provider)(nil)

func halfVolume(id string) string { return "popcan-" + id + "-half" }

func wholeVolume(id string) string { return "popcan-" + id + "-whole" }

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
	if err := p.removeVolume(ctx, e, halfVolume(id)); err != nil {
		return err
	}
	if err := p.createVolume(ctx, e, halfVolume(id), map[string]string{labelDevice: id, labelRole: roleHalf, labelCarry: job}); err != nil {
		return err
	}
	return p.removeVolume(ctx, e, wholeVolume(id))
}

// markOf takes the engine's word before that of the folder. A mark that cannot be read is an error and not a half copy: an
// old side that is one gets deleted.
func (p *Provider) markOf(ctx context.Context, c Config, e *engine, id string) (devices.Mark, error) {
	if c.Dir == "" {
		return devices.Mark{}, nil
	}
	labels, there, err := p.labelsOf(ctx, e, wholeVolume(id))
	if err != nil {
		return devices.Mark{}, err
	}
	if there {
		n, _ := strconv.ParseInt(labels[labelNumber], 10, 64)
		return devices.Mark{Job: labels[labelCarry], Number: max(0, n)}, nil
	}
	labels, there, err = p.labelsOf(ctx, e, halfVolume(id))
	if err != nil || there {
		return devices.Mark{Job: labels[labelCarry], Half: there}, err
	}
	b, err := os.ReadFile(c.half(id))
	if errors.Is(err, fs.ErrNotExist) {
		return devices.Mark{}, nil
	}
	if err != nil {
		c.Log.Warn("the mark of a copy of the phone could not be read", "device", id, "err", err)
		return devices.Mark{}, devices.ErrUnavailable
	}
	var m halfMark
	_ = json.Unmarshal(b, &m)
	return devices.Mark{Job: m.Job, Half: true}, nil
}

func (p *Provider) labelsOf(ctx context.Context, e *engine, volume string) (map[string]string, bool, error) {
	var v volumeInfo
	err := e.do(ctx, http.MethodGet, "/volumes/"+url.PathEscape(volume), nil, nil, &v)
	if errors.Is(err, errMissing) {
		return nil, false, nil
	}
	return v.Labels, err == nil, mapErr(err)
}

func (p *Provider) keepWhole(ctx context.Context, e *engine, id string, m devices.Mark) error {
	if err := p.removeVolume(ctx, e, wholeVolume(id)); err != nil {
		return err
	}
	return p.createVolume(ctx, e, wholeVolume(id), map[string]string{labelDevice: id, labelRole: roleWhole, labelCarry: m.Job, labelNumber: strconv.FormatInt(m.Number, 10)})
}

// whole refuses data that is not.
func (p *Provider) whole(ctx context.Context, c Config, e *engine, id string) error {
	m, err := p.markOf(ctx, c, e, id)
	if err == nil && m.Half {
		return devices.ErrUnfinished
	}
	return err
}

// forget is for data that is gone.
func (p *Provider) forget(ctx context.Context, c Config, e *engine, id string) error {
	if c.Dir == "" {
		return nil
	}
	return errors.Join(p.removeVolume(ctx, e, wholeVolume(id)), p.dropHalf(ctx, c, e, id))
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

func (p *Provider) Mark(ctx context.Context, id string) (devices.Mark, error) {
	if !devices.ValidID(id) {
		return devices.Mark{}, devices.ErrNotFound
	}
	c, e := p.config(ctx)
	return p.markOf(ctx, c, e, id)
}

func (p *Provider) Whole(ctx context.Context, id, job string) error {
	if !devices.ValidID(id) {
		return devices.ErrNotFound
	}
	defer p.lock(id)()
	c, e := p.config(ctx)
	m, err := p.markOf(ctx, c, e, id)
	if err != nil {
		return err
	}
	if !m.Half {
		// A power cut after the last try can have left the old mark beside the new one.
		return p.dropHalf(ctx, c, e, id)
	}
	if m.Job != job {
		return devices.ErrState
	}
	if err := p.dropTaker(ctx, c, e, id); err != nil {
		return err
	}
	if err := p.keepWhole(ctx, e, id, devices.Mark{Job: job}); err != nil {
		return err
	}
	return p.dropHalf(ctx, c, e, id)
}

func (p *Provider) Used(ctx context.Context, id string, number int64) error {
	if !devices.ValidID(id) {
		return devices.ErrNotFound
	}
	defer p.lock(id)()
	c, e := p.config(ctx)
	m, err := p.markOf(ctx, c, e, id)
	switch {
	case err != nil:
		return err
	case m.Half:
		return devices.ErrUnfinished
	case c.Dir == "" || m.Number >= number:
		return nil
	case !p.hasVolume(ctx, e, dataVolume(id)):
		return devices.ErrNotFound
	}
	// Until the new volume is there an old mark would count again.
	if err := p.dropHalf(ctx, c, e, id); err != nil {
		return err
	}
	return p.keepWhole(ctx, e, id, devices.Mark{Job: m.Job, Number: number})
}

func (p *Provider) DropCarry(ctx context.Context, id string) error {
	if !devices.ValidID(id) {
		return devices.ErrNotFound
	}
	defer p.lock(id)()
	c, e := p.config(ctx)
	return p.dropCarry(ctx, c, e, id)
}
