package skills

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/bookings"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/wallet"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

// dryWrites keeps a dry run's reads real and checks its Wallet and widget writes without saving them.
func (s *Service) dryWrites(mods map[string]scripthost.Module, slug string) {
	if m, ok := mods["wallet"]; ok {
		dryWallet(m, s.deps.Wallet, "skill:"+slug)
	}
	if m, ok := mods["widgets"]; ok {
		dryWidgets(m)
	}
	if m, ok := mods["calendar"]; ok {
		dryCalendar(m)
	}
}

func swapCall(m scripthost.Module, name string, call func(ctx context.Context, a []any) (any, error)) {
	if f, ok := m[name]; ok {
		f.Call = call
		m[name] = f
	}
}

// dryCalendar answers as if the time were claimed.
func dryCalendar(m scripthost.Module) {
	swapCall(m, "book", func(_ context.Context, a []any) (any, error) {
		o, _, err := bookingInput(a)
		if err != nil {
			return nil, err
		}
		status := bookings.Requested
		if o.Confirm != nil && !*o.Confirm {
			status = bookings.Booked
		}
		return bookings.Result{Status: status}, nil
	})
}

const dryIDPrefix = "wal_dry_"

func dryWallet(m scripthost.Module, svc *wallet.Service, owner string) {
	var mu sync.Mutex
	made := map[string]bool{}
	pending := func(ref string) bool {
		mu.Lock()
		defer mu.Unlock()
		return made[ref]
	}
	record := func(key string) string {
		id := dryIDPrefix + key
		mu.Lock()
		made[key], made[id] = true, true
		mu.Unlock()
		return id
	}
	swapCall(m, "upsert", func(ctx context.Context, a []any) (any, error) {
		var in wallet.Keyed
		if err := into(a, 0, &in); err != nil {
			return nil, err
		}
		if svc == nil {
			return nil, toolErr(agenttools.ErrUnavailable)
		}
		if in.ParentKey != "" && pending(in.ParentKey) || in.ParentID != "" && pending(in.ParentID) {
			if !wallet.ValidKey(in.Key) || in.ParentID != "" && in.ParentKey != "" {
				return nil, fmt.Errorf("%w: bad key or parent", scripthost.ErrScript)
			}
			if err := wallet.Validate(in.WalletInput); err != nil {
				return nil, walletErr(err)
			}
			parent := in.ParentID
			if parent == "" {
				parent = dryIDPrefix + in.ParentKey
			}
			return wallet.Upserted{Item: wallet.WalletItem{ID: record(in.Key), Kind: in.Kind, ParentID: parent, Title: in.Title, Key: in.Key}, Created: true}, nil
		}
		u, err := svc.CheckUpsert(ctx, owner, in)
		if err != nil {
			return nil, walletErr(err)
		}
		if u.Created {
			u.Item.ID = record(in.Key)
		}
		return u, nil
	})
	swapCall(m, "offers", func(ctx context.Context, a []any) (any, error) {
		card, offers, err := walletOffers(a)
		if err != nil {
			return nil, err
		}
		if svc == nil {
			return nil, toolErr(agenttools.ErrUnavailable)
		}
		if pending(card) && !strings.HasPrefix(card, dryIDPrefix) {
			card = dryIDPrefix + card
		}
		res, err := svc.CheckOffers(ctx, owner, card, offers, pending(card))
		return res, walletErr(err)
	})
	swapCall(m, "remove", func(ctx context.Context, a []any) (any, error) {
		ref, err := str(a, 0)
		if err != nil {
			return nil, err
		}
		if svc == nil {
			return nil, toolErr(agenttools.ErrUnavailable)
		}
		if pending(ref) {
			return nil, nil
		}
		r, err := svc.Resolve(ctx, owner, ref)
		if err != nil || r.ExtOwner != owner {
			return nil, walletErr(wallet.ErrNotFound)
		}
		return nil, nil
	})
}

func dryWidgets(m scripthost.Module) {
	swapCall(m, "define", func(_ context.Context, a []any) (any, error) {
		id, err := str(a, 0)
		if err != nil {
			return nil, err
		}
		var def widgets.Definition
		if err := intoWidget(a, 1, &def); err != nil {
			return nil, err
		}
		if err := def.Validate(); err != nil {
			return nil, toolErr(err)
		}
		return map[string]any{"id": id, "dryRun": true}, nil
	})
	swapCall(m, "update", func(_ context.Context, a []any) (any, error) {
		if _, err := str(a, 0); err != nil {
			return nil, err
		}
		var blocks widgetdef.Blocks
		if err := intoWidget(a, 1, &blocks); err != nil {
			return nil, err
		}
		face, err := optFace(a, 2)
		if err != nil {
			return nil, err
		}
		if err := widgets.ValidateBlocks(face, blocks); err != nil {
			return nil, toolErr(err)
		}
		return map[string]any{"dryRun": true}, nil
	})
	swapCall(m, "remove", func(_ context.Context, a []any) (any, error) {
		_, err := str(a, 0)
		return nil, err
	})
}
