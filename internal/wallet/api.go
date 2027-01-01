package wallet

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

const tag = "Wallet"

func apiErr(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrInvalid):
		if why, ok := strings.CutPrefix(err.Error(), ErrInvalid.Error()+": "); ok {
			return huma.Error422UnprocessableEntity("invalid item: " + why)
		}
		return huma.Error422UnprocessableEntity("invalid item")
	case errors.Is(err, ErrFull):
		return huma.Error422UnprocessableEntity("too many items")
	case errors.Is(err, ErrUnavailable):
		return huma.Error503ServiceUnavailable("not connected yet")
	case errors.Is(err, ErrBusy):
		return huma.Error409Conflict("this action was just started")
	case errors.Is(err, ErrPaused):
		return api.Coded(http.StatusConflict, "app_missing", strings.TrimPrefix(err.Error(), "wallet: "))
	case errors.Is(err, ErrNotApproved):
		return huma.Error403Forbidden("approve the current version of this skill function first")
	case errors.Is(err, ErrOwnerOnly):
		return huma.Error403Forbidden("only the owner can change or delete a sealed code")
	}
	return api.Err(err)
}

func actorOf(ctx context.Context) WalletActor {
	p, _ := api.PrincipalFrom(ctx)
	if p.Kind == "owner" {
		return WalletActor{Kind: "you"}
	}
	return WalletActor{Kind: "mcp", Name: p.TokenID}
}

func op(id, method, path, summary, scope string) huma.Operation {
	return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{tag}}, scope)
}

type idIn struct {
	ID string `path:"id" maxLength:"40"`
}

type itemOut struct{ Body WalletItem }

type Auth struct {
	SignIns api.SignIns
	Window  func(context.Context) time.Duration
	Now     func() time.Time
}

func (a Auth) recent(ctx context.Context) error {
	if a.SignIns == nil || a.Window == nil || a.Now == nil {
		return huma.Error403Forbidden("only the owner's own session can do this")
	}
	return api.RecentOwner(ctx, a.SignIns, a.Window(ctx), a.Now())
}

func ownerOnly(ctx context.Context) error {
	if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
		return huma.Error403Forbidden("owner only")
	}
	return nil
}

// runsNothing keeps functions out of what a lite token writes: the owner's press runs them with the owner's rights.
func runsNothing(ctx context.Context, in WalletInput) error {
	if p, _ := api.PrincipalFrom(ctx); p.Lite() && (deref(in.ActionRef) != "" || len(in.Actions) > 0) {
		return huma.Error403Forbidden("this token is for everyday tools: its items cannot run skill functions")
	}
	return nil
}

type WalletActInput struct {
	Action string `json:"action,omitempty" enum:"activate,cancel,cancelTrial,checkout,extend,redeem,refresh,return,stop,topUp,track,keepTrial,"`
}

type WalletSecret struct {
	Value string `json:"value"`
}

type secretOut struct {
	CacheControl string `header:"Cache-Control"`
	Body         WalletSecret
}

