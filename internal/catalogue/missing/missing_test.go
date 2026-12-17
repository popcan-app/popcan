package missing_test

import (
	"context"
	"testing"

	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/catalogue/cataloguetest"
	"github.com/popcan-app/popcan/internal/catalogue/missing"
)

func TestConformance(t *testing.T) {
	cataloguetest.Run(t, func(*testing.T) cataloguetest.Fixture {
		return cataloguetest.Fixture{
			Known: "com.example.shop", Query: "shop", Away: catalogue.ReasonUnsupported,
			Source: missing.New(catalogue.Info{ID: "play", Kind: catalogue.KindPlay, Name: "Google Play", Reviews: true}, func(context.Context) catalogue.Reason { return catalogue.ReasonUnsupported }),
		}
	})
}
