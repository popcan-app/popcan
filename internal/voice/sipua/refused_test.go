package sipua

import (
	"context"
	"crypto/tls"
	"net"
	"testing"
	"time"

	"github.com/emiago/sipgo/sip"

	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/sipua/siptest"
)

func failure(t *testing.T, o Options, a voice.Account) voice.RegError {
	t.Helper()
	o.RetryMin, o.RetryMax = time.Minute, time.Minute
	p := New(o)
	t.Cleanup(func() { _ = p.Close() })
	if err := p.Configure(t.Context(), voice.Config{Trunks: []voice.Account{a}}); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if r := p.Registrations()[0]; r.State == voice.RegFailed {
			return r.Error
		} else if r.State == voice.RegRegistered {
			t.Fatal("registered")
		}
	}
	t.Fatal("no answer about the registration")
	return ""
}

func TestWhyAServerRefused(t *testing.T) {
	t.Parallel()
	far := siptest.New(t, siptest.Options{})
	trusted := Options{TLS: &tls.Config{RootCAs: far.RootCAs(), MinVersion: tls.VersionTLS12}}
	silent, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = silent.Close() })
	closed, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	nobody := closed.Addr().(*net.TCPAddr).Port
	_ = closed.Close()

	plain, secure := far.Account("a", false), far.Account("a", true)
	with := func(a voice.Account, f func(*voice.Account)) voice.Account {
		f(&a)
		return a
	}
	for name, c := range map[string]struct {
		o    Options
		a    voice.Account
		want voice.RegError
	}{
		"password":              {trusted, with(plain, func(a *voice.Account) { a.Password = "wrong" }), voice.RegAuth},
		"user":                  {trusted, with(plain, func(a *voice.Account) { a.Username = siptest.Nobody }), voice.RegUnknownUser},
		"untrusted certificate": {Options{TLS: &tls.Config{MinVersion: tls.VersionTLS12}}, secure, voice.RegCertificate},
		"certificate of another name": {
			Options{TLS: &tls.Config{RootCAs: far.RootCAs(), ServerName: "other.example", MinVersion: tls.VersionTLS12}}, secure, voice.RegCertificate,
		},
		"no answer":      {trusted, with(plain, func(a *voice.Account) { a.Port = silent.LocalAddr().(*net.UDPAddr).Port }), voice.RegTimeout},
		"nobody listens": {trusted, with(plain, func(a *voice.Account) { a.Port, a.Transport = nobody, voice.TCP }), voice.RegConnect},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := failure(t, c.o, c.a); got != c.want {
				t.Fatalf("%q, want %q", got, c.want)
			}
		})
	}
}

func TestAChallengeNobodyCanAnswerIsNoLostConnection(t *testing.T) {
	t.Parallel()
	pc, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		buf := make([]byte, 8192)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			msg, err := sip.ParseMessage(buf[:n])
			if err != nil {
				continue
			}
			req, ok := msg.(*sip.Request)
			if !ok {
				continue
			}
			res := sip.NewResponseFromRequest(req, sip.StatusUnauthorized, "Unauthorized", nil)
			res.AppendHeader(sip.NewHeader("WWW-Authenticate", `Digest realm="x", nonce="n", algorithm=UNKNOWN-1`))
			_, _ = pc.WriteTo([]byte(res.String()), from)
		}
	}()
	a := voice.Account{ID: "a", Host: "127.0.0.1", Port: pc.LocalAddr().(*net.UDPAddr).Port, Transport: voice.UDP, Username: "1001", Password: "pw"}
	if got := failure(t, Options{}, a); got != voice.RegRefused {
		t.Fatalf("%q, want %q", got, voice.RegRefused)
	}
}

func TestWhatAnErrorSays(t *testing.T) {
	t.Parallel()
	for want, err := range map[voice.RegError]error{
		voice.RegNoHost:  &net.OpError{Err: &net.DNSError{IsNotFound: true}},
		voice.RegConnect: &net.DNSError{IsTemporary: true},
		voice.RegTimeout: context.DeadlineExceeded,
	} {
		if got := connectError(err); got != want {
			t.Errorf("%v: %q, want %q", err, got, want)
		}
	}
	for _, c := range []struct {
		code   int
		authed bool
		want   voice.RegError
	}{
		{sip.StatusForbidden, true, voice.RegAuth},
		{sip.StatusUnauthorized, true, voice.RegAuth},
		{sip.StatusForbidden, false, voice.RegRefused},
		{sip.StatusNotFound, true, voice.RegUnknownUser},
		{sip.StatusServiceUnavailable, true, voice.RegRefused},
		{sip.StatusIntervalToBrief, true, voice.RegRefused},
	} {
		if got := refusal(c.code, c.authed); got != c.want {
			t.Errorf("%d: %q, want %q", c.code, got, c.want)
		}
	}
}
