package sipua

import (
	"crypto/tls"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/sipua/siptest"
)

func TestOnlyTheAcceptedCertificateIsTrusted(t *testing.T) {
	t.Parallel()
	far, other := siptest.New(t, siptest.Options{}), siptest.New(t, siptest.Options{})
	none := &tls.Config{MinVersion: tls.VersionTLS12}
	refused := func(a voice.Account, conf *tls.Config) string {
		t.Helper()
		p := New(Options{TLS: conf, RetryMin: time.Minute, RetryMax: time.Minute})
		t.Cleanup(func() { _ = p.Close() })
		if err := p.Configure(t.Context(), voice.Config{Trunks: []voice.Account{a}}); err != nil {
			t.Fatal(err)
		}
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			switch r := p.Registrations()[0]; r.State {
			case voice.RegRegistered:
				return ""
			case voice.RegFailed:
				if r.Error != voice.RegCertificate {
					t.Fatalf("%q", r.Error)
				}
				return r.Certificate
			}
		}
		t.Fatal("no answer")
		return ""
	}
	a := far.Account("a", true)
	shown := refused(a, none)
	if len(shown) != 64 {
		t.Fatalf("the refused certificate is not named: %q", shown)
	}
	a.Certificate = shown
	if got := refused(a, none); got != "" {
		t.Fatalf("the accepted certificate is refused: %q", got)
	}
	a.Port = other.TLSPort()
	if got := refused(a, none); len(got) != 64 || got == shown {
		t.Fatalf("another certificate: %q", got)
	}
	if got := refused(a, &tls.Config{RootCAs: other.RootCAs(), MinVersion: tls.VersionTLS12}); got == "" {
		t.Fatal("a certificate the machine trusts passes in place of the accepted one")
	}
	a.Certificate = strings.ToUpper(shown)
	if a.Validate() == nil {
		t.Error("a fingerprint of another form is taken")
	}
	a.Certificate, a.Transport, a.Secure = shown, voice.TCP, false
	if a.Validate() == nil {
		t.Error("a certificate without TLS is taken")
	}
}
