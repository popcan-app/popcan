package mail

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/mailbox"
	"github.com/popcan-app/popcan/internal/mailbox/mailboxtest"
)

func exec(t *testing.T, e env, q string, args ...any) {
	t.Helper()
	if _, err := e.st.DB.ExecContext(context.Background(), q, args...); err != nil {
		t.Fatal(err)
	}
}

const refuse = `CREATE TRIGGER refuse BEFORE INSERT ON mail_messages WHEN NEW.message_id = 'm2@example.com' BEGIN SELECT RAISE(ABORT, 'disk'); END`

func imapAccount(t *testing.T, e env, srv mailbox.Server) MailAccount {
	t.Helper()
	acc, err := e.svc.Create(context.Background(), MailAccountInput{
		Name: "P", Address: "alex@example.com", Kind: KindIMAP, Password: "secret",
		IMAP: &MailServerConfig{Host: srv.Host, Port: srv.Port, Security: "none", Username: "alex"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return acc
}

func subjects(t *testing.T, e env) []string {
	t.Helper()
	l, err := e.svc.Messages(context.Background(), MailFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range l.Items {
		out = append(out, m.Subject)
	}
	slices.Sort(out)
	return out
}

func TestSyncStopsAtAMessageItCannotStore(t *testing.T) {
	e := newEnv(t, nil)
	ctx := context.Background()
	srv, add := mailboxtest.IMAPServer(t, "alex", "secret")
	for i := 1; i <= 3; i++ {
		add(mailboxtest.Message(i))
	}
	acc := imapAccount(t, e, srv)
	exec(t, e, refuse)
	for range 2 {
		if _, err := e.svc.SyncNow(ctx, acc.ID); err != nil {
			t.Fatal(err)
		}
		if a, _ := e.svc.Account(ctx, acc.ID); a.Error != errStorage {
			t.Fatalf("error %q", a.Error)
		}
		if got := subjects(t, e); !slices.Equal(got, []string{"m1"}) {
			t.Fatalf("stored %v", got)
		}
	}
	exec(t, e, `DROP TRIGGER refuse`)
	if n, err := e.svc.SyncNow(ctx, acc.ID); err != nil || n != 2 {
		t.Fatalf("after the trouble %d %v", n, err)
	}
	if a, _ := e.svc.Account(ctx, acc.ID); a.Error != "" || !slices.Equal(subjects(t, e), []string{"m1", "m2", "m3"}) {
		t.Fatalf("%q %v", a.Error, subjects(t, e))
	}
}

type fetcherFunc func(folder string, cur mailbox.Cursor) ([]mailbox.Fetched, mailbox.Cursor, error)

func (f fetcherFunc) Fetch(_ context.Context, _ mailbox.Server, folder string, cur mailbox.Cursor, _ int) ([]mailbox.Fetched, mailbox.Cursor, error) {
	return f(folder, cur)
}

func TestSyncPassesAMessageNobodyCanRead(t *testing.T) {
	e := newEnv(t, nil)
	acc := imapAccount(t, e, mailbox.Server{Host: "imap.example.com", Port: 993})
	e.svc.fetcher = fetcherFunc(func(string, mailbox.Cursor) ([]mailbox.Fetched, mailbox.Cursor, error) {
		return []mailbox.Fetched{{UID: 4}, {UID: 5, Raw: mailboxtest.Message(5)}}, mailbox.Cursor{UIDValidity: 7, LastUID: 5}, nil
	})
	if n, err := e.svc.SyncNow(context.Background(), acc.ID); err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	f, err := e.st.Q.MailFolderList(context.Background(), acc.ID)
	if a, _ := e.svc.Account(context.Background(), acc.ID); err != nil || a.Error != "" || f[0].LastUid != 5 {
		t.Fatalf("%+v %q %v", f, a.Error, err)
	}
}

func TestAMissingFolderIsNamedAndTheOthersSync(t *testing.T) {
	e := newEnv(t, nil)
	ctx := context.Background()
	srv, add := mailboxtest.IMAPServerFolders(t, "alex", "secret")
	add("INBOX", mailboxtest.Message(1))
	add("Work", mailboxtest.Message(2))
	acc := imapAccount(t, e, srv)
	for _, f := range []string{"Archive 2025", "Work"} {
		exec(t, e, `INSERT INTO mail_folders (account_id, folder, target) VALUES (?, ?, 'inbox')`, acc.ID, f)
	}
	if n, err := e.svc.SyncNow(ctx, acc.ID); err != nil || n != 2 {
		t.Fatalf("synced %d %v", n, err)
	}
	a, _ := e.svc.Account(ctx, acc.ID)
	if a.Error != "" || !slices.Equal(a.MissingFolders, []string{"Archive 2025"}) || len(a.Folders) != 3 {
		t.Fatalf("%+v", a)
	}
	exec(t, e, `UPDATE mail_folders SET folder = 'Spam' WHERE folder = 'Archive 2025'`)
	if _, err := e.svc.SyncNow(ctx, acc.ID); err != nil {
		t.Fatal(err)
	}
	if a, _ := e.svc.Account(ctx, acc.ID); len(a.MissingFolders) != 0 {
		t.Fatalf("a folder that is back is still missing: %v", a.MissingFolders)
	}
}

func TestAFailingFolderHoldsNoOtherUp(t *testing.T) {
	for _, c := range []struct {
		err   error
		calls int
		code  string
	}{{mailbox.ErrProtocol, 2, errServer}, {mailbox.ErrAuth, 1, errAuth}, {mailbox.ErrConnect, 1, errConnect}} {
		e := newEnv(t, nil)
		acc := imapAccount(t, e, mailbox.Server{Host: "imap.example.com", Port: 993})
		exec(t, e, `INSERT INTO mail_folders (account_id, folder, target) VALUES (?, 'Archive', 'archive')`, acc.ID)
		calls := 0
		e.svc.fetcher = fetcherFunc(func(folder string, cur mailbox.Cursor) ([]mailbox.Fetched, mailbox.Cursor, error) {
			calls++
			if folder == "Archive" {
				return nil, cur, c.err
			}
			return nil, cur, nil
		})
		if _, err := e.svc.SyncNow(context.Background(), acc.ID); err != nil {
			t.Fatal(err)
		}
		if a, _ := e.svc.Account(context.Background(), acc.ID); calls != c.calls || a.Error != c.code || a.MissingFolders != nil {
			t.Errorf("%v: %d calls, %+v", c.err, calls, a)
		}
	}
}

func TestAHookAsksAgainForMailItCouldNotStore(t *testing.T) {
	e := newEnv(t, nil)
	a, err := e.svc.Create(context.Background(), MailAccountInput{Name: "H", Address: "alex@example.com", Kind: KindWebhook, HookProvider: "raw"})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("POST "+HookPath+"{hook}", e.svc.HookHandler())
	post := func() int {
		r := httptest.NewRequest(http.MethodPost, a.Hook.Path, strings.NewReader(string(mailboxtest.Message(2))))
		r.Header.Set("Content-Type", "message/rfc822")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code
	}
	exec(t, e, refuse)
	if c := post(); c != http.StatusServiceUnavailable {
		t.Fatalf("answered %d", c)
	}
	row, _ := e.st.Q.MailAccountGet(context.Background(), a.ID)
	if n, err := e.svc.receiveMany(context.Background(), row, [][]byte{mailboxtest.Message(1), mailboxtest.Message(2)}); err == nil {
		t.Fatalf("a batch with a lost mail counts as received: %d", n)
	}
	exec(t, e, `DROP TRIGGER refuse`)
	if c := post(); c != http.StatusOK || !slices.Equal(subjects(t, e), []string{"m1", "m2"}) {
		t.Fatalf("answered %d, stored %v", c, subjects(t, e))
	}
}
