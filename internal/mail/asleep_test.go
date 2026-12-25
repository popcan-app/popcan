package mail

import (
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/mailbox/mailboxtest"
)

func TestTheLastLookAtAMailboxIsKeptByTheWallClock(t *testing.T) {
	t.Parallel()
	e := newEnv(t, nil)
	e.svc.now = time.Now
	srv, _ := mailboxtest.IMAPServer(t, "alex", "secret")
	acc, err := e.svc.Create(t.Context(), MailAccountInput{
		Name: "Personal", Address: "alex@example.com", Password: "secret",
		IMAP: &MailServerConfig{Host: srv.Host, Port: srv.Port, Security: "none", Username: "alex"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SyncNow(t.Context(), acc.ID); err != nil {
		t.Fatal(err)
	}
	at, _ := e.svc.began.Load(acc.ID)
	if began, ok := at.(time.Time); !ok || began != began.Round(0) {
		t.Fatalf("%v stands still while the machine sleeps", at)
	}
}
