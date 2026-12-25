package calls

import (
	"testing"

	"github.com/popcan-app/popcan/internal/voice"
)

func TestARefusedOfferCountsAsEncryption(t *testing.T) {
	for _, err := range []error{voice.ErrInsecure, voice.ErrCodec} {
		if got := dialReason(err); got != endEncryption {
			t.Errorf("%v: %s", err, got)
		}
	}
}
