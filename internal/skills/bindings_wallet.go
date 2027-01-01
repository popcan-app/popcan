package skills

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/wallet"
)

func walletErr(err error) error {
	for _, k := range []error{wallet.ErrInvalid, wallet.ErrNotFound, wallet.ErrFull, wallet.ErrOwnerOnly, wallet.ErrUnavailable} {
		if errors.Is(err, k) {
			return fmt.Errorf("%w: %s", scripthost.ErrScript, errtext.Of(err))
		}
	}
	return toolErr(err)
}

type walletListOpts struct {
	Parent string `json:"parent"`
	Cursor string `json:"cursor"`
	Limit  int    `json:"limit"`
}

func walletKind(a []any) (wallet.Kind, error) {
	k, err := str(a, 0)
	if err != nil || !slices.Contains(wallet.Kinds, wallet.Kind(k)) {
		return "", errArgs
	}
	return wallet.Kind(k), nil
}

func walletOffers(a []any) (string, []wallet.Keyed, error) {
	card, err := str(a, 0)
	if err != nil {
		return "", nil, err
	}
	var offers []wallet.Keyed
	if err := into(a, 1, &offers); err != nil {
		return "", nil, errArgs
	}
	if n := len(offers); n > wallet.MaxOffers {
		return "", nil, fmt.Errorf("%w: a card takes at most %d offers, these are %d", scripthost.ErrScript, wallet.MaxOffers, n)
	}
	return card, offers, nil
}

// callerWalletOwner is the owner the toolbox keys a caller's own Wallet writes under.
func callerWalletOwner(c Caller) string {
	if c.owner() {
		return "owner:owner"
	}
	if c.Kind == "" || c.ID == "" {
		return ""
	}
	return c.Kind + ":" + c.ID
}

func walletModule(svc *wallet.Service, slug string) scripthost.Module {
	owner, by := "skill:"+slug, wallet.WalletActor{Kind: "skill", Name: slug}
	unavailable := func() error { return toolErr(agenttools.ErrUnavailable) }
	adopt := func(ctx context.Context, key string, kind wallet.Kind) (undo func(), err error) {
		undo = func() {}
		if strings.HasPrefix(key, "wal_") || kind == wallet.KindOffer {
			return undo, nil
		}
		from := callerWalletOwner(runFrom(ctx).caller)
		moved, err := svc.Adopt(ctx, from, owner, key, kind)
		if err != nil || !moved {
			return undo, err
		}
		return func() { _, _ = svc.Adopt(context.WithoutCancel(ctx), owner, from, key, kind) }, nil
	}
	return scripthost.Module{
		"list": {Need: "wallet.read", Call: func(ctx context.Context, a []any) (any, error) {
			kind, err := walletKind(a)
			if err != nil {
				return nil, err
			}
			var o walletListOpts
			if len(a) > 1 && a[1] != nil {
				if err := into(a, 1, &o); err != nil {
					return nil, err
				}
			}
			if svc == nil {
				return nil, unavailable()
			}
			l, err := svc.List(ctx, kind, o.Parent, o.Cursor, o.Limit, false)
			if err != nil {
				return nil, walletErr(err)
			}
			for i := range l.Items {
				l.Items[i] = l.Items[i].SeenBy(owner)
			}
			return l, nil
		}},
		"upsert": {Need: "wallet", Mutates: true, Call: func(ctx context.Context, a []any) (any, error) {
			var in wallet.Keyed
			if err := into(a, 0, &in); err != nil {
				return nil, err
			}
			if svc == nil {
				return nil, unavailable()
			}
			undo, err := adopt(ctx, in.Key, in.Kind)
			if err != nil {
				return nil, walletErr(err)
			}
			u, err := svc.Upsert(ctx, owner, in, by)
			if err != nil {
				undo()
				return nil, walletErr(err)
			}
			u.Item = u.Item.SeenBy(owner)
			return u, nil
		}},
		"offers": {Need: "wallet", Mutates: true, Call: func(ctx context.Context, a []any) (any, error) {
			card, offers, err := walletOffers(a)
			if err != nil {
				return nil, err
			}
			if svc == nil {
				return nil, unavailable()
			}
			undo, err := adopt(ctx, card, wallet.KindCard)
			if err != nil {
				return nil, walletErr(err)
			}
			res, err := svc.SetOffers(ctx, owner, card, offers, by)
			if err != nil {
				undo()
			}
			return res, walletErr(err)
		}},
		"remove": {Need: "wallet", Mutates: true, Call: func(ctx context.Context, a []any) (any, error) {
			ref, err := str(a, 0)
			if err != nil {
				return nil, err
			}
			if svc == nil {
				return nil, unavailable()
			}
			return nil, walletErr(svc.Remove(ctx, owner, ref, by))
		}},
	}
}

