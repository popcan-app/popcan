package api

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

type SignIns interface {
	SignedInAt(ctx context.Context, token string) (time.Time, error)
}

// OwnerOnly refuses everyone but the owner's own session.
func OwnerOnly(ctx context.Context) error {
	if p, _ := PrincipalFrom(ctx); p.Kind != "owner" {
		return huma.Error403Forbidden("only the owner's own session can do this")
	}
	return nil
}

func RecentOwner(ctx context.Context, s SignIns, window time.Duration, now time.Time) error {
	if err := OwnerOnly(ctx); err != nil {
		return err
	}
	at, err := s.SignedInAt(ctx, RequestFrom(ctx).Session)
	if err != nil || now.Sub(at) > window {
		return huma.NewError(http.StatusPreconditionRequired, "sign in again to continue")
	}
	return nil
}
