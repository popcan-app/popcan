package objects_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/objects"
)

func TestSamePlace(t *testing.T) {
	t.Parallel()
	out := func(id, address, key string) objects.Storage {
		return objects.Storage{ID: id, Kind: objects.Outside, Address: address, AccessKey: key}
	}
	own := func(id string) objects.Storage {
		return objects.Storage{ID: id, Kind: objects.Own, Address: "http://storage"}
	}
	for name, x := range map[string]struct {
		a, b objects.Storage
		want bool
	}{
		"one storage":           {own("sto_a"), own("sto_a"), true},
		"two of the owner":      {own("sto_a"), own("sto_b"), false},
		"one address, two keys": {out("sto_a", "https://s3.example", "k1"), out("sto_b", "https://s3.example", "k2"), true},
		"one that is new":       {out("", "https://s3.example", "k1"), out("sto_b", "https://s3.example", "k1"), true},
		"two addresses":         {out("sto_a", "https://s3.example", "k"), out("sto_b", "https://s4.example", "k"), false},
		"own and outside":       {own("sto_a"), out("sto_b", "http://storage", "k"), false},
		"nothing known":         {objects.Storage{}, objects.Storage{}, false},
	} {
		if got := objects.SamePlace(x.a, x.b); got != x.want || objects.SamePlace(x.b, x.a) != x.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
