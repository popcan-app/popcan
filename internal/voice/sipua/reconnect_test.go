package sipua

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/emiago/sipgo/sip"

	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/sipua/siptest"
	"github.com/popcan-app/popcan/internal/voice/voicetest"
)

func soon(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(waitLong); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("no %s", what)
		}
	}
}

func TestARegistrationNamesTheConnectionInUse(t *testing.T) {
	t.Parallel()
	f := siptest.New(t, siptest.Options{})
	f.Grant(2)
	p := newPhone(t, Options{}, f)
	if err := p.Configure(t.Context(), f.SecureConfig()); err != nil {
		t.Fatal(err)
	}
	waitRegistered(t, p)
	before, _ := f.Bound()
	f.Drop()
	soon(t, "new registration", func() bool { return f.Bindings() == 1 })
	if contact, source := f.Bound(); contact != source || contact == before {
		t.Fatalf("the server is asked to call %s, the connection is %s and was %s", contact, source, before)
	}
}

func TestAClosedConnectionIsRegisteredAgain(t *testing.T) {
	t.Parallel()
	f := siptest.New(t, siptest.Options{})
	p := newPhone(t, Options{}, f)
	if err := p.Configure(t.Context(), f.SecureConfig()); err != nil {
		t.Fatal(err)
	}
	waitRegistered(t, p)
	f.Drop()
	soon(t, "new registration", func() bool { return f.Bindings() == 1 })
	waitRegistered(t, p)
	if _, err := f.Call(ctxFor(t), voicetest.Call{From: "+15550100", To: "+15550199"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.Incoming():
	case <-time.After(waitLong):
		t.Fatal("the call did not arrive")
	}
}

func TestAServerThatKeepsClosingIsAskedLessOften(t *testing.T) {
	t.Parallel()
	f := siptest.New(t, siptest.Options{})
	p := newPhone(t, Options{RetryMin: 50 * time.Millisecond, RetryMax: time.Minute}, f)
	if err := p.Configure(t.Context(), f.SecureConfig()); err != nil {
		t.Fatal(err)
	}
	failed := false
	for end := time.Now().Add(1500 * time.Millisecond); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if f.Bindings() > 0 && p.Registrations()[0].State == voice.RegRegistered {
			f.Drop()
		}
		r := p.Registrations()[0]
		failed = failed || r.State == voice.RegFailed && r.Error == voice.RegConnect
	}
	if n := f.Registers(); n < 3 || n > 7 {
		t.Errorf("%d registrations", n)
	}
	if !failed {
		t.Error("the line never said that the connection was lost")
	}
}

func TestALiveConnectionIsKnownOverIPv6(t *testing.T) {
	t.Parallel()
	l, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skip("no IPv6 here")
	}
	defer func() { _ = l.Close() }()
	st, err := newStack(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.close()
	tr := &trunk{p: New(Options{}), st: st, dest: l.Addr().String(), acc: voice.Account{Transport: voice.TCP, Host: "::1", Username: "1001"}}
	req := sip.NewRequest(sip.REGISTER, sip.Uri{Scheme: "sip", Host: "::1"})
	rt := tr.routeLocked(tr.dest)
	req.AppendHeader(rt.via())
	rt.prepare(req)
	if tr.conn, err = st.ua.TransportLayer().ClientRequestConnection(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if tr.closed() {
		t.Fatal("a live connection counts as closed")
	}
	_ = tr.conn.Close()
	soon(t, "end of the connection", tr.closed)
}

func TestAServerThatClosesIdleConnectionsIsAskedAtOnce(t *testing.T) {
	t.Parallel()
	f := siptest.New(t, siptest.Options{})
	p := newPhone(t, Options{RetryMin: 50 * time.Millisecond, RetryMax: time.Minute}, f)
	if err := p.Configure(t.Context(), f.SecureConfig()); err != nil {
		t.Fatal(err)
	}
	var away time.Duration
	for range 6 {
		waitRegistered(t, p)
		time.Sleep(600 * time.Millisecond)
		f.Drop()
		dropped := time.Now()
		soon(t, "new registration", func() bool { return f.Bindings() == 1 })
		away = time.Since(dropped)
	}
	if away > time.Second {
		t.Errorf("the line was away for %s", away)
	}
}

func TestAConnectionWithoutAnAnswerIsNotUsedAgain(t *testing.T) {
	t.Parallel()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	st, err := newStack(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.close()
	tr := &trunk{p: New(Options{}), st: st, dest: l.Addr().String(), acc: voice.Account{Transport: voice.TCP, Host: "127.0.0.1", Username: "1001"}}
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if _, code, _ := tr.register(ctx, 60); code != voice.RegTimeout {
		t.Fatal(code)
	}
	soon(t, "end of the connection", tr.closed)
}