func Register(s *api.Server, svc *Service, auth Auth) {
	api.Register(s, op("wallet-summary", http.MethodGet, "/api/v1/wallet", "Counts per kind and what needs action, soonest first", "wallet.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body WalletSummary }, error) {
			r, err := svc.Summary(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			withCodes(r.Needs)
			return &struct{ Body WalletSummary }{Body: r}, nil
		})
	s.Mux.Handle("GET /api/v1/wallet/events", s.Raw("wallet.read", svc.stream))
	api.Register(s, op("wallet-changes", http.MethodGet, "/api/v1/wallet/changes", "A stamp that changes whenever the Wallet is written; the panel polls it to refresh", "wallet.read"),
		func(_ context.Context, _ *struct{}) (*struct{ Body WalletChanges }, error) {
			return &struct{ Body WalletChanges }{Body: svc.Changes()}, nil
		})
	api.Register(s, op("wallet-list", http.MethodGet, "/api/v1/wallet/items", "List items of one kind, newest first", "wallet.read"),
		func(ctx context.Context, in *struct {
			Kind   string `query:"kind" enum:"card,order,ticket,subscription,receipt,giftcard,pass,promo,offer" required:"true"`
			Parent string `query:"parent" maxLength:"40"`
			Cursor string `query:"cursor" maxLength:"128"`
			Limit  int    `query:"limit" minimum:"0" maximum:"200"`
			Live   bool   `query:"live" doc:"Leave out expired and archived items"`
		},
		) (*struct{ Body WalletListResult }, error) {
			r, err := svc.List(ctx, Kind(in.Kind), in.Parent, in.Cursor, in.Limit, in.Live)
			if err != nil {
				return nil, apiErr(err)
			}
			withCodes(r.Items)
			return &struct{ Body WalletListResult }{Body: r}, nil
		})
	api.Register(s, op("wallet-get", http.MethodGet, "/api/v1/wallet/items/{id}", "Get an item", "wallet.read"),
		func(ctx context.Context, in *idIn) (*itemOut, error) {
			it, err := svc.Get(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &itemOut{Body: WithCode(it)}, nil
		})
	api.Register(s, op("wallet-offers", http.MethodGet, "/api/v1/wallet/items/{id}/offers", "The live offers of a card, filtered, sorted and counted by the server", "wallet.read"),
		func(ctx context.Context, in *struct {
			ID       string `path:"id" maxLength:"40"`
			Type     string `query:"type" enum:"product,coupon,challenge,points,ticket"`
			Category string `query:"category" maxLength:"64"`
			Q        string `query:"q" maxLength:"200"`
			Sort     string `query:"sort" enum:"you,discount,ends,name" doc:"you, the default: personal ones, then the biggest discount, then the nearest end"`
			Ready    bool   `query:"ready" doc:"Only those ready for the owner: first what can be turned on, then what is on, then personal ones"`
			Offset   int    `query:"offset" minimum:"0" maximum:"100000"`
			Limit    int    `query:"limit" minimum:"0" maximum:"100" doc:"48 when left out"`
		},
		) (*struct{ Body WalletOffers }, error) {
			r, err := svc.Offers(ctx, in.ID, OffersQuery{Type: in.Type, Category: in.Category, Q: in.Q, Sort: in.Sort, Ready: in.Ready, Offset: in.Offset, Limit: in.Limit})
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body WalletOffers }{Body: r}, nil
		})
	api.Register(s, op("wallet-create", http.MethodPost, "/api/v1/wallet/items", "Add an item", "wallet.write"),
		func(ctx context.Context, in *struct{ Body WalletInput }) (*itemOut, error) {
			if err := runsNothing(ctx, in.Body); err != nil {
				return nil, err
			}
			it, err := svc.Create(ctx, in.Body, actorOf(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			return &itemOut{Body: WithCode(it)}, nil
		})
	api.Register(s, op("wallet-update", http.MethodPut, "/api/v1/wallet/items/{id}", "Change an item", "wallet.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body WalletInput
		},
		) (*itemOut, error) {
			if err := runsNothing(ctx, in.Body); err != nil {
				return nil, err
			}
			it, err := svc.Update(ctx, in.ID, in.Body, actorOf(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			return &itemOut{Body: WithCode(it)}, nil
		})
	api.Register(s, op("wallet-status", http.MethodPut, "/api/v1/wallet/items/{id}/status", "Mark an item done, for later, expired or archived", "wallet.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Status string `json:"status" enum:"active,done,later,expired,archived"`
			}
		},
		) (*struct{}, error) {
			return &struct{}{}, apiErr(svc.SetStatus(ctx, in.ID, in.Body.Status))
		})
	api.Register(s, op("wallet-delete", http.MethodDelete, "/api/v1/wallet/items/{id}", "Delete an item (and a card's offers)", "wallet.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			return &struct{}{}, apiErr(svc.Delete(ctx, in.ID, actorOf(ctx)))
		})
	api.Register(s, op("wallet-tx-list", http.MethodGet, "/api/v1/wallet/items/{id}/transactions", "Transactions of an item, newest first", "wallet.read"),
		func(ctx context.Context, in *struct {
			ID    string `path:"id" maxLength:"40"`
			Limit int    `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*struct{ Body []WalletTx }, error) {
			r, err := svc.Transactions(ctx, in.ID, in.Limit)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body []WalletTx }{Body: r}, nil
		})
	api.Register(s, op("wallet-tx-add", http.MethodPost, "/api/v1/wallet/items/{id}/transactions", "Record a transaction", "wallet.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body WalletTx
		},
		) (*struct{}, error) {
			return &struct{}{}, apiErr(svc.AddTx(ctx, in.ID, in.Body))
		})
	api.Register(s, op("wallet-act", http.MethodPost, "/api/v1/wallet/items/{id}/act", "Run one of the item's actions (a skill function, 403 until the owner approved it; owner session only; a recent sign-in for checkout, extend, redeem and topUp; a repeat within a minute is 409); keepTrial is handled here", "wallet.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body *WalletActInput
		},
		) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			action := ""
			if in.Body != nil {
				action = in.Body.Action
			}
			if MoneyAction(action) {
				if err := auth.recent(ctx); err != nil {
					return nil, err
				}
			}
			return &struct{}{}, apiErr(svc.RunAction(ctx, in.ID, action))
		})
	api.Register(s, op("wallet-open", http.MethodPost, "/api/v1/wallet/items/{id}/open", "Open the item's app on the phone (owner session only)", "wallet.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Open(ctx, in.ID))
		})
	api.Register(s, op("wallet-secret-reveal", http.MethodPost, "/api/v1/wallet/items/{id}/secret", "Reveal the item's sealed code (owner session; a recent sign-in for gift cards, cards and passes)", "wallet.read"),
		func(ctx context.Context, in *idIn) (*secretOut, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			it, err := svc.Get(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			if MoneyLike(it.Kind) {
				if err := auth.recent(ctx); err != nil {
					return nil, err
				}
			}
			v, err := svc.Reveal(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &secretOut{CacheControl: "no-store", Body: WalletSecret{Value: v}}, nil
		})
	api.Register(s, op("wallet-parcel", http.MethodGet, "/api/v1/wallet/parcel", "The parcel an order was read from, by its source (for example mail:<message id>)", "wallet.read"),
		func(ctx context.Context, in *struct {
			Source string `query:"source" maxLength:"160" required:"true"`
		},
		) (*struct{ Body WalletParcel }, error) {
			p, err := svc.ParcelBySource(ctx, in.Source)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body WalletParcel }{Body: p}, nil
		})
}
