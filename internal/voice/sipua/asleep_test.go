package sipua

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/sipua/siptest"
)

func TestAMachineThatSleptRegistersAgain(t *testing.T) {
	t.Parallel()
	f := siptest.New(t, siptest.Options{})
	var slept atomic.Int64
	p := newPhone(t, Options{Now: func() time.Time { return time.Now().Add(time.Duration(slept.Load())) }}, f)
	if err := p.Configure(t.Context(), voice.Config{Trunks: []voice.Account{f.Account("home", false)}}); err != nil {
		t.Fatal(err)
	}
	waitRegistered(t, p)
	before := f.Registers()
	slept.Store(int64(8 * time.Hour))
	soon(t, "new registration after the sleep", func() bool { return f.Registers() > before })
}
