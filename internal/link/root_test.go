package link

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"testing"

	"github.com/popcan-app/contracts/contractstest"
	"github.com/popcan-app/contracts/id"
)

func TestRootKeyMatchesBothForms(t *testing.T) {
	want, err := base64.StdEncoding.DecodeString("2qxmJRkyZsPJIkf53r1FLnd7c4O23BDuON5vqWoQSaE=")
	if err != nil || len(want) != ed25519.PublicKeySize {
		t.Fatalf("base64 form: %v %d", err, len(want))
	}
	if got := RootKey(); len(got) != ed25519.PublicKeySize || !bytes.Equal(got, want) {
		t.Fatalf("pop1 and base64 forms differ")
	}
	if again, err := id.EncodeID(want); err != nil || again != RootID {
		t.Fatalf("re-encoded %q %v", again, err)
	}
	if bytes.Equal(RootKey(), contractstest.Public(contractstest.RootKey())) {
		t.Fatal("the production root must not be the test fixture root")
	}
}

func TestRootKeyRefusesMalformedText(t *testing.T) {
	for _, s := range []string{"", "pop1", RootID[:len(RootID)-1], RootID + "q", "bc1" + RootID[4:], RootID[:10] + "b" + RootID[11:]} {
		if k := rootKey(s); k != nil {
			t.Fatalf("accepted %q", s)
		}
	}
}

func TestWrongRootRefusesFixtureBundle(t *testing.T) {
	r := setup(t, false)
	r.svc.opt.Root = RootKey()
	r.fetch.bundle = seal(t, sampleBundle(3))
	if err := r.svc.Refresh(t.Context()); err == nil {
		t.Fatal("a bundle signed under the test root opened against the production root")
	}
	if n := r.svc.News(t.Context(), "", FilterAll); len(n.Items) != 0 {
		t.Fatal("news shown from a refused bundle")
	}
}
