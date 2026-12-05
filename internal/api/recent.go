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

func RecentOwner(ctx context.Context, s SignIns, window time.Duration, now time.Time) error {
	p, _ := PrincipalFrom(ctx)
	if p.Kind != "owner" {
		return huma.Error403Forbidden("only the owner's own session can do this")
	}
	at, err := s.SignedInAt(ctx, RequestFrom(ctx).Session)
	if err != nil || now.Sub(at) > window {
		return huma.NewError(http.StatusPreconditionRequired, "sign in again to continue")
	}
	return nil
}
