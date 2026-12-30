package helper

import (
	"context"
	"net/http"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
	appspec "github.com/popcan-app/popcan/internal/serverapps/spec"
)

// Successor is what turns a machine that helps into the main one, and what is left of one that was it. An order may
// come again after an answer that was lost, so each of them does nothing the second time and answers the same.
type Successor interface {
	Ground(ctx context.Context, a wire.MainGrounds) error
	// Fetch reads from wire.PortMain of the main machine through dial.
	Fetch(ctx context.Context, dial Dial, a wire.MainFetches, said func(devices.Fetched)) (wire.MainCopied, error)
	// Drop is devices.ErrState once the job began. After a nil this machine never begins it.
	Drop(ctx context.Context, a wire.MainDrops) error
	// Begin returns once the role is on the disk. The process ends soon after and begins anew as the main one.
	Begin(ctx context.Context, a wire.MainBegins) error
	Clear(ctx context.Context) error
	// Side is nil on a machine that has nothing to do with it.
	Side() *wire.MainSide
}

// Shelf answers the main machine at wire.PortShelf.
type Shelf interface {
	http.Handler
	// MayLead says whether this machine may become the main one, which could then delete what lies here.
	MayLead() bool
}

// AppPlans is an Apps that tells the plan of an app it has.
type AppPlans interface {
	Plan(ctx context.Context, app string) (appspec.Plan, error)
}

// WishRole asks root for the container of a server, with its ports, or for that of a helper.
func WishRole(dir string, server bool) error {
	word := "helper\n"
	if server {
		word = "server\n"
	}
	return files(dir).put(wishRole, []byte(word))
}

func (h *Helper) main(ctx context.Context, e *entry, args any) (any, error) {
	switch args.(type) {
	case wire.MainGrounds, wire.MainBegins:
		if h.o.Shelf != nil && !h.o.Shelf.MayLead() {
			h.o.Log.Warn("backups lie here, so this machine does not become the main one; if that is what you want, run: popcan shelf allow")
			return nil, wire.ErrShelf
		}
	}
	switch a := args.(type) {
	case wire.MainGrounds:
		return nil, h.o.Main.Ground(ctx, a)
	case wire.MainFetches:
		return h.o.Main.Fetch(ctx, h.dial, a, func(f devices.Fetched) { h.said(e, f) })
	case wire.MainDrops:
		return nil, h.o.Main.Drop(ctx, a)
	case wire.MainBegins:
		return nil, h.o.Main.Begin(ctx, a)
	case wire.MainClears:
		return nil, h.o.Main.Clear(ctx)
	}
	return nil, wire.ErrMessage
}
