package wallet

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

const tag = "Wallet"

func apiErr(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid item")
	case errors.Is(err, ErrFull):
		return huma.Error422UnprocessableEntity("too many items")
	case errors.Is(err, ErrUnavailable):
		return huma.Error503ServiceUnavailable("skill actions are not connected yet")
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

func Register(s *api.Server, svc *Service) {
	api.Register(s, op("wallet-summary", http.MethodGet, "/api/v1/wallet", "Counts per kind and what needs action, soonest first", "wallet.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body WalletSummary }, error) {
			r, err := svc.Summary(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body WalletSummary }{Body: r}, nil
		})
	api.Register(s, op("wallet-list", http.MethodGet, "/api/v1/wallet/items", "List items of one kind, newest first", "wallet.read"),
		func(ctx context.Context, in *struct {
			Kind   string `query:"kind" enum:"card,order,ticket,subscription,receipt,giftcard,pass,promo,offer" required:"true"`
			Parent string `query:"parent" maxLength:"40"`
			Cursor string `query:"cursor" maxLength:"128"`
			Limit  int    `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*struct{ Body WalletListResult }, error) {
			r, err := svc.List(ctx, Kind(in.Kind), in.Parent, in.Cursor, in.Limit)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body WalletListResult }{Body: r}, nil
		})
	api.Register(s, op("wallet-get", http.MethodGet, "/api/v1/wallet/items/{id}", "Get an item", "wallet.read"),
		func(ctx context.Context, in *idIn) (*itemOut, error) {
			it, err := svc.Get(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &itemOut{Body: it}, nil
		})
	api.Register(s, op("wallet-create", http.MethodPost, "/api/v1/wallet/items", "Add an item", "wallet.write"),
		func(ctx context.Context, in *struct{ Body WalletInput }) (*itemOut, error) {
			it, err := svc.Create(ctx, in.Body, actorOf(ctx))
			if err != nil {
				return nil, apiErr(err)
			}
			return &itemOut{Body: it}, nil
		})
	api.Register(s, op("wallet-update", http.MethodPut, "/api/v1/wallet/items/{id}", "Change an item", "wallet.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body WalletInput
		},
		) (*itemOut, error) {
			it, err := svc.Update(ctx, in.ID, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &itemOut{Body: it}, nil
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
			return &struct{}{}, apiErr(svc.Delete(ctx, in.ID))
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
	api.Register(s, op("wallet-act", http.MethodPost, "/api/v1/wallet/items/{id}/act", "Run the item's action (a skill function, owner session only)", "wallet.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
				return nil, huma.Error403Forbidden("owner only")
			}
			return &struct{}{}, apiErr(svc.RunAction(ctx, in.ID))
		})
}
