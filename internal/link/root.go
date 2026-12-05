package link

import (
	"crypto/ed25519"
	"sync"

	"github.com/popcan-app/contracts/id"
)

const RootID = "pop1m2kxvfgexfnv8jfzgluaa0299emhkuurkmwppm3cmeh6j6ssfxssxmvr9g"

var RootKey = sync.OnceValue(func() ed25519.PublicKey { return rootKey(RootID) })

func rootKey(s string) ed25519.PublicKey {
	k, err := id.DecodeID(s)
	if err != nil {
		return nil
	}
	return k
}
