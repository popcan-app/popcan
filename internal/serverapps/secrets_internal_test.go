package serverapps

import (
	"encoding/hex"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestAMadeKeyIs64HexDigits(t *testing.T) {
	t.Parallel()
	one, two := made(spec.MakeKey), made(spec.MakeKey)
	if b, err := hex.DecodeString(one); err != nil || len(b) != 32 || one == two {
		t.Error(one, two, err)
	}
	if p := made(spec.MakePassword); len(p) != 26 || p == made(spec.MakePassword) {
		t.Error(p)
	}
}
