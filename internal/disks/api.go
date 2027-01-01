package disks

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

const base = "/api/v1/disks"

type (
	path struct {
		ID string `path:"id" pattern:"^[0-9a-f-]{36}$"`
	}
	with[T any] struct {
		ID   string `path:"id" pattern:"^[0-9a-f-]{36}$"`
		Body T
	}
	body[T any]  struct{ Body T }
	reply[T any] struct{ Body T }
)

func op(id, method, at, summary string) huma.Operation {
	return huma.Operation{OperationID: id, Method: method, Path: base + at, Summary: summary, Tags: []string{"Disks"}}
}

// owners is an operation nobody but the owner's own session may use, asked by may.
func owners[I, O any](s *api.Server, o huma.Operation, may func(context.Context) error, do func(context.Context, *I) (O, error)) {
	api.Register(s, o, func(ctx context.Context, in *I) (*reply[O], error) {
		if err := may(ctx); err != nil {
			return nil, err
		}
		v, err := do(ctx, in)
		if err != nil {
			return nil, apiErr(err)
		}
		return &reply[O]{v}, nil
	})
}

// Register adds the operations. recent refuses anybody but the owner who signed in a moment ago.
func Register(s *api.Server, svc *Service, recent func(context.Context) error) {
	api.Register(s, api.Scoped(op("disks-list", http.MethodGet, "", "The disks of each server: how they are, what lies on them, and drives that are not used yet"), "settings.read"),
		func(ctx context.Context, _ *struct{}) (*reply[DiskList], error) {
			v, err := svc.List(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			if api.OwnerOnly(ctx) != nil {
				v = v.forOthers()
			}
			return &reply[DiskList]{v}, nil
		})
	owners(s, op("disks-orders", http.MethodGet, "/orders", "What was ordered for the disks and how it ended, the newest first, with every erase (owner session only)"), api.OwnerOnly,
		func(ctx context.Context, in *struct {
			Disk string `query:"disk" maxLength:"36" doc:"Only those of this disk"`
		},
		) ([]DiskOrder, error) {
			return svc.Orders(ctx, in.Disk)
		})
	owners(s, op("disks-look", http.MethodPost, "/look", "Look for disks anew and ask them for their health (owner session only)"), api.OwnerOnly,
		func(ctx context.Context, in *body[DiskWhich]) (DiskOrder, error) {
			return svc.Look(ctx, in.Body.Machine)
		})
	owners(s, op("disks-guest", http.MethodPost, "/guest", "Open a drive to look at it; nothing on it is changed (owner session only)"), api.OwnerOnly,
		func(ctx context.Context, in *body[DiskGuestInput]) (DiskOrder, error) {
			return svc.OpenGuest(ctx, in.Body)
		})
	owners(s, op("disks-guest-close", http.MethodPost, "/guest/close", "Close the drive that is open to look at (owner session only)"), api.OwnerOnly,
		func(ctx context.Context, in *body[DiskWhich]) (DiskOrder, error) {
			return svc.CloseGuest(ctx, in.Body.Machine)
		})
	owners(s, op("disks-erase", http.MethodPost, "/erase", "Erase one drive and use it from then on; everything on it is gone (owner session signed in recently)"), recent,
		func(ctx context.Context, in *body[DiskEraseInput]) (DiskOrder, error) {
			return svc.Erase(ctx, in.Body)
		})
	api.Register(s, op("disks-set", http.MethodPut, "/{id}", "Name a disk, and say what it is for and whether it comes and goes (owner session only)"),
		func(ctx context.Context, in *with[DiskChange]) (*struct{}, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			return nil, apiErr(svc.Set(ctx, in.ID, in.Body))
		})
	owners(s, op("disks-check", http.MethodPost, "/{id}/check", "Read a disk through and find damaged files; takes hours (owner session only)"), api.OwnerOnly,
		func(ctx context.Context, in *path) (DiskOrder, error) { return svc.CheckDisk(ctx, in.ID) })
	owners(s, op("disks-use", http.MethodPost, "/{id}/use", "Use a disk of a Popcan with what is on it, or one that was taken out again; erases nothing (owner session signed in recently)"), recent,
		func(ctx context.Context, in *with[DiskUseInput]) (DiskOrder, error) {
			return svc.Use(ctx, in.ID, in.Body)
		})
	owners(s, op("disks-close", http.MethodPost, "/{id}/close", "Take a disk out, so that it can be unplugged once the order ended with ok (owner session signed in recently)"), recent,
		func(ctx context.Context, in *with[DiskCloseInput]) (DiskOrder, error) {
			return svc.Close(ctx, in.ID, in.Body.Anyway)
		})
	owners(s, op("disks-forget", http.MethodPost, "/{id}/forget", "Wait for a disk no longer; erases nothing (owner session signed in recently)"), recent,
		func(ctx context.Context, in *path) (DiskOrder, error) { return svc.Forget(ctx, in.ID) })
}

// forOthers leaves out what tells one drive from another and every word somebody else may have written on it.
func (l DiskList) forOthers() DiskList {
	drives := func(all []DiskDrive) []DiskDrive {
		all = slices.Clone(all)
		for i := range all {
			v := &all[i]
			v.Print, v.Serial, v.Maker, v.Model = "", "", "", ""
			v.Parts = slices.Clone(v.Parts)
			for j := range v.Parts {
				v.Parts[j].Label = ""
			}
		}
		return all
	}
	l.Servers = slices.Clone(l.Servers)
	for i := range l.Servers {
		v := &l.Servers[i]
		v.Guest, v.New, v.Disks = nil, drives(v.New), slices.Clone(v.Disks)
		for j := range v.Disks {
			v.Disks[j].Drives, v.Disks[j].Damaged = drives(v.Disks[j].Drives), []string{}
		}
		if v.Order != nil {
			o := *v.Order
			o.Drive = nil
			v.Order = &o
		}
	}
	return l
}

func apiErr(err error) error {
	for _, e := range []struct {
		is           error
		code, detail string
	}{
		{ErrNoRoot, "unavailable", "nothing on this server takes care of its disks; run setup.sh of a new version there"},
		{ErrAway, "away", "the server does not answer"},
		{ErrNotReady, "not-ready", "the disk is not connected or takes no changes"},
		{ErrDoing, "doing", "the server is at another order; try again when it is done"},
		{ErrWorking, "working", "the disk is being checked or copied to; try again when that is done"},
		{ErrUsedBy, "used-by", "something lies on this disk"},
		{ErrUnclear, "unclear", "what lies on this disk cannot be read now; try again in a minute"},
		{ErrName, "name", "another disk of this server has this name"},
		{ErrChanged, "changed", "this is another disk than the one shown; look again"},
		{ErrUsed, "used", "this disk is in use and is not erased"},
		{ErrDouble, "double", "two disks look the same; unplug the one to keep and look again"},
	} {
		if errors.Is(err, e.is) {
			return api.Coded(http.StatusConflict, e.code, e.detail)
		}
	}
	switch {
	case errors.Is(err, ErrNotBuilt):
		return api.Coded(http.StatusNotImplemented, "not-built", "this version of Popcan cannot do this yet")
	case errors.Is(err, ErrTyped):
		return api.Coded(http.StatusUnprocessableEntity, "typed", "the characters do not fit this disk")
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("there is no such disk")
	case errors.Is(err, ErrNoMachine):
		return huma.Error404NotFound("there is no such server")
	}
	return api.Err(err)
}
