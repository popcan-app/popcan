package numbers

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/store/db"
)

func (e *testEnv) ownerSend(t *testing.T, line, to string) {
	t.Helper()
	if _, err := e.svc.Send(context.Background(), ownerView, SmsSendInput{Line: line, To: to, Text: "x"}); err != nil {
		t.Fatal(err)
	}
}

func (e *testEnv) spendRows(t *testing.T) []db.TelSpend {
	t.Helper()
	rows, err := e.a.Store.DB.QueryContext(context.Background(), `SELECT id, account_id, line_id, at, cost, currency, estimated, remote_id FROM tel_spend ORDER BY rowid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []db.TelSpend
	for rows.Next() {
		var r db.TelSpend
		if err := rows.Scan(&r.ID, &r.AccountID, &r.LineID, &r.At, &r.Cost, &r.Currency, &r.Estimated, &r.RemoteID); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func TestSpendSurvivesDeletion(t *testing.T) {
	e := setup(t)
	acc, line := connectTwilio(t, e)
	ctx := context.Background()
	e.ownerSend(t, line.ID, "+15550142")
	e.ownerSend(t, line.ID, "+15550143")
	e.set.set(KeyStopAtMessages, "2")
	tl, _ := e.svc.Threads(ctx, ownerView, "", "", 0)
	if err := e.svc.DeleteThread(ctx, tl.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	if !e.svc.paused(ctx) {
		t.Fatal("deleting a conversation re-opened sending")
	}
	_ = e.a.Store.Q.TelMessagePrune(ctx, 1000)
	if !e.svc.paused(ctx) {
		t.Fatal("pruning re-opened sending")
	}
	if _, err := e.svc.Release(ctx, line.ID, "+15550101"); err != nil {
		t.Fatal(err)
	}
	if !e.svc.paused(ctx) {
		t.Fatal("releasing the line re-opened sending")
	}
	if _, err := e.svc.Disconnect(ctx, acc.ID, false); err != nil {
		t.Fatal(err)
	}
	u, err := e.svc.Usage(ctx)
	if err != nil || !u.Paused || u.Sent != 2 || len(u.Spend) != 1 || u.Spend[0].Micros != 15_800 {
		t.Fatalf("disconnecting the service re-opened sending %+v %v", u, err)
	}
}

func TestConcurrentSendsRespectTheLimit(t *testing.T) {
	e := setup(t)
	_, line := connectTwilio(t, e)
	ctx := context.Background()
	e.ownerSend(t, line.ID, "+15550142")
	e.ownerSend(t, line.ID, "+15550142")
	e.set.set(KeyStopAtMessages, "3")
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, paused := 0, 0
	for range 20 {
		wg.Go(func() {
			_, err := e.svc.Send(ctx, ownerView, SmsSendInput{Line: line.ID, To: "+15550142", Text: "race"})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, ErrPaused):
				paused++
			default:
				t.Errorf("unexpected %v", err)
			}
		})
	}
	wg.Wait()
	if ok != 1 || paused != 19 || e.sentCount() != 3 {
		t.Fatalf("sent %d, paused %d, provider got %d", ok, paused, e.sentCount())
	}
}

func TestMoneyLimitWithLatePrices(t *testing.T) {
	e := setup(t)
	acc, line := connectTwilio(t, e)
	ctx := context.Background()
	e.ownerSend(t, line.ID, "+15550142")
	e.fake.mu.Lock()
	e.fake.nullPrice = true
	e.fake.mu.Unlock()
	e.ownerSend(t, line.ID, "+15550143")
	rows := e.spendRows(t)
	if len(rows) != 2 || rows[1].Estimated != 1 || rows[1].Cost != 7_900 || rows[1].Currency != "USD" || rows[1].RemoteID == "" {
		t.Fatalf("an unpriced send must count at the highest known price %+v", rows)
	}
	e.svc.BackfillPrices(ctx)
	if r := e.spendRows(t)[1]; r.Estimated != 1 || e.fake.lookups != 1 {
		t.Fatalf("a still unpriced message changed %+v", r)
	}
	e.fake.mu.Lock()
	e.fake.lookup = "-0.0100"
	e.fake.mu.Unlock()
	e.svc.BackfillPrices(ctx)
	if r := e.spendRows(t)[1]; r.Estimated != 0 || r.Cost != 10_000 || r.Currency != "USD" {
		t.Fatalf("price not filled in %+v", r)
	}
	e.svc.BackfillPrices(ctx)
	if e.fake.lookups != 2 {
		t.Fatalf("priced rows looked up again: %d", e.fake.lookups)
	}
	u, _ := e.svc.Usage(ctx)
	if len(u.Spend) != 1 || u.Spend[0].Micros != 17_900 {
		t.Fatalf("spend %+v", u.Spend)
	}

	e.set.set(KeyStopAtCents, "400")
	if e.svc.paused(ctx) {
		t.Fatal("paused below the limit")
	}
	_ = e.a.Store.Q.TelAccountSetBalance(ctx, db.TelAccountSetBalanceParams{Balance: 1, BalanceCurrency: "USD", MonthSpend: 5_000_000, SpendCurrency: "USD", BalanceAt: clock.Unix(), ID: acc.ID})
	if !e.svc.paused(ctx) {
		t.Fatal("the provider's month spend is not a floor")
	}
	e.set.set(KeyStopAtCents, "600")
	if e.svc.paused(ctx) {
		t.Fatal("floor counted twice")
	}

	_ = e.a.Store.Q.TelAccountSetBalance(ctx, db.TelAccountSetBalanceParams{MonthSpend: -1, BalanceAt: clock.Unix(), ID: acc.ID})
	_, err := e.a.Store.DB.ExecContext(ctx, `INSERT INTO tel_spend (id, account_id, line_id, at, cost, currency, estimated) VALUES ('tx_eur', 'ta_gone', 'tl_gone', ?, 30000, 'EUR', 0)`, clock.Unix())
	if err != nil {
		t.Fatal(err)
	}
	e.set.set(KeyStopAtCents, "4")
	if e.svc.paused(ctx) {
		t.Fatal("currencies were added together")
	}
	e.set.set(KeyStopAtCents, "3")
	if !e.svc.paused(ctx) {
		t.Fatal("one currency over the limit must pause")
	}
}

func TestPriceUnknownForUnpricedProvider(t *testing.T) {
	e := setup(t)
	_, line := connectTwilio(t, e)
	ctx := context.Background()
	e.fake.mu.Lock()
	e.fake.nullPrice = true
	e.fake.mu.Unlock()
	e.ownerSend(t, line.ID, "+15550142")
	if r := e.spendRows(t); len(r) != 1 || r[0].Currency != "" || r[0].Estimated != 1 {
		t.Fatalf("%+v", r)
	}
	e.set.set(KeyStopAtCents, "100")
	if u, _ := e.svc.Usage(ctx); !u.Accounts[0].PriceUnknown {
		t.Fatal("not flagged")
	}
	if _, err := e.svc.Send(ctx, ownerView, SmsSendInput{Line: line.ID, To: "+15550142", Text: "x"}); !errors.Is(err, ErrPriceUnknown) {
		t.Fatal(err)
	}
	e.set.set(KeyStopAtCents, "0")
	e.set.set(KeyStopAtMessages, "10")
	e.ownerSend(t, line.ID, "+15550142")
}

func TestSpendSweep(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	old, recent := clock.Add(-400*24*time.Hour).Unix(), clock.Add(-300*24*time.Hour).Unix()
	_, err := e.a.Store.DB.ExecContext(ctx, `INSERT INTO tel_spend (id, account_id, line_id, at) VALUES ('tx_old', 'a', 'l', ?), ('tx_recent', 'a', 'l', ?)`, old, recent)
	if err != nil {
		t.Fatal(err)
	}
	e.svc.sweepSpend(ctx)
	if r := e.spendRows(t); len(r) != 1 || r[0].ID != "tx_recent" {
		t.Fatalf("%+v", r)
	}
}

func TestPendingApprovalCaps(t *testing.T) {
	e := setup(t)
	_, line := connectTwilio(t, e)
	ctx := context.Background()
	ask := func(token string) error {
		_, err := e.svc.Send(ctx, Viewer{TokenID: token}, SmsSendInput{Line: line.ID, To: "+15550142", Text: "hi"})
		return err
	}
	for i := range maxTokenPending {
		if err := ask("tok1"); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}
	if err := ask("tok1"); !errors.Is(err, ErrTooMany) {
		t.Fatalf("token over its cap: %v", err)
	}
	for range maxTokenPending {
		if err := ask("tok2"); err != nil {
			t.Fatal(err)
		}
	}
	for range maxPending - 2*maxTokenPending {
		if err := ask("tok3"); err != nil {
			t.Fatal(err)
		}
	}
	if err := ask("tok4"); !errors.Is(err, ErrTooMany) {
		t.Fatalf("service over its cap: %v", err)
	}
	restore := e.asToken(t, "numbers.read", "numbers.write")
	c, b := e.a.Do(http.MethodPost, "/api/v1/numbers/send", `{"line":"`+line.ID+`","to":"+15550142","text":"hi"}`)
	restore()
	if c != 429 {
		t.Fatalf("api %d %s", c, b)
	}
	if n, _ := e.a.Store.Q.TelPendingCount(ctx); n != maxPending {
		t.Fatalf("pending %d", n)
	}
	items, _, err := e.inbox.List(ctx, inbox.FilterAll, "", 200)
	if err != nil || len(items) != maxPending || maxPending >= 200 {
		t.Fatalf("approvals %d %v", len(items), err)
	}
	if e.sentCount() != 0 {
		t.Fatal("sent without approval")
	}
}

func TestApprovedSendFailureIsReported(t *testing.T) {
	e := setup(t)
	_, line := connectTwilio(t, e)
	ctx := context.Background()
	r, err := e.svc.Send(ctx, Viewer{TokenID: "tok1"}, SmsSendInput{Line: line.ID, To: "+15550142", Text: "Secret plans for Friday"})
	if err != nil {
		t.Fatal(err)
	}
	e.fake.mu.Lock()
	e.fake.failStatus = http.StatusBadRequest
	e.fake.mu.Unlock()
	it, _ := e.inbox.Get(ctx, r.Approval)
	if err := e.inbox.Decide(ctx, r.Approval, it.Nonce, inbox.AllowOnce); err != nil {
		t.Fatal(err)
	}
	tl, _ := e.svc.Threads(ctx, ownerView, "", "", 0)
	if len(tl.Items) != 1 {
		t.Fatalf("threads %+v", tl.Items)
	}
	d, _ := e.svc.Thread(ctx, ownerView, tl.Items[0].ID)
	if len(d.Messages) != 1 || d.Messages[0].Status != StatusFailed || d.Messages[0].Direction != "out" || d.Messages[0].Text != "Secret plans for Friday" {
		t.Fatalf("failed message not recorded %+v", d.Messages)
	}
	items, _, _ := e.inbox.List(ctx, inbox.FilterAll, "", 50)
	var msg *inbox.InboxItem
	for i := range items {
		if items[i].Kind == inbox.KindMessage {
			msg = &items[i]
		}
	}
	if msg == nil || msg.Body != "To +15550142 from "+line.Label+". The provider did not take the message." || msg.Conversation != d.ID || strings.Contains(msg.Body+msg.Title, "Secret") {
		t.Fatalf("owner not told %+v", msg)
	}
	if u, _ := e.svc.Usage(ctx); u.Sent != 0 || len(e.spendRows(t)) != 0 {
		t.Fatalf("a refused send stayed in the ledger %+v", u)
	}
}

func TestApprovedSendForReleasedLine(t *testing.T) {
	e := setup(t)
	_, line := connectTwilio(t, e)
	ctx := context.Background()
	if _, err := e.a.Store.DB.ExecContext(ctx, `INSERT INTO contacts (id, name, sort_key, phones, created_at, updated_at) VALUES ('c1', 'Mira Okafor', 'mira', '[{"label":"mobile","value":"+1 555 0142"}]', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	r, err := e.svc.Send(ctx, Viewer{TokenID: "tok1"}, SmsSendInput{Line: line.ID, To: "+15550142", Text: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	it, _ := e.inbox.Get(ctx, r.Approval)
	_, _ = e.a.Store.DB.ExecContext(ctx, `PRAGMA foreign_keys = OFF`)
	if _, err := e.a.Store.Q.TelLineDelete(ctx, line.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.inbox.Decide(ctx, r.Approval, it.Nonce, inbox.AllowOnce); err != nil {
		t.Fatal(err)
	}
	items, _, _ := e.inbox.List(ctx, inbox.FilterAll, "", 50)
	found := false
	for _, x := range items {
		found = found || (x.Kind == inbox.KindMessage && x.Body == "To +15550142. The line no longer exists.")
	}
	if !found || e.sentCount() != 0 {
		t.Fatalf("owner not told about a line that went away: %+v", items)
	}
}

func TestSplitVonage(t *testing.T) {
	for _, c := range [][3]string{
		{"secret\nsig", "secret", "sig"},
		{"secret\r\nsig\r\n", "secret", "sig"},
		{" secret \n\n sig ", "secret", "sig"},
		{"secret", "secret", ""},
		{"secret\nsig\nmore", "secret", "sig"},
		{"", "", ""},
	} {
		if a, b := splitVonage(c[0]); a != c[1] || b != c[2] {
			t.Errorf("%q: %q %q", c[0], a, b)
		}
	}
}
