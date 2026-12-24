package auth

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

func widgetRow(t *testing.T, s *Service, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if err := s.q.InsertWidget(t.Context(), db.InsertWidgetParams{ID: id, Owner: "skill:x", Title: id, Blocks: "[]", Size: "s"}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAWidgetKeyOpensOneWidgetAndNothingElse(t *testing.T) {
	s, _ := newSvc(t)
	ctx := t.Context()
	widgetRow(t, s, "tide", "wallet")
	key, k, err := s.CreateWidgetKey(ctx, "tide", strings.Repeat("Ж", 500))
	if err != nil || !strings.HasPrefix(key, WidgetPrefix) {
		t.Fatal(key, err)
	}
	if id, err := s.OpenWidget(ctx, "tide", key); err != nil || id != k.ID {
		t.Fatal(id, err)
	}
	if _, err := s.OpenWidget(ctx, "wallet", key); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("another widget: %v", err)
	}
	for _, v := range []string{key, APIPrefix + strings.TrimPrefix(key, WidgetPrefix), SessionPrefix + strings.TrimPrefix(key, WidgetPrefix)} {
		if _, err := s.Authenticate(ctx, v); !errors.Is(err, ErrUnauthorized) {
			t.Errorf("the key signs in as %.4s: %v", v, err)
		}
	}
	if _, err := s.TokenPrincipal(ctx, k.ID); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("the key is a caller: %v", err)
	}
	if err := s.SetMode(ctx, k.ID, ModeDev); err == nil {
		t.Error("the key got a mode")
	}
	var kept int
	rows, err := s.q.ListAPITokens(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.TokenHash == HashToken(key) {
			kept++
		}
		if strings.Contains(r.TokenHash+r.Name+r.ID, key) {
			t.Error("the key itself is stored")
		}
	}
	if kept != 1 {
		t.Fatalf("%d rows", kept)
	}
	_, api, err := s.CreateAPIToken(ctx, "x", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenWidget(ctx, "tide", api); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("an API token is no key: %v", err)
	}
}

func TestAWidgetKeyIsReplacedRevokedAndLapses(t *testing.T) {
	s, now := newSvc(t)
	s.SetPolicy(fixedPolicy{session: time.Hour, token: 7 * 24 * time.Hour})
	ctx := t.Context()
	widgetRow(t, s, "tide")
	first, _, err := s.CreateWidgetKey(ctx, "tide", "Tide")
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := s.CreateWidgetKey(ctx, "tide", "Tide")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenWidget(ctx, "tide", first); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("the key before: %v", err)
	}
	age := s.TokenMaxAge(ctx)
	if age <= 0 {
		t.Fatal("no age")
	}
	for range 3 {
		*now = now.Add(age - time.Minute)
		if _, err := s.OpenWidget(ctx, "tide", second); err != nil {
			t.Fatalf("a key in use: %v", err)
		}
	}
	if k, ok, err := s.WidgetKey(ctx, "tide"); err != nil || !ok || k.LastUsed != now.Unix() || k.Lapses != now.Add(age).Unix() {
		t.Fatalf("%+v %v %v", k, ok, err)
	}
	*now = now.Add(age)
	if _, err := s.OpenWidget(ctx, "tide", second); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("an unused key: %v", err)
	}
	if _, ok, err := s.WidgetKey(ctx, "tide"); ok || err != nil {
		t.Fatal(ok, err)
	}
	third, _, err := s.CreateWidgetKey(ctx, "tide", "Tide")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeWidgetKey(ctx, "tide"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenWidget(ctx, "tide", third); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("a revoked key: %v", err)
	}
	if _, _, err := s.CreateWidgetKey(ctx, "nope", "x"); err == nil {
		t.Error("a key for no widget")
	}
}