func testWalletModule() scripthost.Module {
	var mu sync.Mutex
	items := map[string]wallet.Keyed{}
	check := func(in wallet.Keyed) error {
		if !wallet.ValidKey(in.Key) {
			return fmt.Errorf("%w: bad key", scripthost.ErrScript)
		}
		if err := wallet.Validate(in.WalletInput); err != nil {
			return fmt.Errorf("%w: %s", scripthost.ErrScript, errtext.Of(err))
		}
		return nil
	}
	view := func(in wallet.Keyed) map[string]any {
		return map[string]any{"id": "wal_" + in.Key, "key": in.Key, "kind": in.Kind, "title": in.Title}
	}
	return scripthost.Module{
		"list": {Call: func(_ context.Context, a []any) (any, error) {
			kind, err := walletKind(a)
			if err != nil {
				return nil, err
			}
			mu.Lock()
			defer mu.Unlock()
			out := []map[string]any{}
			for _, k := range slices.Sorted(maps.Keys(items)) {
				if items[k].Kind == kind {
					out = append(out, view(items[k]))
				}
			}
			return map[string]any{"items": out}, nil
		}},
		"upsert": {Call: func(_ context.Context, a []any) (any, error) {
			var in wallet.Keyed
			if err := into(a, 0, &in); err != nil {
				return nil, err
			}
			if in.Kind == wallet.KindOffer && in.ParentID == "" && in.ParentKey != "" {
				in.ParentID = "wal_" + in.ParentKey
			}
			if err := check(in); err != nil {
				return nil, err
			}
			mu.Lock()
			defer mu.Unlock()
			_, had := items[in.Key]
			items[in.Key] = in
			return map[string]any{"item": view(in), "created": !had}, nil
		}},
		"offers": {Call: func(_ context.Context, a []any) (any, error) {
			card, offers, err := walletOffers(a)
			if err != nil {
				return nil, err
			}
			mu.Lock()
			of, known := items[card]
			mu.Unlock()
			ids := map[string]string{}
			for _, o := range offers {
				if c := o.Data.Category; known && c != "" && !slices.ContainsFunc(of.Data.Categories, func(k wallet.WalletCategory) bool { return k.ID == c }) {
					return nil, fmt.Errorf("%w: offer %q: the card has no category %q", scripthost.ErrScript, o.Key, c)
				}
				o.Kind, o.ParentID = wallet.KindOffer, "wal_"+card
				if err := check(o); err != nil {
					return nil, err
				}
				ids[o.Key] = "wal_" + o.Key
			}
			return map[string]any{"card": "wal_" + card, "added": []string{}, "updated": []string{}, "ended": []string{}, "ids": ids}, nil
		}},
		"remove": {Call: func(_ context.Context, a []any) (any, error) {
			ref, err := str(a, 0)
			if err != nil {
				return nil, err
			}
			mu.Lock()
			delete(items, ref)
			mu.Unlock()
			return nil, nil
		}},
	}
}
