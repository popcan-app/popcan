package app

import (
	"context"
	"errors"
	"io"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/skillfiles"
	"github.com/popcan-app/popcan/internal/skills"
)

const (
	partSkill = "skill"
	partPage  = agentdata.KindPage
)

// partsWorkspace is where one skill or page of a backup goes.
type partsWorkspace struct {
	skills  *skills.Service
	data    *agentdata.Store
	storage *skillfiles.Store
}

func (w partsWorkspace) Here(ctx context.Context) ([]backup.WorkspacePart, error) {
	all, err := w.skills.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]backup.WorkspacePart, 0, len(all))
	for _, s := range all {
		out = append(out, backup.WorkspacePart{Kind: partSkill, What: s.Slug, Name: s.Meta.Name})
	}
	pages, err := w.skills.Pages()
	for _, name := range pages {
		out = append(out, backup.WorkspacePart{Kind: partPage, What: name})
	}
	return out, err
}

func (w partsWorkspace) Offer(ctx context.Context, work string, c backup.PartCode) error {
	var err error
	if c.Kind == partPage {
		err = w.skills.OfferPage(ctx, work, c.What, c.Files["index.tsx"])
	} else {
		err = w.skills.OfferSkill(ctx, work, c.What, c.Files)
	}
	if err != nil && (errors.Is(err, skills.ErrNotOffered) || errors.Is(err, skills.ErrInvalid)) {
		return errors.Join(backup.ErrNotOffered, err)
	}
	return err
}

func (w partsWorkspace) Unoffer(ctx context.Context, work string) error {
	return w.skills.Unoffer(ctx, work)
}

func (w partsWorkspace) Swap(kind, what string, f func() error) error {
	if kind == partPage {
		return w.data.Swap(agentdata.Owner{Kind: agentdata.KindPage, ID: what}, f)
	}
	return w.data.Swap(agentdata.Owner{Kind: "skill", ID: what}, func() error { return w.storage.Swap(f) })
}

// phoneMover carries the data of one app from and to the phone.
type phoneMover struct{ phone appDataPhone }

func (m phoneMover) Installed(ctx context.Context) (map[string]backup.AppFacts, error) {
	var out map[string]backup.AppFacts
	err := m.phone.Do(ctx, func(c *deviceapi.Client) error {
		if h := c.Hello(); !h.Has("appdata") || !h.Has(deviceapi.FeaturePackageSigners) {
			return backup.ErrOldImage
		}
		all, err := c.Packages(ctx, true)
		out = make(map[string]backup.AppFacts, len(all))
		for _, p := range all {
			out[p.Package] = backup.AppFacts{Version: p.VersionCode, Signers: p.Signers, Lineage: p.Lineage}
		}
		return err
	})
	return out, moveErr(err)
}

func (m phoneMover) Export(ctx context.Context, pkg string, w io.Writer) error {
	conn, err := m.phone.Socket(ctx, "appdata")
	if err != nil {
		return moveErr(err)
	}
	defer func() { _ = conn.Close() }()
	return moveErr(deviceapi.ExportApp(ctx, conn, pkg, []string{deviceapi.AppPartData, deviceapi.AppPartUserDE, deviceapi.AppPartKeystore}, w))
}

func (m phoneMover) Import(ctx context.Context, pkg string, size int64, keys bool, r io.Reader) error {
	conn, err := m.phone.Socket(ctx, "appdata")
	if err != nil {
		return moveErr(err)
	}
	defer func() { _ = conn.Close() }()
	parts := []string{deviceapi.AppPartData, deviceapi.AppPartUserDE}
	if keys {
		parts = append(parts, deviceapi.AppPartKeystore)
	}
	return moveErr(deviceapi.ImportApp(ctx, conn, pkg, parts, size, r))
}

func moveErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fleet.ErrNotRunning), errors.Is(err, deviceapi.ErrClosed):
		return errors.Join(backup.ErrPhoneAway, err)
	case deviceapi.Code(err) == "bad_params", deviceapi.Code(err) == "unsupported":
		return errors.Join(backup.ErrOldImage, err)
	}
	return err
}
