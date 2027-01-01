package toolbox

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

func TestTheSampleOfTheWalletCardHasItsFields(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("../../web/src/cards/testdata/wallet.json")
	if err != nil {
		t.Fatal(err)
	}
	var sample struct {
		Card   walletCardView `json:"card"`
		Offers walletCardView `json:"offers"`
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&sample); err != nil {
		t.Fatal(err)
	}
	if c := sample.Card.Items; len(c) != 1 || len(c[0].Strip) != 5 || c[0].Counts == nil || sample.Offers.Shop == nil {
		t.Fatalf("%+v", sample)
	}
}
