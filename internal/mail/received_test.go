package mail

import (
	"context"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/mailbox"
)

func TestANewMailSaysWhenTheServerTookIt(t *testing.T) {
	e := newEnv(t, nil)
	acc := imapAccount(t, e, mailbox.Server{Host: "imap.example.com", Port: 993})
	took := time.Unix(1_790_000_000, 0)
	raw := []byte("From: a@example.com\r\nTo: b@example.com\r\nDate: Mon, 02 Jan 2006 15:04:05 +0000\r\nSubject: m\r\n\r\nbody\r\n")
	e.svc.fetcher = fetcherFunc(func(string, mailbox.Cursor) ([]mailbox.Fetched, mailbox.Cursor, error) {
		return []mailbox.Fetched{{UID: 1, Raw: raw, Received: took}}, mailbox.Cursor{UIDValidity: 1, LastUID: 1}, nil
	})
	var got []NewMail
	e.svc.onNew = func(_ context.Context, m NewMail) { got = append(got, m) }
	if _, err := e.svc.SyncNow(t.Context(), acc.ID); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !got[0].Received.Equal(took) || got[0].At.Year() != 2006 {
		t.Fatal(got)
	}
}
