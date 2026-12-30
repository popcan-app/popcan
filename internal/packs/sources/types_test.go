package sources

import (
	"encoding/json"
	"testing"
)

func TestAForkShowsItsPublicKeyAlone(t *testing.T) {
	t.Parallel()
	b, err := json.Marshal(Fork{Source: "s1", Address: "git@git.example.org:ann/packs", Login: "ann", PublicKey: "ssh-ed25519 AAAA"})
	if want := `{"source":"s1","address":"git@git.example.org:ann/packs","login":"ann","publicKey":"ssh-ed25519 AAAA"}`; err != nil || string(b) != want {
		t.Fatalf("%s %v", b, err)
	}
}
