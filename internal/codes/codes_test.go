package codes

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/store"
)

func seed(t *testing.T, st *store.Store, now time.Time) {
	t.Helper()
	ctx := context.Background()
	stmts := []string{
		`INSERT INTO mail_accounts (id, name, address, kind, created_at, updated_at) VALUES ('ma_1', 'Personal', 'me@example.com', 'webhook', 1, 1), ('ma_2', 'Work', 'w@example.com', 'webhook', 1, 1)`,
		`INSERT INTO mail_messages (id, account_id, folder, from_name, from_addr, code, at, created_at) VALUES
			('mm_new', 'ma_1', 'inbox', 'Shop', 'no-reply@shop.example.com', '482 113', 1, ?),
			('mm_work', 'ma_2', 'inbox', '', 'it@corp.example', '777 001', 1, ?),
			('mm_old', 'ma_1', 'inbox', 'Shop', 'no-reply@shop.example.com', '111 222', 1, ?),
			('mm_trash', 'ma_1', 'trash', 'Shop', 'no-reply@shop.example.com', '333 444', 1, ?),
			('mm_none', 'ma_1', 'inbox', 'Friend', 'f@example.org', '', 1, ?)`,
		`INSERT INTO tel_accounts (id, provider, name, hook_id, created_at) VALUES ('ta', 'twilio', 'T', 'h', 1)`,
		`INSERT INTO tel_lines (id, account_id, number, label, created_at) VALUES ('tl', 'ta', '+15550100', 'Main', 1)`,
		`INSERT INTO tel_threads (id, line_id, peer, last_at) VALUES ('tt', 'tl', '+15550199', 1)`,
		`INSERT INTO tel_messages (id, thread_id, direction, text, code, source, at, created_at) VALUES
			('sms_in', 'tt', 'in', 'x', '9021', 'hook', 1, ?),
			('sms_out', 'tt', 'out', 'x', '1234', 'sent', 1, ?)`,
	}
	args := [][]any{nil, {now.Unix() - 60, now.Unix() - 30, now.Unix() - 3600, now.Unix() - 10, now.Unix()}, nil, nil, nil, {now.Unix() - 120, now.Unix() - 5}}
	for i, s := range stmts {
		if _, err := st.DB.ExecContext(ctx, s, args[i]...); err != nil {
			t.Fatalf("seed %d: %v", i, err)
		}
	}
}

func TestListMergesSourcesAndExpires(t *testing.T) {
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Unix(1_800_000_000, 0)
	clock := now
	svc := New(Options{Store: st, Now: func() time.Time { return clock }})
	seed(t, st, now)
	ctx := context.Background()
	if svc.FromNotification(ctx, Notification{DeviceID: "d1", Device: "Pixel", App: "com.example.bank", AppLabel: "Bank", Key: "k1", Title: "Bank", Body: "Your verification code is 5521 09"}) != true {
		t.Fatal("notification code not stored")
	}
	if svc.FromNotification(ctx, Notification{DeviceID: "d1", Key: "k1", Title: "Bank", Body: "Your verification code is 5521 09"}) {
		t.Fatal("same notification stored twice")
	}
	if svc.FromNotification(ctx, Notification{DeviceID: "d1", Key: "k2", Title: "Chat", Body: "See you at 10"}) {
		t.Fatal("text without a code stored")
	}
	l, err := svc.List(ctx, Access{Allowed: true})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range l.Items {
		got = append(got, c.Source+":"+c.Code)
		if c.TotalSeconds != 600 || c.RemainingSeconds <= 0 || c.RemainingSeconds > 600 {
			t.Errorf("timing %+v", c)
		}
	}
	if strings.Join(got, ",") != "notification:5521 09,mail:777 001,mail:482 113,sms:9021" {
		t.Fatalf("codes %v", got)
	}
	if l.Items[2].RemainingSeconds != 540 || l.Items[2].Ref != "mm_new" || l.Items[2].Sender != "Shop" {
		t.Fatalf("mail code %+v", l.Items[2])
	}
	l, _ = svc.List(ctx, Access{Agent: true, Allowed: true, Mailboxes: []string{"ma_2"}})
	for _, c := range l.Items {
		if c.Source == SourceMail && c.Mailbox != "ma_2" {
			t.Fatalf("agent saw a code from a hidden mailbox: %+v", c)
		}
	}
	clock = now.Add(11 * time.Minute)
	svc.Sweep(ctx)
	if l, _ := svc.List(ctx, Access{Allowed: true}); len(l.Items) != 0 {
		t.Fatalf("expired codes listed: %+v", l.Items)
	}
	if n, _ := st.Q.CodeCount(ctx); n != 0 {
		t.Fatalf("expired codes kept: %d", n)
	}
}

