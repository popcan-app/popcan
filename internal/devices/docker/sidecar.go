package docker

import (
	"context"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

const (
	sidecarPullWait    = time.Minute
	sidecarReplaceWait = time.Minute
)

type sidecarImage struct{ ref, id string }

func (i sidecarImage) runs(s containerInfo) bool {
	return sameImage(s.ImageID, i.id) || sameImage(s.Config.Labels[labelImage], i.id)
}

func (p *Provider) wantedSidecar(ctx context.Context, c Config, e *engine, pull bool) (sidecarImage, error) {
	if c.SidecarImage != "" {
		if !pull {
			id, err := p.imageID(ctx, e, c.SidecarImage)
			return sidecarImage{ref: c.SidecarImage, id: id}, err
		}
		if err := p.ensureImage(ctx, e, c.SidecarImage); err != nil {
			return sidecarImage{}, err
		}
		id, err := p.imageID(ctx, e, c.SidecarImage)
		return sidecarImage{ref: c.SidecarImage, id: id}, err
	}
	if c.Self == "" {
		return sidecarImage{}, devices.ErrUnavailable
	}
	self, err := p.inspect(ctx, e, c.Self)
	if err != nil || self.Config.Image == "" || self.ImageID == "" {
		return sidecarImage{}, devices.ErrUnavailable
	}
	image := sidecarImage{ref: self.Config.Image, id: self.ImageID}
	if id, err := p.imageID(ctx, e, image.ref); err != nil || !sameImage(id, image.id) {
		if _, err := p.imageID(ctx, e, image.id); err == nil {
			image.ref = image.id
		}
	}
	if !pull {
		_, err := p.imageID(ctx, e, image.ref)
		return image, err
	}
	return image, p.ensureImage(ctx, e, image.ref)
}

func (p *Provider) availableSidecar(ctx context.Context, c Config, e *engine, id string) (sidecarImage, error) {
	pull, cancel := context.WithTimeout(ctx, sidecarPullWait)
	defer cancel()
	image, err := p.wantedSidecar(pull, c, e, true)
	if err == nil {
		return image, nil
	}
	if s, ierr := p.inspect(ctx, e, sidecarName(id)); ierr == nil && s.Config.Image != "" {
		return sidecarImage{ref: s.Config.Image}, nil
	}
	return sidecarImage{}, err
}

func (p *Provider) ensureSidecar(ctx context.Context, c Config, e *engine, m meta) error {
	s, err := p.inspect(ctx, e, sidecarName(m.ID))
	missing := errors.Is(err, devices.ErrNotFound)
	if err != nil && !missing {
		return err
	}
	pull, cancel := context.WithTimeout(ctx, sidecarPullWait)
	defer cancel()
	image, err := p.wantedSidecar(pull, c, e, true)
	switch {
	case err != nil && missing:
		return err
	case err != nil:
		c.Log.Warn("sidecar image unavailable, keeping the old one", "device", m.ID)
		return nil
	case !missing && image.runs(s):
		return nil
	}
	if err := p.replaceSidecar(ctx, c, e, m, image); err != nil {
		return err
	}
	if !missing && s.ImageID != "" && !sameImage(s.ImageID, image.id) {
		_ = dropUnnamed(ctx, e, s.ImageID)
	}
	return nil
}

func (p *Provider) replaceSidecar(ctx context.Context, c Config, e *engine, m meta, image sidecarImage) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sidecarReplaceWait)
	defer cancel()
	if err := p.stopContainer(ctx, e, sidecarName(m.ID), 2); err != nil {
		return err
	}
	if err := p.removeContainer(ctx, e, sidecarName(m.ID)); err != nil {
		return err
	}
	if err := p.createContainer(ctx, e, sidecarName(m.ID), p.sidecarConfig(c, image, m)); err != nil {
		return err
	}
	c.Log.Info("sidecar replaced", "device", m.ID)
	return nil
}

func (p *Provider) PullSidecar(ctx context.Context) error {
	c, e := p.config(ctx)
	if c.SidecarImage == "" && c.Self == "" {
		return nil
	}
	pull, cancel := context.WithTimeout(ctx, sidecarPullWait)
	defer cancel()
	_, err := p.wantedSidecar(pull, c, e, true)
	return err
}

func (p *Provider) UpdateSidecar(ctx context.Context, id string) (bool, error) {
	if !devices.ValidID(id) {
		return false, devices.ErrNotFound
	}
	defer p.lock(id)()
	c, e := p.config(ctx)
	if c.SidecarImage == "" && c.Self == "" {
		return false, nil
	}
	a, err := p.inspect(ctx, e, androidName(id))
	if err != nil {
		return false, err
	}
	s, err := p.inspect(ctx, e, sidecarName(id))
	if err != nil {
		return false, err
	}
	if !a.State.Running || !s.State.Running {
		return false, nil
	}
	image, err := p.wantedSidecar(ctx, c, e, false)
	if err != nil || image.runs(s) {
		return false, err
	}
	if err := p.replaceSidecar(ctx, c, e, metaFrom(a), image); err != nil {
		return false, err
	}
	start, stop := context.WithTimeout(context.WithoutCancel(ctx), sidecarReplaceWait)
	defer stop()
	if err := mapErr(p.startContainer(start, e, sidecarName(id))); err != nil {
		return true, err
	}
	if s.ImageID != "" && !sameImage(s.ImageID, image.id) {
		_ = dropUnnamed(start, e, s.ImageID)
	}
	return true, nil
}
