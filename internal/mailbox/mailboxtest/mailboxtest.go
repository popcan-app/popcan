package mailboxtest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/mailbox"
)

type FetcherEnv struct {
	Fetcher mailbox.Fetcher
	Server  mailbox.Server
	Folder  string
	Append  func(raw []byte)
}

type ListerEnv struct {
	Lister  mailbox.Lister
	Watcher mailbox.Watcher
	Server  mailbox.Server
	Append  func(folder string, raw []byte)
}

type SenderEnv struct {
	Sender   mailbox.Sender
	Server   mailbox.Server
	Received func() [][]byte
	Rejected string
}

func Message(n int) []byte {
	return fmt.Appendf(nil, "From: a@example.com\r\nTo: b@example.com\r\nSubject: m%d\r\nMessage-Id: <m%d@example.com>\r\n\r\nbody %d\r\n", n, n, n)
}

func ctx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return c
}

func RunFetcher(t *testing.T, factory func(t *testing.T) FetcherEnv) {
	t.Run("EmptyFolder", func(t *testing.T) {
		e := factory(t)
		got, cur, err := e.Fetcher.Fetch(ctx(t), e.Server, e.Folder, mailbox.Cursor{}, 10)
		if err != nil || len(got) != 0 || cur.LastUID != 0 {
			t.Fatalf("got %d, %+v, %v", len(got), cur, err)
		}
	})
	t.Run("FirstSyncTakesNewest", func(t *testing.T) {
		e := factory(t)
		for i := 1; i <= 5; i++ {
			e.Append(Message(i))
		}
		got, cur, err := e.Fetcher.Fetch(ctx(t), e.Server, e.Folder, mailbox.Cursor{}, 2)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || !bytes.Contains(got[0].Raw, []byte("Subject: m4")) || !bytes.Contains(got[1].Raw, []byte("Subject: m5")) {
			t.Fatalf("got %d messages", len(got))
		}
		if got[0].UID >= got[1].UID || cur.LastUID != got[1].UID || cur.UIDValidity == 0 {
			t.Fatalf("order or cursor: %+v", cur)
		}
	})
	t.Run("Incremental", func(t *testing.T) {
		e := factory(t)
		e.Append(Message(1))
		_, cur, err := e.Fetcher.Fetch(ctx(t), e.Server, e.Folder, mailbox.Cursor{}, 10)
		if err != nil {
			t.Fatal(err)
		}
		for i := 2; i <= 4; i++ {
			e.Append(Message(i))
		}
		got, next, err := e.Fetcher.Fetch(ctx(t), e.Server, e.Folder, cur, 2)
		if err != nil || len(got) != 2 || !bytes.Contains(got[0].Raw, []byte("Subject: m2")) || next.LastUID <= cur.LastUID {
			t.Fatalf("page 1: %d %+v %v", len(got), next, err)
		}
		got, last, err := e.Fetcher.Fetch(ctx(t), e.Server, e.Folder, next, 2)
		if err != nil || len(got) != 1 || !bytes.Contains(got[0].Raw, []byte("Subject: m4")) {
			t.Fatalf("page 2: %d %v", len(got), err)
		}
		again, same, err := e.Fetcher.Fetch(ctx(t), e.Server, e.Folder, last, 2)
		if err != nil || len(again) != 0 || same != last {
			t.Fatalf("idle fetch: %d %+v %v", len(again), same, err)
		}
	})
	t.Run("NeverMarksRead", func(t *testing.T) {
		e := factory(t)
		e.Append(Message(1))
		for range 2 {
			got, _, err := e.Fetcher.Fetch(ctx(t), e.Server, e.Folder, mailbox.Cursor{}, 10)
			if err != nil || len(got) != 1 || got[0].Seen {
				t.Fatalf("got %d, err %v", len(got), err)
			}
		}
	})
	t.Run("NewUIDValidityResets", func(t *testing.T) {
		e := factory(t)
		e.Append(Message(1))
		got, cur, err := e.Fetcher.Fetch(ctx(t), e.Server, e.Folder, mailbox.Cursor{UIDValidity: 0xfffffff0, LastUID: 999}, 10)
		if err != nil || len(got) != 1 || cur.LastUID == 999 {
			t.Fatalf("got %d %+v %v", len(got), cur, err)
		}
	})
	t.Run("WrongPassword", func(t *testing.T) {
		e := factory(t)
		s := e.Server
		s.Password += "x"
		if _, _, err := e.Fetcher.Fetch(ctx(t), s, e.Folder, mailbox.Cursor{}, 10); !errors.Is(err, mailbox.ErrAuth) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("Unreachable", func(t *testing.T) {
		e := factory(t)
		s := e.Server
		s.Host, s.Port = "127.0.0.1", 1
		if _, _, err := e.Fetcher.Fetch(ctx(t), s, e.Folder, mailbox.Cursor{}, 10); !errors.Is(err, mailbox.ErrConnect) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("InvalidSettings", func(t *testing.T) {
		e := factory(t)
		s := e.Server
		s.Security = "bogus"
		if _, _, err := e.Fetcher.Fetch(ctx(t), s, e.Folder, mailbox.Cursor{}, 10); !errors.Is(err, mailbox.ErrInvalid) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("Canceled", func(t *testing.T) {
		e := factory(t)
		c, cancel := context.WithCancel(context.Background())
		cancel()
		if _, _, err := e.Fetcher.Fetch(c, e.Server, e.Folder, mailbox.Cursor{}, 10); err == nil {
			t.Fatal("no error on a canceled context")
		}
	})
}

func RunSender(t *testing.T, factory func(t *testing.T) SenderEnv) {
	t.Run("Delivers", func(t *testing.T) {
		e := factory(t)
		raw := Message(7)
		if err := e.Sender.Send(ctx(t), e.Server, "a@example.com", []string{"b@example.com"}, raw); err != nil {
			t.Fatal(err)
		}
		got := e.Received()
		if len(got) != 1 || !bytes.Contains(got[0], []byte("Subject: m7")) {
			t.Fatalf("received %d", len(got))
		}
	})
	t.Run("WrongPassword", func(t *testing.T) {
		e := factory(t)
		s := e.Server
		s.Password += "x"
		if err := e.Sender.Send(ctx(t), s, "a@example.com", []string{"b@example.com"}, Message(1)); !errors.Is(err, mailbox.ErrAuth) {
			t.Fatalf("err = %v", err)
		}
		if len(e.Received()) != 0 {
			t.Fatal("delivered without auth")
		}
	})
	t.Run("RejectedRecipient", func(t *testing.T) {
		e := factory(t)
		if err := e.Sender.Send(ctx(t), e.Server, "a@example.com", []string{e.Rejected}, Message(1)); !errors.Is(err, mailbox.ErrRejected) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("Unreachable", func(t *testing.T) {
		e := factory(t)
		s := e.Server
		s.Host, s.Port = "127.0.0.1", 1
		if err := e.Sender.Send(ctx(t), s, "a@example.com", []string{"b@example.com"}, Message(1)); !errors.Is(err, mailbox.ErrConnect) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("HeaderInjectionInAddresses", func(t *testing.T) {
		e := factory(t)
		if err := e.Sender.Send(ctx(t), e.Server, "a@example.com\r\nRCPT TO:<x@example.net>", []string{"b@example.com"}, Message(1)); err == nil {
			t.Fatal("accepted a sender with CRLF")
		}
		if len(e.Received()) != 0 {
			t.Fatal("delivered")
		}
	})
}

func RunLister(t *testing.T, factory func(t *testing.T) ListerEnv) {
	t.Run("ListsFoldersWithRoles", func(t *testing.T) {
		e := factory(t)
		got, err := e.Lister.Folders(ctx(t), e.Server)
		if err != nil || len(got) < 3 {
			t.Fatalf("folders %+v %v", got, err)
		}
		if got[0].Name != "INBOX" || got[0].Role != mailbox.RoleInbox {
			t.Fatalf("inbox first: %+v", got)
		}
		roles := map[string]mailbox.Role{}
		for _, f := range got {
			roles[f.Name] = f.Role
		}
		if roles["Sent"] != mailbox.RoleSent || roles["Spam"] != mailbox.RoleJunk || roles["Work"] != mailbox.RoleNone {
			t.Fatalf("roles %+v", roles)
		}
	})
	t.Run("WrongPassword", func(t *testing.T) {
		e := factory(t)
		srv := e.Server
		srv.Password = "wrong"
		if _, err := e.Lister.Folders(ctx(t), srv); !errors.Is(err, mailbox.ErrAuth) {
			t.Fatalf("err = %v", err)
		}
	})
	if factory(t).Watcher == nil {
		return
	}
	t.Run("WatchSignalsNewMail", func(t *testing.T) {
		e := factory(t)
		c, cancel := context.WithCancel(ctx(t))
		defer cancel()
		rang := make(chan struct{}, 4)
		done := make(chan error, 1)
		go func() {
			done <- e.Watcher.Watch(c, e.Server, "INBOX", func() { rang <- struct{}{} })
		}()
		deadline := time.After(10 * time.Second)
		tick := time.NewTicker(50 * time.Millisecond)
		defer tick.Stop()
		n := 0
		for {
			select {
			case <-rang:
				cancel()
				if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
					t.Fatalf("watch ended with %v", err)
				}
				return
			case err := <-done:
				t.Fatalf("watch ended early: %v", err)
			case <-tick.C:
				n++
				e.Append("INBOX", Message(100+n))
			case <-deadline:
				t.Fatal("no signal for new mail")
			}
		}
	})
	t.Run("WatchWrongPassword", func(t *testing.T) {
		e := factory(t)
		srv := e.Server
		srv.Password = "wrong"
		if err := e.Watcher.Watch(ctx(t), srv, "INBOX", func() {}); !errors.Is(err, mailbox.ErrAuth) {
			t.Fatalf("err = %v", err)
		}
	})
}
