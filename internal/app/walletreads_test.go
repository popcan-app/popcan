package app

import (
	"testing"

	"github.com/popcan-app/popcan/internal/wallet"
)

func TestEveryShownWalletCodeIsNoted(t *testing.T) {
	t.Parallel()
	a := bridgeApp(t)
	ctx := t.Context()
	code := "PIN-1"
	it, err := a.Surfaces.Wallet.Create(ctx, wallet.WalletInput{Kind: wallet.KindGiftcard, Title: "Bookshop", Secret: &code}, wallet.WalletActor{Kind: "you"})
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if v, err := a.Surfaces.Wallet.Reveal(ctx, it.ID); err != nil || v != code {
			t.Fatal("wrong code", err)
		}
	}
	var reads int
	if err := a.Store.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM stash_history WHERE actor = 'wallet' AND change = 'read'").Scan(&reads); err != nil || reads != 3 {
		t.Fatalf("%d of 3 reads are noted: %v", reads, err)
	}
}