func TestStoredCap(t *testing.T) {
	st, _ := store.Open(context.Background(), ":memory:")
	defer st.Close()
	now := time.Unix(1_800_000_000, 0)
	svc := New(Options{Store: st, Now: func() time.Time { return now }})
	ctx := context.Background()
	for i := range maxStored + 5 {
		svc.FromNotification(ctx, Notification{DeviceID: "d", Key: "k" + string(rune('a'+i%26)) + time.Duration(i).String(), Body: "code 4821"})
	}
	if n, _ := st.Q.CodeCount(ctx); n != maxStored {
		t.Fatalf("stored %d", n)
	}
}

func TestAPIAccess(t *testing.T) {
	a := apitest.New(t)
	now := time.Now()
	allow := false
	svc := New(Options{Store: a.Store, Access: func(ctx context.Context) Access {
		p, _ := api.PrincipalFrom(ctx)
		if p.Kind == "owner" {
			return Access{Allowed: true}
		}
		return Access{Agent: true, Allowed: allow}
	}})
	seed(t, a.Store, now)
	Register(a.API, svc)
	a.Start()
	a.Owner()
	code, body := a.Do(http.MethodGet, "/api/v1/codes", "")
	var l CodeList
	_ = json.Unmarshal([]byte(body), &l)
	if code != 200 || len(l.Items) != 3 {
		t.Fatalf("owner %d %s", code, body)
	}
	_, tok, _ := a.Auth.CreateAPIToken(context.Background(), "agent", []string{"mail.read"})
	a.Token = tok
	if c, _ := a.Do(http.MethodGet, "/api/v1/codes", ""); c != 403 {
		t.Fatalf("agent without permission: %d", c)
	}
	allow = true
	svc.FromNotification(context.Background(), Notification{DeviceID: "d1", Key: "k1", Title: "Bank", Body: "Your verification code is 5521 09"})
	sources := func() string {
		t.Helper()
		c, body := a.Do(http.MethodGet, "/api/v1/codes", "")
		if c != 200 {
			t.Fatalf("agent with permission: %d %s", c, body)
		}
		var l CodeList
		_ = json.Unmarshal([]byte(body), &l)
		seen := map[string]bool{}
		for _, it := range l.Items {
			seen[it.Source] = true
		}
		var out []string
		for _, s := range []string{SourceMail, SourceSMS, SourceNotified} {
			if seen[s] {
				out = append(out, s)
			}
		}
		return strings.Join(out, ",")
	}
	if got := sources(); got != "mail" {
		t.Fatalf("mail.read token saw sources %q", got)
	}
	_, tok, _ = a.Auth.CreateAPIToken(context.Background(), "agent-sms", []string{"mail.read", "numbers.read"})
	a.Token = tok
	if got := sources(); got != "mail,sms" {
		t.Fatalf("mail.read+numbers.read token saw sources %q", got)
	}
	_, tok, _ = a.Auth.CreateAPIToken(context.Background(), "agent-inbox", []string{"mail.read", "inbox.read"})
	a.Token = tok
	if got := sources(); got != "mail,notification" {
		t.Fatalf("mail.read+inbox.read token saw sources %q", got)
	}
	_, tok, _ = a.Auth.CreateAPIToken(context.Background(), "other", []string{"contacts.read"})
	a.Token = tok
	if c, _ := a.Do(http.MethodGet, "/api/v1/codes", ""); c != 403 {
		t.Fatalf("unscoped token: %d", c)
	}
}
