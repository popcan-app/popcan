package sipua

import (
	"crypto/tls"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/sipua/siptest"
)

func TestADialOnALineWithARefusedCertificateSaysSo(t *testing.T) {
	t.Parallel()
	f := siptest.New(t, siptest.Options{})
	p := newPhone(t, Options{TLS: &tls.Config{MinVersion: tls.VersionTLS12}, RetryMin: time.Minute}, f)
	if err := p.Configure(t.Context(), f.SecureConfig()); err != nil {
		t.Fatal(err)
	}
	soon(t, "refused certificate", func() bool { return p.Registrations()[0].Error == voice.RegCertificate })
	if _, err := p.Dial(ctxFor(t), voice.DialRequest{Account: siptest.ID, To: "102"}); !errors.Is(err, voice.ErrCertificate) {
		t.Fatal(err)
	}
}

func TestADialSaysWhatTheServerAnswered(t *testing.T) {
	t.Parallel()
	f := siptest.New(t, siptest.Options{})
	p := newPhone(t, Options{}, f)
	if err := p.Configure(t.Context(), voice.Config{Trunks: []voice.Account{f.Account(siptest.ID, false)}}); err != nil {
		t.Fatal(err)
	}
	waitRegistered(t, p)
	for code, want := range map[int]error{403: voice.ErrAuth, 404: voice.ErrNotFound, 488: voice.ErrInsecure, 503: voice.ErrUnreachable} {
		got := make(chan error, 1)
		go func() {
			_, err := p.Dial(ctxFor(t), voice.DialRequest{Account: siptest.ID, To: "102"})
			got <- err
		}()
		in, err := f.NextDial(ctxFor(t))
		if err != nil {
			t.Fatal(err)
		}
		if err := in.Reject(ctxFor(t), code); err != nil {
			t.Fatal(err)
		}
		if err := <-got; !errors.Is(err, want) {
			t.Errorf("%d: %v, want %v", code, err, want)
		}
	}
}
