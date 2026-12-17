package cataloguetest

import (
	"testing"

	"github.com/popcan-app/popcan/internal/catalogue"
)

func TestHelpers(t *testing.T) {
	if !isAway(catalogue.Unavailable(catalogue.ReasonLoading)) || isAway(catalogue.Unavailable("because")) || isAway(catalogue.ErrNotFound) {
		t.Fatal("reasons")
	}
	if web("http://x.example/", "https") || web("https://a:b@x.example/", "https") || !web("https://x.example/a.png", "https") {
		t.Fatal("addresses")
	}
}
