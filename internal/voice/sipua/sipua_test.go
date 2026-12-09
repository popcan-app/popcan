package sipua

import (
	"crypto/tls"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/sipua/siptest"
	"github.com/popcan-app/popcan/internal/voice/voicetest"
)

func newPhone(t *testing.T, o Options, f *siptest.Provider) *Phone {
	t.Helper()
	if o.TLS == nil && f != nil {
		o.TLS = &tls.Config{RootCAs: f.RootCAs(), MinVersion: tls.VersionTLS12}
	}
	if o.RetryMin == 0 {
		o.RetryMin, o.RetryMax = 100*time.Millisecond, 500*time.Millisecond
	}
	p := New(o)
	t.Cleanup(func() { _ = p.Close() })
	return p
}

func newEnv(t *testing.T) voicetest.Env {
	f := siptest.New(t, siptest.Options{Challenge: true})
	p := newPhone(t, Options{}, f)
	return voicetest.Env{
		Phone:   p,
		Far:     f,
		Config:  voice.Config{Trunks: []voice.Account{f.Account(siptest.ID, false)}},
		Account: siptest.ID,
	}
}

func TestConformance(t *testing.T) {
	voicetest.Run(t, newEnv)
}
