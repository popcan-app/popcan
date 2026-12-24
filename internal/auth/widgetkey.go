package auth

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// WidgetPrefix starts a widget's key. Authenticate knows no such prefix, so a key is nobody anywhere else.
	WidgetPrefix = "pcw_"
	widgetScope  = "widgets.picture"
	widgetTouch  = time.Minute
)

// WidgetKey is what the owner sees of the key that opens the picture of one widget.
type WidgetKey struct {
	ID       string
	Created  int64
	LastUsed int64
	// Lapses is when the key ends if nobody uses it before then, 0 for never.
	Lapses int64
}

func keyOf(t db.ApiToken) WidgetKey {
	return WidgetKey{ID: t.ID, Created: t.CreatedAt, LastUsed: t.LastUsedAt.Int64, Lapses: t.ExpiresAt.Int64}
}

// lapse is when a key used now ends: the longest a token may live after its last use.
func (s *Service) lapse(ctx context.Context) sql.NullInt64 {
	idle := s.TokenMaxAge(ctx)
	return sql.NullInt64{Int64: s.now().Add(idle).Unix(), Valid: idle > 0}
}

// CreateWidgetKey makes the one key of a widget; the key it had before stops working.
func (s *Service) CreateWidgetKey(ctx context.Context, widget, name string) (string, WidgetKey, error) {
	name = strings.TrimSpace(name)
	if r := []rune(name); len(r) > maxTokenName {
		name = string(r[:maxTokenName])
	}
	token, err := NewToken(WidgetPrefix)
	if err != nil {
		return "", WidgetKey{}, err
	}
	hash := HashToken(token)
	t := db.CreateWidgetKeyParams{
		ID: "tok_" + hash[:12], Name: name, TokenHash: hash, Scopes: `["` + widgetScope + `"]`, CreatedAt: s.now().Unix(),
		ExpiresAt: s.lapse(ctx), Widget: sql.NullString{String: widget, Valid: true},
	}
	if err := s.q.CreateWidgetKey(ctx, t); err != nil {
		return "", WidgetKey{}, err
	}
	if err := s.q.DeleteWidgetKeys(ctx, db.DeleteWidgetKeysParams{Widget: t.Widget, Keep: t.ID}); err != nil {
		return "", WidgetKey{}, errors.Join(err, s.q.DeleteWidgetKeys(ctx, db.DeleteWidgetKeysParams{Widget: t.Widget}))
	}
	return token, keyOf(db.ApiToken{ID: t.ID, CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt}), nil
}

// WidgetKey is the key of a widget, false when it has none that works.
func (s *Service) WidgetKey(ctx context.Context, widget string) (WidgetKey, bool, error) {
	t, err := s.q.WidgetKey(ctx, sql.NullString{String: widget, Valid: true})
	if errors.Is(err, sql.ErrNoRows) {
		return WidgetKey{}, false, nil
	}
	if err != nil {
		return WidgetKey{}, false, err
	}
	if s.expired(t) {
		return WidgetKey{}, false, nil
	}
	return keyOf(t), true, nil
}

// OpenWidget checks a key for one widget and answers the key's id.
func (s *Service) OpenWidget(ctx context.Context, widget, token string) (string, error) {
	if !strings.HasPrefix(token, WidgetPrefix) || len(token) > 128 {
		return "", ErrUnauthorized
	}
	t, err := s.q.GetAPITokenByHash(ctx, HashToken(token))
	if err != nil || !t.Widget.Valid || t.Widget.String != widget || s.expired(t) {
		return "", ErrUnauthorized
	}
	if now := s.now(); now.Unix()-t.LastUsedAt.Int64 >= int64(widgetTouch/time.Second) {
		_ = s.q.UseWidgetKey(ctx, db.UseWidgetKeyParams{LastUsedAt: sql.NullInt64{Int64: now.Unix(), Valid: true}, ExpiresAt: s.lapse(ctx), ID: t.ID})
	}
	return t.ID, nil
}

func (s *Service) RevokeWidgetKey(ctx context.Context, widget string) error {
	return s.q.DeleteWidgetKeys(ctx, db.DeleteWidgetKeysParams{Widget: sql.NullString{String: widget, Valid: true}})
}
