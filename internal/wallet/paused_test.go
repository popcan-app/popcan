package wallet

import (
	"context"
	"errors"
	"testing"
)

func TestPausedItems(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	s.SetPaused(func(_ context.Context, owner, pkg string) bool {
		return owner == skillOwner || pkg == "com.gone.example"
	})
	if _, err := s.Upsert(ctx, skillOwner, card("shop"), skillActor); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Upsert(ctx, agentOwner, card("other"), agent); err != nil {
		t.Fatal(err)
	}
	_, err := s.Create(ctx, WalletInput{Kind: KindCard, Title: "Mine", Package: new("com.gone.example")}, WalletActor{Kind: "you"})
	if err != nil {
		t.Fatal(err)
	}
	gone, err := s.Create(ctx, WalletInput{Kind: KindPass, Title: "Parking", Package: new("com.gone.example"), Actions: map[string]string{"stop": "parkly#stop"}}, agent)
	if err != nil {
		t.Fatal(err)
	}
	paused := map[string]bool{}
	for _, k := range []Kind{KindCard, KindPass} {
		l, err := s.List(ctx, k, "", "", 0, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range l.Items {
			paused[it.Title] = paused[it.Title] || it.Paused
		}
	}
	if !paused["Greenleaf"] || !paused["Parking"] || paused["Mine"] {
		t.Fatalf("%v", paused)
	}
	if err := s.RunAction(ctx, gone.ID, "stop"); !errors.Is(err, ErrPaused) {
		t.Fatalf("an action of a paused item ran: %v", err)
	}
}
