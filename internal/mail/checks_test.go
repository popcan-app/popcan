package mail

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/mailbox"
)

type slowFetcher struct {
	mu    sync.Mutex
	takes func(ctx context.Context) error
	n     int
}

func (f *slowFetcher) Fetch(ctx context.Context, _ mailbox.Server, _ string, c mailbox.Cursor, _ int) ([]mailbox.Fetched, mailbox.Cursor, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	return nil, c, f.takes(ctx)
}

func checked(t *testing.T, f *slowFetcher) (*Service, *bytes.Buffer, *time.Time) {
	t.Helper()
	e := newEnv(t, nil)
	now := clock.Add(800 * time.Millisecond)
	var out bytes.Buffer
	e.svc.now = func() time.Time { return now }
	e.svc.log = slog.New(slog.NewTextHandler(&out, nil))
	e.svc.fetcher = f
	if _, err := e.svc.Create(t.Context(), MailAccountInput{
		Name: "Personal", Address: "alex@example.com", Password: "secret",
		IMAP: &MailServerConfig{Host: "imap.example.com", Port: 993, Security: "tls", Username: "alex"},
	}); err != nil {
		t.Fatal(err)
	}
	return e.svc, &out, &now
}

func TestAMailboxIsCheckedAsOftenAsAsked(t *testing.T) {
	t.Parallel()
	f := &slowFetcher{}
	svc, _, now := checked(t, f)
	f.takes = func(context.Context) error { *now = now.Add(1500 * time.Millisecond); return nil }
	start := *now
	for i := range 6 {
		*now = start.Add(time.Duration(i) * 10 * time.Second)
		if i%2 == 1 {
			*now = now.Add(-5 * time.Millisecond)
		}
		svc.SyncMailboxes(t.Context(), nil, 10*time.Second)
	}
	if f.n != 6 {
		t.Fatalf("%d checks in a minute", f.n)
	}
	*now = start.Add(55 * time.Second)
	svc.SyncMailboxes(t.Context(), nil, 10*time.Second)
	if f.n != 6 {
		t.Fatal("checked again too early")
	}
}

func TestACheckNobodyWaitsForIsNoError(t *testing.T) {
	t.Parallel()
	f := &slowFetcher{}
	svc, out, _ := checked(t, f)
	ctx, cancel := context.WithCancel(t.Context())
	f.takes = func(ctx context.Context) error { cancel(); return ctx.Err() }
	svc.SyncMailboxes(ctx, nil, 0)
	if f.n != 1 || strings.Contains(out.String(), "failed") {
		t.Fatalf("%d checks: %s", f.n, out)
	}
	f.takes = func(context.Context) error { return mailbox.ErrProtocol }
	svc.SyncMailboxes(t.Context(), nil, 0)
	if !strings.Contains(out.String(), "failed") {
		t.Fatal("a real error is not logged")
	}
}
