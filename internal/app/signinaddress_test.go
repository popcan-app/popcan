package app

import (
	"context"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/signin"
)

func TestTheAddressOfASavedLoginCountsAsTyped(t *testing.T) {
	t.Parallel()
	ad, dev := startedPhone(t)
	dev.Update(shopPhone)
	dev.Handle("ui.act", func(*deviceapitest.Call) (any, error) { return deviceapi.ActResult{}, nil })
	var typed []string
	ad.typed = func(_ context.Context, text string) { typed = append(typed, text) }
	typing := signin.Typing{Kind: signin.KindPassword, Place: signin.Place{App: shopApp, Signers: []string{shopCert}}, Address: "kim@mail.example", Value: func() (string, error) { return typedOne, nil }}
	if _, err := (signInPhone{ad}).Type(t.Context(), typing); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(typed, []string{"kim@mail.example"}) {
		t.Fatalf("%d values were noted", len(typed))
	}
}
