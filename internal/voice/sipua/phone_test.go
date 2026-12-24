package sipua

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/sipua/siptest"
	"github.com/popcan-app/popcan/internal/voice/voicetest"
)

const waitLong = 5 * time.Second

func ctxFor(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), waitLong)
	t.Cleanup(cancel)
	return ctx
}

func TestRingLimit(t *testing.T) {
	f := siptest.New(t, siptest.Options{Challenge: true})
	p := newPhone(t, Options{RingLimit: 300 * time.Millisecond}, f)
	if err := p.Configure(ctxFor(t), voice.Config{Trunks: []voice.Account{f.Account(siptest.ID, false)}}); err != nil {
		t.Fatal(err)
	}
	out, err := f.Call(ctxFor(t), voicetest.Call{From: "+15550100", To: "+15550199"})
	if err != nil {
		t.Fatal(err)
	}
	o := <-p.Incoming()
	select {
	case <-o.Gone():
	case <-time.After(waitLong):
		t.Fatal("offer outlived the ring limit")
	}
	if _, code, _ := out.Result(ctxFor(t)); code != 480 {
		t.Fatalf("code %d, want 480", code)
	}
	if _, err := o.Answer(ctxFor(t)); !errors.Is(err, voice.ErrClosed) {
		t.Fatalf("answer after ring limit: %v", err)
	}
}

func TestRegistrationRefresh(t *testing.T) {
	f := siptest.New(t, siptest.Options{Challenge: true})
	f.Grant(1)
	p := newPhone(t, Options{}, f)
	if err := p.Configure(ctxFor(t), voice.Config{Trunks: []voice.Account{f.Account(siptest.ID, false)}}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(waitLong)
	for f.Registers() < 3 {
		if time.Now().After(deadline) {
			t.Fatalf("registrations refreshed %d times", f.Registers())
		}
		time.Sleep(20 * time.Millisecond)
	}
	if r := p.Registrations(); len(r) != 1 || r[0].State != voice.RegRegistered {
		t.Fatalf("registrations %+v", r)
	}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestLogsCarryNoContent(t *testing.T) {
	var buf lockedBuffer
	f := siptest.New(t, siptest.Options{Challenge: true})
	p := newPhone(t, Options{Log: slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))}, f)
	if err := p.Configure(ctxFor(t), voice.Config{Trunks: []voice.Account{f.Account(siptest.ID, false)}}); err != nil {
		t.Fatal(err)
	}
	out, err := f.Call(ctxFor(t), voicetest.Call{From: "+15550177", Name: "Secret Caller", To: "+15550188"})
	if err != nil {
		t.Fatal(err)
	}
	o := <-p.Incoming()
	leg, err := o.Answer(ctxFor(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := out.Result(ctxFor(t)); err != nil {
		t.Fatal(err)
	}
	_ = leg.Hangup(ctxFor(t))
	_ = f.Stranger(ctxFor(t))
	_ = f.Malformed(ctxFor(t))
	time.Sleep(200 * time.Millisecond)
	tok := f.Token()
	_ = p.Close()
	logs := buf.String()
	if logs == "" {
		t.Fatal("nothing logged")
	}
	for _, secret := range []string{"+15550177", "+15550188", "Secret", siptest.User, siptest.Password, tok, "far.example", "intruder"} {
		if secret != "" && strings.Contains(logs, secret) {
			t.Errorf("log carries %q", secret)
		}
	}
}
