package imap_test

import (
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/mailbox"
	"github.com/popcan-app/popcan/internal/mailbox/imap"
	"github.com/popcan-app/popcan/internal/mailbox/mailboxtest"
)

func TestConformance(t *testing.T) {
	mailboxtest.RunFetcher(t, func(t *testing.T) mailboxtest.FetcherEnv {
		s, add := mailboxtest.IMAPServer(t, "alex", "secret")
		return mailboxtest.FetcherEnv{Fetcher: imap.New(imap.Options{Timeout: 5 * time.Second}), Server: s, Folder: "INBOX", Append: add}
	})
}

func TestListerConformance(t *testing.T) {
	mailboxtest.RunLister(t, func(t *testing.T) mailboxtest.ListerEnv {
		s, add := mailboxtest.IMAPServerFolders(t, "alex", "secret")
		f := imap.New(imap.Options{Timeout: 5 * time.Second})
		return mailboxtest.ListerEnv{Lister: f, Watcher: f, Server: s, Append: add}
	})
}

func TestSkipsOversize(t *testing.T) {
	s, add := mailboxtest.IMAPServer(t, "alex", "secret")
	add(append([]byte("Subject: big\r\n\r\n"), make([]byte, 8<<20+10)...))
	add(mailboxtest.Message(2))
	got, cur, err := imap.New(imap.Options{}).Fetch(t.Context(), s, "", mailbox.Cursor{}, 10)
	if err != nil || len(got) != 1 || cur.LastUID != got[0].UID {
		t.Fatalf("got %d %+v %v", len(got), cur, err)
	}
}

func TestMissingFolder(t *testing.T) {
	s, _ := mailboxtest.IMAPServer(t, "alex", "secret")
	if _, _, err := imap.New(imap.Options{}).Fetch(t.Context(), s, "Nope", mailbox.Cursor{}, 10); !errors.Is(err, mailbox.ErrProtocol) {
		t.Fatalf("err = %v", err)
	}
}
