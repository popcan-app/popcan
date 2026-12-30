package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/store"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

type recorder struct {
	mu  sync.Mutex
	got []Resolution
}

func (r *recorder) Resolved(_ context.Context, res Resolution) error {
	r.mu.Lock()
	r.got = append(r.got, res)
	r.mu.Unlock()
	return nil
}

func newSvc(t *testing.T) (*Service, *clock) {
	t.Helper()
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	return New(st.Q, c.now, store.NopLogger()), c
}

func TestApprovalFlow(t *testing.T) {
	ctx := context.Background()
	s, c := newSvc(t)
	rec := &recorder{}
	s.OnResolved("agent", rec)
	tk, err := s.RequestApproval(ctx, ApprovalRequest{Asker: "agent", Ref: "run-1", Sender: "Built-in agent", Title: "Allow a payment step?", GrantKey: "pay:net.example.parcelo"})
	if err != nil || tk.ID == "" || tk.Decision != "" {
		t.Fatalf("request: %v %+v", err, tk)
	}
	it, _ := s.Get(ctx, tk.ID)
	if !it.NeedsYou || it.Nonce == "" || it.Status != StatusPending {
		t.Fatalf("item: %+v", it)
	}
	cases := []struct {
		name  string
		nonce string
		d     Decision
		want  error
	}{
		{"wrong nonce", "nope", AllowOnce, ErrNotPending},
		{"unknown decision", it.Nonce, "allow", ErrInvalid},
		{"allow always", it.Nonce, AllowAlways, nil},
		{"replay", it.Nonce, Deny, ErrNotPending},
	}
	for _, tc := range cases {
		if err := s.Decide(ctx, tk.ID, tc.nonce, tc.d); !errors.Is(err, tc.want) {
			t.Fatalf("%s: %v", tc.name, err)
		}
	}
	if len(rec.got) != 1 || rec.got[0].Decision != AllowAlways || rec.got[0].Ref != "run-1" {
		t.Fatalf("callbacks: %+v", rec.got)
	}
	tk2, err := s.RequestApproval(ctx, ApprovalRequest{Asker: "agent", Ref: "run-2", Title: "Again", GrantKey: "pay:net.example.parcelo"})
	if err != nil || tk2.ID != "" || tk2.Decision != AllowAlways {
		t.Fatalf("standing grant not applied: %+v", tk2)
	}
	if g, _ := s.Grants(ctx); len(g) != 1 {
		t.Fatal("grant list")
	}
	_ = s.RevokeGrant(ctx, "pay:net.example.parcelo")
	tk3, _ := s.RequestApproval(ctx, ApprovalRequest{Asker: "agent", Ref: "run-3", Title: "Again", TTL: time.Minute})
	if tk3.ID == "" {
		t.Fatal("revoked grant still applies")
	}
	it3, _ := s.Get(ctx, tk3.ID)
	if err := s.Decide(ctx, tk3.ID, it3.Nonce, AllowAlways); !errors.Is(err, ErrInvalid) {
		t.Fatalf("allow always without a grant key: %v", err)
	}
	c.add(2 * time.Minute)
	if err := s.Decide(ctx, tk3.ID, it3.Nonce, AllowOnce); !errors.Is(err, ErrNotPending) {
		t.Fatalf("expired approval accepted: %v", err)
	}
	if n := s.Sweep(ctx); n != 1 {
		t.Fatalf("sweep: %d", n)
	}
	if last := rec.got[len(rec.got)-1]; last.Decision != Expired || last.Ref != "run-3" {
		t.Fatalf("expiry callback: %+v", last)
	}
}

func TestQuestion(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	rec := &recorder{}
	s.OnResolved("mcp", rec)
	if _, err := s.Ask(ctx, QuestionRequest{Asker: "mcp", Title: "Which?"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("question without options or text accepted")
	}
	id, err := s.Ask(ctx, QuestionRequest{Asker: "mcp", Ref: "q1", Title: "Which coupon code?", Options: []string{"SPRING24", "BREAD20"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ asker, ref, status string }{{"mcp", "q1", StatusPending}, {"mcp", "q2", ""}, {"agent", "q1", ""}} {
		status, _, err := s.Question(ctx, id, tc.asker, tc.ref)
		if status != tc.status || (tc.status == "") != errors.Is(err, ErrNotFound) {
			t.Fatalf("%+v: %q %v", tc, status, err)
		}
	}
	it, _ := s.Get(ctx, id)
	if err := s.Answer(ctx, id, it.Nonce, "OTHER"); !errors.Is(err, ErrInvalid) {
		t.Fatal("answer outside the options accepted")
	}
	if err := s.Answer(ctx, id, it.Nonce, "BREAD20"); err != nil {
		t.Fatal(err)
	}
	if len(rec.got) != 1 || rec.got[0].Answer != "BREAD20" || rec.got[0].Ref != "q1" {
		t.Fatalf("callback: %+v", rec.got)
	}
	if status, answer, _ := s.Question(ctx, id, "mcp", "q1"); status != StatusAnswered || answer != "BREAD20" {
		t.Fatal(status, answer)
	}
	if err := s.Decide(ctx, id, it.Nonce, Deny); !errors.Is(err, ErrNotPending) {
		t.Fatal("an answered question was declined")
	}
	if err := s.Decide(ctx, id, it.Nonce, AllowOnce); !errors.Is(err, ErrInvalid) {
		t.Fatal("a question decided as an approval")
	}
	for _, tc := range []struct {
		name      string
		req       QuestionRequest
		details   string
		allowText bool
	}{
		{"details", QuestionRequest{Details: "@@ -1 +1 @@\n-a\n+b\n", Options: []string{"Keep"}}, "@@ -1 +1 @@\n-a\n+b", false},
		{"free text", QuestionRequest{AllowText: true, Details: "ignored"}, "", true},
		{"details that spell the text flag", QuestionRequest{Details: "text", Options: []string{"Keep"}}, "", false},
		{"capped", QuestionRequest{Details: strings.Repeat("d", MaxDetails+10), Options: []string{"Keep"}}, strings.Repeat("d", MaxDetails), false},
	} {
		tc.req.Asker, tc.req.Ref, tc.req.Title = "mcp", tc.name, "Look"
		id, err := s.Ask(ctx, tc.req)
		if err != nil {
			t.Fatal(tc.name, err)
		}
		it, _ := s.Get(ctx, id)
		if it.Details != tc.details || it.AllowText != tc.allowText {
			t.Errorf("%s: details %d bytes, allowText %v", tc.name, len(it.Details), it.AllowText)
		}
	}
}

func TestNotificationsMuteAndCaps(t *testing.T) {
	ctx := context.Background()
	s, c := newSvc(t)
	long := strings.Repeat("x", 10_000)
	id, err := s.Notify(ctx, Notification{App: "net.example.chat", AppLabel: "Chatterly", Key: "k1", Title: "Mira\x1b[31m", Body: long, Reply: true, Actions: []string{"Track", "", "a", "b", "c", "d"}})
	if err != nil {
		t.Fatal(err)
	}
	it, _ := s.Get(ctx, id)
	if strings.ContainsRune(it.Title, 0x1b) || len([]rune(it.Body)) != maxBody || len(it.Actions) != maxActions || !it.NeedsYou {
		t.Fatalf("caps: %q %d %v", it.Title, len(it.Body), it.Actions)
	}
	if err := s.Reply(ctx, id, "on my way"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("reply without devices: %v", err)
	}
	fd := &FakeDevices{}
	s.SetDevices(fd)
	if err := s.Reply(ctx, id, "on my way"); err != nil {
		t.Fatal(err)
	}
	if err := s.Act(ctx, id, "Nope"); !errors.Is(err, ErrInvalid) {
		t.Fatal("unknown action accepted")
	}
	if err := s.Act(ctx, id, "Track"); err != nil || len(fd.Actions) != 1 || len(fd.Replies) != 1 {
		t.Fatalf("act: %v %v", err, fd.Actions)
	}
	it, _ = s.Get(ctx, id)
	if it.NeedsYou || it.Unread || len(it.Thread) != 2 || !it.Thread[1].Out {
		t.Fatalf("after reply: needs %v, %d messages", it.NeedsYou, len(it.Thread))
	}
	c.add(time.Second)
	if err := s.Mute(ctx, id); err != nil {
		t.Fatal(err)
	}
	if id2, _ := s.Notify(ctx, Notification{App: "net.example.chat", Title: "Again"}); id2 != "" {
		t.Fatal("muted sender still delivered")
	}
	if m, _ := s.Mutes(ctx); len(m) != 1 {
		t.Fatal("mutes")
	}
	if _, err := s.Get(ctx, id); err != nil {
		t.Fatal(err)
	}
	items, _, _ := s.List(ctx, FilterAll, "", 0)
	if len(items) != 0 {
		t.Fatalf("muted items still listed: %d", len(items))
	}
	if on, err := s.AppForwarding(ctx, "net.example.chat"); err != nil || on {
		t.Fatal("muted app reported as forwarded")
	}
	if err := s.SetAppForwarding(ctx, "net.example.chat", "", true); err != nil {
		t.Fatal(err)
	}
	if id3, _ := s.Notify(ctx, Notification{App: "net.example.chat", Title: "Back"}); id3 == "" {
		t.Fatal("forwarding on, still dropped")
	}
	if err := s.SetAppForwarding(ctx, "org.example.quiet", "Quiet", false); err != nil {
		t.Fatal(err)
	}
	if id4, _ := s.Notify(ctx, Notification{App: "org.example.quiet", Title: "Hi"}); id4 != "" {
		t.Fatal("forwarding off, still delivered")
	}
	if err := s.SetAppForwarding(ctx, "", "", false); !errors.Is(err, ErrInvalid) {
		t.Fatal("empty package accepted")
	}
	tk, _ := s.RequestApproval(ctx, ApprovalRequest{Asker: "a", Title: "x"})
	if err := s.Mute(ctx, tk.ID); !errors.Is(err, ErrInvalid) {
		t.Fatal("approvals must not be mutable")
	}
	if err := s.MarkDone(ctx, tk.ID); !errors.Is(err, ErrNotPending) {
		t.Fatal("a pending approval was dismissed")
	}
}

func TestListPagingAndFilters(t *testing.T) {
	ctx := context.Background()
	s, c := newSvc(t)
	for i := range 7 {
		c.add(time.Second)
		if i%2 == 0 {
			_, _ = s.Post(ctx, Message{Kind: KindInfo, Source: "agent", Sender: "Built-in agent", Title: "Digest"})
		} else {
			_, _ = s.Notify(ctx, Notification{App: "net.example.fit", Title: "Run"})
		}
	}
	seen := map[string]bool{}
	cursor := ""
	var last int64 = 1 << 62
	for {
		items, next, err := s.List(ctx, FilterAll, cursor, 3)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range items {
			if seen[it.ID] || it.CreatedAt > last {
				t.Fatal("duplicate or out of order")
			}
			seen[it.ID], last = true, it.CreatedAt
		}
		if next == "" {
			break
		}
		cursor = next
	}
	if len(seen) != 7 {
		t.Fatalf("paged %d", len(seen))
	}
	for f, want := range map[Filter]int{FilterApp: 3, FilterAgent: 4, FilterNeeds: 0} {
		items, _, _ := s.List(ctx, f, "", 50)
		if len(items) != want {
			t.Errorf("%s: %d", f, len(items))
		}
	}
	if _, _, err := s.List(ctx, "weird", "", 1); !errors.Is(err, ErrInvalid) {
		t.Fatal("unknown filter")
	}
	if cn := s.Counts(ctx); cn.Unread != 7 {
		t.Fatalf("counts %+v", cn)
	}
	_ = s.MarkAllRead(ctx)
	if cn := s.Counts(ctx); cn.Unread != 0 {
		t.Fatalf("counts after read %+v", cn)
	}
}

func TestPendingCap(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	for range maxPending {
		if _, err := s.RequestApproval(ctx, ApprovalRequest{Asker: "a", Title: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.RequestApproval(ctx, ApprovalRequest{Asker: "a", Title: "x"}); !errors.Is(err, ErrFull) {
		t.Fatalf("flood not capped: %v", err)
	}
}

func TestAPIOnlyOwnerApproves(t *testing.T) {
	e := apitest.New(t)
	s := New(e.Store.Q, time.Now, store.NopLogger())
	Register(e.API, s)
	e.Start()
	e.Owner()
	ctx := context.Background()
	tk, _ := s.RequestApproval(ctx, ApprovalRequest{Asker: "agent", Title: "Pay?"})
	_, tok, err := e.Auth.CreateAPIToken(ctx, "mcp", []string{"inbox.*"})
	if err != nil {
		t.Fatal(err)
	}
	code, body := e.Do(http.MethodGet, "/api/v1/inbox?filter=needs", "")
	var out struct {
		Items  []InboxItem `json:"items"`
		Counts InboxCounts `json:"counts"`
	}
	if code != 200 || json.Unmarshal([]byte(body), &out) != nil || len(out.Items) != 1 || out.Counts.Needs != 1 {
		t.Fatalf("list %d %s", code, body)
	}
	nonce := out.Items[0].Nonce
	owner := e.Token
	e.Token = tok
	if c, _ := e.Do(http.MethodPost, "/api/v1/inbox/"+tk.ID+"/decision", `{"decision":"allow-once","nonce":"`+nonce+`"}`); c != 403 {
		t.Fatalf("token approved a risky step: %d", c)
	}
	if c, _ := e.Do(http.MethodGet, "/api/v1/inbox", ""); c != 200 {
		t.Fatalf("token read: %d", c)
	}
	e.Token = owner
	if c, _ := e.Do(http.MethodPost, "/api/v1/inbox/"+tk.ID+"/decision", `{"decision":"allow-once","nonce":"bad"}`); c != 409 {
		t.Fatalf("bad nonce: %d", c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/inbox/"+tk.ID+"/decision", `{"decision":"allow-once","nonce":"`+nonce+`"}`); c != 204 {
		t.Fatalf("owner decision: %d", c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/inbox/"+tk.ID+"/done", ""); c != 204 {
		t.Fatalf("done: %d", c)
	}
	if c, _ := e.Do(http.MethodGet, "/api/v1/inbox/inb_missing", ""); c != 404 {
		t.Fatalf("missing: %d", c)
	}
	if c, _ := e.Do(http.MethodGet, "/api/v1/inbox?cursor=bad", ""); c != 422 {
		t.Fatalf("bad cursor: %d", c)
	}
}

func TestForwarding(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	n := Notification{App: "com.example.notes", AppLabel: "Notes", Key: "k1", Title: "Reminder"}
	for _, tc := range []struct {
		name   string
		set    bool
		on     bool
		posted bool
	}{
		{"default forwards", false, true, true},
		{"switched off drops", true, false, false},
		{"switched on again forwards", true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.set {
				if err := s.SetForwarding(ctx, tc.on); err != nil {
					t.Fatal(err)
				}
			}
			id, err := s.Notify(ctx, n)
			if err != nil || (id != "") != tc.posted {
				t.Fatalf("notify: %q %v, want posted %v", id, err, tc.posted)
			}
			if s.Forwarding(ctx) != tc.posted {
				t.Fatal("forwarding state disagrees")
			}
		})
	}
}

func TestNotificationUpdatesInPlace(t *testing.T) {
	ctx := context.Background()
	s, c := newSvc(t)
	base := Notification{App: "net.example.chat", AppLabel: "Chatterly", Key: "k1", Title: "Mira", Body: "Dinner tonight?", Reply: true}
	id, err := s.Notify(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	it, _ := s.Get(ctx, id)
	if len(it.Thread) != 1 || it.Thread[0].Out || it.Thread[0].Text != "Dinner tonight?" || it.Thread[0].Sender != "Mira" {
		t.Fatalf("first message: %+v", it.Thread)
	}
	s.SetDevices(&FakeDevices{})
	if err := s.Reply(ctx, id, "Yes, 19:00"); err != nil {
		t.Fatal(err)
	}
	_ = s.MarkRead(ctx, id)
	cases := []struct {
		name     string
		n        Notification
		sameID   bool
		thread   int
		needsYou bool
		unread   bool
	}{
		{"echo of the reply keeps it answered", withThread(base, msg(false, "Mira", "Dinner tonight?"), msg(true, "", "Yes, 19:00")), true, 2, false, false},
		{"a new incoming message reopens it", withThread(base, msg(false, "Mira", "Dinner tonight?"), msg(true, "", "Yes, 19:00"), msg(false, "Mira", "Great!")), true, 3, true, true},
		{"no device thread appends the body", withBody(base, "See you"), true, 4, true, true},
		{"the same body again adds nothing and keeps it read", withBody(base, "See you"), true, 4, true, false},
		{"another key is its own item", Notification{App: "net.example.chat", Key: "k2", Title: "Mira", Body: "Hi", Reply: true}, false, 1, true, true},
	}
	for _, tc := range cases {
		c.add(time.Second)
		_ = s.MarkRead(ctx, id)
		got, err := s.Notify(ctx, tc.n)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if (got == id) != tc.sameID {
			t.Fatalf("%s: id %s vs %s", tc.name, got, id)
		}
		it, _ := s.Get(ctx, got)
		if len(it.Thread) != tc.thread || it.NeedsYou != tc.needsYou || it.Unread != tc.unread {
			t.Fatalf("%s: thread %d needs %v unread %v", tc.name, len(it.Thread), it.NeedsYou, it.Unread)
		}
	}
	plain := Notification{App: "net.example.parcel", Key: "p1", Title: "Parcel", Body: "Out for delivery"}
	pid, _ := s.Notify(ctx, plain)
	for _, step := range []struct {
		body   string
		unread bool
	}{{"Out for delivery", false}, {"Delivered", true}} {
		_ = s.MarkRead(ctx, pid)
		if got, _ := s.Notify(ctx, withBody(plain, step.body)); got != pid {
			t.Fatal("plain notification not updated in place")
		}
		if it, _ := s.Get(ctx, pid); it.Unread != step.unread || it.Body != step.body {
			t.Fatalf("plain update %q: unread %v", step.body, it.Unread)
		}
	}
	if err := s.MarkDone(ctx, id); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Notify(ctx, withBody(base, "Later")); got == id || got == "" {
		t.Fatal("a notification after done must open a new item")
	}
}

func TestNotificationThreadAttacks(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	flood := make([]InboxMessage, 0, 5001)
	for i := range 5000 {
		flood = append(flood, InboxMessage{Sender: strings.Repeat("s", 1000) + "\u202e", Text: strings.Repeat("t", 5000) + string(rune('a'+i%26))})
	}
	flood = append(flood, InboxMessage{Sender: "x", Text: "\x00\x07"})
	key := strings.Repeat("k", 5000)
	n := Notification{App: "net.example.chat", Key: key, Title: "T", Reply: true, Thread: flood}
	id, err := s.Notify(ctx, n)
	if err != nil {
		t.Fatal(err)
	}
	it, _ := s.Get(ctx, id)
	if len(it.Thread) == 0 || len(it.Thread) > maxThread {
		t.Fatalf("thread not capped: %d", len(it.Thread))
	}
	for _, m := range it.Thread {
		if m.Text == "" || len([]rune(m.Text)) > maxThreadText || len([]rune(m.Sender)) > maxTitle || strings.ContainsAny(m.Text+m.Sender, "\x00\x07\u202e") {
			t.Fatalf("message not cleaned: %d %d", len(m.Text), len(m.Sender))
		}
	}
	if again, err := s.Notify(ctx, n); err != nil || again != id {
		t.Fatalf("an oversized key must still match its item: %v", err)
	}
}

func msg(out bool, sender, text string) InboxMessage {
	return InboxMessage{Out: out, Sender: sender, Text: text}
}

func withThread(n Notification, m ...InboxMessage) Notification {
	n.Thread = m
	return n
}

func withBody(n Notification, body string) Notification {
	n.Body = body
	return n
}

func TestChatItems(t *testing.T) {
	ctx := context.Background()
	s, c := newSvc(t)
	rec := &recorder{}
	s.OnResolved("agent", rec)
	var heard []string
	s.OnChat(func(chat string) { heard = append(heard, chat) })
	inChat := chatref.With(ctx, chatref.Ref{Chat: "chat_a", Agent: "Claude"})
	long := strings.Repeat("x", maxChatID+1)
	cases := []struct {
		name string
		ctx  context.Context
		req  ApprovalRequest
		want string
	}{
		{"no chat", ctx, ApprovalRequest{}, ""},
		{"from the context", inChat, ApprovalRequest{}, "chat_a"},
		{"explicit wins", inChat, ApprovalRequest{Chat: "chat_b"}, "chat_b"},
		{"too long is dropped", ctx, ApprovalRequest{Chat: long}, ""},
		{"control characters", ctx, ApprovalRequest{Chat: "chat_\x07c"}, "chat_c"},
	}
	ids := map[string]string{}
	for i, tc := range cases {
		tc.req.Asker, tc.req.Ref, tc.req.Title = "agent", "r"+string(rune('0'+i)), "Step "+tc.name
		tk, err := s.RequestApproval(tc.ctx, tc.req)
		if err != nil {
			t.Fatal(tc.name, err)
		}
		if it, _ := s.Get(ctx, tk.ID); it.Chat != tc.want {
			t.Fatalf("%s: chat %q, want %q", tc.name, it.Chat, tc.want)
		}
		ids[tc.name] = tk.ID
	}
	c.add(time.Second)
	q, err := s.Ask(inChat, QuestionRequest{Asker: "skills", Ref: "sap_1", Title: "Keep it?", Options: []string{"Keep", "Revert"}, Skill: "hi", Details: "+a"})
	if err != nil {
		t.Fatal(err)
	}
	c.add(time.Second)
	if _, err := s.Post(inChat, Message{Kind: KindMessage, Title: "Not a request"}); err != nil {
		t.Fatal(err)
	}
	list, err := s.PendingForChat(ctx, "chat_a")
	if err != nil || len(list) != 2 || list[0].ID != ids["from the context"] || list[1].ID != q || list[1].Skill != "hi" || list[1].Details != "+a" {
		t.Fatalf("%v %+v", err, list)
	}
	if other, _ := s.PendingForChat(ctx, "chat_b"); len(other) != 1 || other[0].ID != ids["explicit wins"] {
		t.Fatalf("%+v", other)
	}
	for _, chat := range []string{"", long, "chat_none"} {
		if got, err := s.PendingForChat(ctx, chat); err != nil || got == nil || len(got) != 0 {
			t.Fatalf("%q: %v %+v", chat, err, got)
		}
	}
	if got, err := s.ChatsWaiting(ctx, []string{"chat_a", "chat_b", "chat_none"}); err != nil || len(got) != 2 || !got["chat_a"] || !got["chat_b"] {
		t.Fatalf("%v %v", err, got)
	}
	it, _ := s.Get(ctx, ids["from the context"])
	if err := s.Decide(ctx, it.ID, it.Nonce, Deny); err != nil {
		t.Fatal(err)
	}
	if err := s.Withdraw(ctx, ids["explicit wins"]); err != nil {
		t.Fatal(err)
	}
	if err := s.Withdraw(ctx, ids["explicit wins"]); !errors.Is(err, ErrNotPending) {
		t.Fatal(err)
	}
	if err := s.Withdraw(ctx, "inb_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if got, _ := s.Get(ctx, ids["explicit wins"]); got.Status != StatusExpired || got.NeedsYou {
		t.Fatalf("%+v", got)
	}
	if len(rec.got) != 2 || rec.got[1].Decision != Expired || rec.got[1].Ref != "r2" {
		t.Fatalf("%+v", rec.got)
	}
	if list, _ := s.PendingForChat(ctx, "chat_a"); len(list) != 1 || list[0].ID != q {
		t.Fatalf("answered items leave the chat: %+v", list)
	}
	if list, _ := s.PendingForChat(ctx, "chat_b"); len(list) != 0 {
		t.Fatalf("withdrawn items leave the chat: %+v", list)
	}
	if got, err := s.ChatsWaiting(ctx, []string{"chat_a", "chat_b"}); err != nil || len(got) != 1 || !got["chat_a"] {
		t.Fatalf("%v %v", err, got)
	}

	if err := s.SetChat(ctx, ids["no chat"], "chat_r"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id, chat string
		want     error
	}{
		{ids["no chat"], "chat_s", ErrNotFound},
		{"inb_missing", "chat_s", ErrNotFound},
		{ids["no chat"], "", ErrInvalid},
		{ids["no chat"], long, ErrInvalid},
	} {
		if err := s.SetChat(ctx, tc.id, tc.chat); !errors.Is(err, tc.want) {
			t.Fatalf("SetChat(%q, %q) = %v, want %v", tc.id, tc.chat, err, tc.want)
		}
	}
	if got, _ := s.Get(ctx, ids["no chat"]); got.Chat != "chat_r" {
		t.Fatalf("%+v", got)
	}
	if want := "chat_a chat_b chat_c chat_a chat_a chat_a chat_b chat_r"; strings.Join(heard, " ") != want {
		t.Fatalf("chats told: %v, want %s", heard, want)
	}
}

func TestStaleNotifications(t *testing.T) {
	ctx := context.Background()
	s, c := newSvc(t)
	fd := &FakeDevices{Stopped: true}
	s.SetDevices(fd)
	post := func(key, title string) string {
		id, err := s.Notify(ctx, Notification{App: "net.example.chat", AppLabel: "Chat", Key: key, Title: title, Body: "hi", Reply: true, Actions: []string{"Read"}})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	a, b := post("k1", "Ann"), post("k2", "Bob")
	if it, _ := s.Get(ctx, a); it.Stale || !it.PhoneOff {
		t.Fatalf("fresh item on a stopped device %+v", it)
	}
	c.add(time.Second)
	s.Removed(ctx, "k1")
	for _, tc := range []struct {
		name string
		call func() error
		want error
	}{
		{"reply", func() error { return s.Reply(ctx, a, "yes") }, ErrGone},
		{"action", func() error { return s.Act(ctx, a, "Read") }, ErrGone},
		{"open launches the app", func() error { return s.Open(ctx, a) }, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(); !errors.Is(err, tc.want) {
				t.Fatalf("got %v", err)
			}
		})
	}
	if len(fd.Replies)+len(fd.Actions) != 0 || len(fd.Opens) != 1 || fd.Opens[0] != "/net.example.chat" {
		t.Fatalf("a stale item reached the device: %+v", fd)
	}
	if it, _ := s.Get(ctx, a); !it.Stale || it.PhoneOff {
		t.Fatalf("removed item %+v", it)
	}
	s.Present(ctx, "k1")
	if it, _ := s.Get(ctx, a); it.Stale {
		t.Fatal("present again but still stale")
	}
	s.Resynced(ctx, []string{"k1"})
	if it, _ := s.Get(ctx, b); !it.Stale {
		t.Fatal("missing from the device's list but not stale")
	}
	post("k2", "Bob")
	if it, _ := s.Get(ctx, b); it.Stale {
		t.Fatal("posted again but still stale")
	}
	fd.Err = ErrGone
	if err := s.Act(ctx, b, "Read"); !errors.Is(err, ErrGone) {
		t.Fatalf("device said gone: %v", err)
	}
	if it, _ := s.Get(ctx, b); !it.Stale {
		t.Fatal("a notification the device no longer has is not marked stale")
	}
	post("k2", "Bob")
	fd.Err = ErrNoAction
	if err := s.Act(ctx, b, "Read"); !errors.Is(err, ErrNoAction) {
		t.Fatalf("device said no such action: %v", err)
	}
	if it, _ := s.Get(ctx, b); it.Stale {
		t.Fatal("a missing action marked the notification stale")
	}
	fd.Err = errors.New("boom")
	if err := s.Reply(ctx, a, "yes"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("other device errors: %v", err)
	}
	if err := s.Open(ctx, "inb_nosuch"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	msg, _ := s.Post(ctx, Message{Kind: KindMessage, Title: "note"})
	if err := s.Open(ctx, msg); !errors.Is(err, ErrInvalid) {
		t.Fatal("opened a message on a device")
	}
}

func TestSeenNotifications(t *testing.T) {
	ctx := context.Background()
	s, c := newSvc(t)
	h1, h2 := []byte("one"), []byte("two")
	for _, tc := range []struct {
		name    string
		advance time.Duration
		hash    []byte
		want    bool
	}{
		{"first time", 0, h1, false},
		{"same content", time.Hour, h1, true},
		{"changed content", 0, h2, false},
		{"refreshed after a day keeps it", 6 * 24 * time.Hour, h2, true},
		{"still seen within a week of the refresh", 6 * 24 * time.Hour, h2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.add(tc.advance)
			got := s.Seen(ctx, "k1", tc.hash)
			if got != tc.want {
				t.Fatalf("got %v", got)
			}
			if !got {
				if s.Seen(ctx, "k1", tc.hash) {
					t.Fatal("seen before it was marked")
				}
				s.MarkSeen(ctx, "k1", tc.hash)
			}
		})
	}
	c.add(8 * 24 * time.Hour)
	s.Sweep(ctx)
	if s.Seen(ctx, "k1", h2) {
		t.Fatal("pruned after a week but still seen")
	}
	if s.Seen(ctx, "k2", []byte("x")) {
		t.Fatal("another key shares the record")
	}
}

func TestNotificationRef(t *testing.T) {
	long := "0|net.example.chat|1|" + strings.Repeat("x", 300) + "|10071"
	for _, tc := range []struct {
		name   string
		key    string
		hashed bool
	}{
		{"empty", "", false},
		{"plain key", "0|net.example.chat|1|null|10071", false},
		{"longer than a ref", long, true},
		{"runs of spaces", "0|net.example.chat|1|a  b|10071", true},
		{"a tab", "0|net.example.chat|1|a\tb|10071", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := NotificationRef(tc.key)
			if hashed := strings.HasPrefix(got, "sha256:"); hashed != tc.hashed || (!tc.hashed && got != tc.key) {
				t.Fatalf("got %q", got)
			}
			if len(got) > maxRef || got != NotificationRef(tc.key) {
				t.Fatalf("not a stable ref: %q", got)
			}
		})
	}
	if NotificationRef(long) == NotificationRef(long+"y") {
		t.Fatal("two keys share a ref")
	}
}

func TestStaleLongKeys(t *testing.T) {
	ctx := context.Background()
	for _, key := range []string{
		"0|net.example.chat|1|" + strings.Repeat("tag ", 80) + "|10071",
		"0|net.example.chat|1|a  b|10071",
	} {
		t.Run(key[:24], func(t *testing.T) {
			s, _ := newSvc(t)
			fd := &FakeDevices{}
			s.SetDevices(fd)
			id, err := s.Notify(ctx, Notification{App: "net.example.chat", Key: key, Title: "Ann", Body: "hi", Reply: true})
			if err != nil {
				t.Fatal(err)
			}
			stale := func() bool { it, _ := s.Get(ctx, id); return it.Stale }
			s.Resynced(ctx, []string{key})
			if stale() {
				t.Fatal("still on the device but stale")
			}
			s.Removed(ctx, key)
			if !stale() {
				t.Fatal("removed but not stale")
			}
			s.Present(ctx, key)
			if stale() {
				t.Fatal("present again but stale")
			}
			if err := s.Reply(ctx, id, "yes"); err != nil || len(fd.Replies) != 1 || fd.Replies[0] != NotificationRef(key) {
				t.Fatalf("reply %v %v", err, fd.Replies)
			}
		})
	}
}

func TestRecentNotifications(t *testing.T) {
	ctx := context.Background()
	s, c := newSvc(t)
	for i, n := range []Notification{
		{App: "net.example.bank", AppLabel: "Bank", Key: "k1", Title: "Code", Body: "123456 is your code"},
		{App: "net.example.chat", AppLabel: "Chat", Key: "k2", Title: "Ann", Body: "hi", Reply: true},
		{App: "net.example.bank", AppLabel: "Bank", Key: "k3", Title: "Login", Body: "new login"},
	} {
		c.add(time.Minute)
		if _, err := s.Notify(ctx, n); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := s.Post(ctx, Message{Kind: KindMessage, Title: "not a notification"}); err != nil {
		t.Fatal(err)
	}
	start := time.Unix(1_800_000_000, 0)
	for _, tc := range []struct {
		name string
		f    RecentFilter
		want []string
	}{
		{"all, newest first", RecentFilter{}, []string{"Login", "Ann", "Code"}},
		{"one app", RecentFilter{App: "net.example.bank"}, []string{"Login", "Code"}},
		{"since", RecentFilter{Since: start.Add(2 * time.Minute)}, []string{"Login", "Ann"}},
		{"limit", RecentFilter{Limit: 1}, []string{"Login"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.RecentNotifications(ctx, tc.f)
			if err != nil {
				t.Fatal(err)
			}
			var titles []string
			for _, n := range got {
				titles = append(titles, n.Title)
			}
			if !slices.Equal(titles, tc.want) {
				t.Fatalf("got %v", titles)
			}
		})
	}
	got, _ := s.RecentNotifications(ctx, RecentFilter{App: "net.example.chat"})
	if len(got) != 1 || got[0].App != "net.example.chat" || got[0].AppLabel != "Chat" || len(got[0].Thread) != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestAPINotificationOnDevice(t *testing.T) {
	e := apitest.New(t)
	s := New(e.Store.Q, time.Now, store.NopLogger())
	fd := &FakeDevices{}
	s.SetDevices(fd)
	Register(e.API, s)
	e.Start()
	e.Owner()
	ctx := context.Background()
	id, err := s.Notify(ctx, Notification{App: "net.example.chat", Key: "k1", Title: "Ann", Reply: true})
	if err != nil {
		t.Fatal(err)
	}
	_, tok, err := e.Auth.CreateAPIToken(ctx, "mcp", []string{"inbox.*"})
	if err != nil {
		t.Fatal(err)
	}
	owner := e.Token
	for _, tc := range []struct {
		name  string
		token string
		path  string
		body  string
		setup func()
		want  int
	}{
		{"a token cannot open", tok, "/open", "", nil, 403},
		{"a token cannot reply", tok, "/reply", `{"text":"x"}`, nil, 403},
		{"owner opens", owner, "/open", "", nil, 204},
		{"device lost it", owner, "/reply", `{"text":"x"}`, func() { fd.Err = ErrGone }, 410},
		{"stale replies never reach the device", owner, "/reply", `{"text":"x"}`, func() { fd.Err = nil }, 410},
		{"stale opens the app", owner, "/open", "", nil, 204},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.setup != nil {
				tc.setup()
			}
			e.Token = tc.token
			if c, body := e.Do(http.MethodPost, "/api/v1/inbox/"+id+tc.path, tc.body); c != tc.want {
				t.Fatalf("got %d %s", c, body)
			}
		})
	}
	if len(fd.Opens) != 2 || fd.Opens[0] != "k1/net.example.chat" || fd.Opens[1] != "/net.example.chat" || len(fd.Replies) != 1 {
		t.Fatalf("%+v", fd)
	}
}

func TestASignInIsNotAnsweredInTheInbox(t *testing.T) {
	ctx := context.Background()
	s, c := newSvc(t)
	id, err := s.SignIn(ctx, SignInItem{Asker: "signin", Request: "signin_1", Sender: "Claude", Title: "Sign in to Shop", Reason: "To read your orders", TTL: 10 * time.Minute, Chat: "chat_1"})
	if err != nil {
		t.Fatal(err)
	}
	it, err := s.Get(ctx, id)
	if err != nil || it.Kind != KindSignIn || it.SignIn != "signin_1" || !it.NeedsYou || it.Body != "To read your orders" {
		t.Fatalf("%+v %v", it, err)
	}
	if l, _ := s.PendingForChat(ctx, "chat_1"); len(l) != 1 {
		t.Fatalf("%+v", l)
	}
	for _, d := range []Decision{AllowOnce, AllowAlways, Deny} {
		if err := s.Decide(ctx, id, it.Nonce, d); err == nil {
			t.Fatalf("%s closed a sign-in", d)
		}
	}
	if err := s.Answer(ctx, id, it.Nonce, "hunter2"); err == nil {
		t.Fatal("a typed answer was taken")
	}
	if err := s.Reply(ctx, id, "hunter2"); err == nil {
		t.Fatal("a reply was taken")
	}
	if it, _ = s.Get(ctx, id); it.Status != StatusPending {
		t.Fatalf("%+v", it)
	}
	if err := CloseSignIn(ctx, s.q, id, "answered", c.now()); err != nil {
		t.Fatal(err)
	}
	if it, _ = s.Get(ctx, id); it.NeedsYou || it.Status != "answered" {
		t.Fatalf("%+v", it)
	}
	if _, err := s.SignIn(ctx, SignInItem{Title: "x"}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

func TestWhatWentAheadIsOnRecord(t *testing.T) {
	ctx := context.Background()
	s, c := newSvc(t)
	if err := s.Record(ctx, LogLine{Key: "auto:a", Sender: "Agent", Title: "Went ahead", Line: "one"}); err != nil {
		t.Fatal(err)
	}
	for range 400 {
		c.add(time.Second)
		if err := s.Record(ctx, LogLine{Key: "auto:a", Sender: "Agent", Title: "Went ahead", Line: strings.Repeat("x", 200)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Record(ctx, LogLine{Key: "auto:a", Sender: "Agent", Title: "Went ahead", Line: "last\nline"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Record(ctx, LogLine{Key: "auto:b", Sender: "Agent", Title: "Went ahead", Line: "other"}); err != nil {
		t.Fatal(err)
	}
	l, _, err := s.List(ctx, FilterAll, "", 50)
	if err != nil || len(l) != 2 {
		t.Fatal(len(l), err)
	}
	for _, it := range l {
		if it.Unread {
			t.Error("it calls for the owner")
		}
	}
	i := slices.IndexFunc(l, func(it InboxItem) bool { return strings.HasSuffix(it.Body, "last line") })
	if i < 0 || utf8.RuneCountInString(l[i].Body) > maxBody {
		t.Fatalf("%+v", l)
	}
	for _, bad := range []LogLine{{Title: "x", Line: "y"}, {Key: "k", Line: "y"}, {Key: "k", Title: "x"}} {
		if err := s.Record(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}

func TestAFormAnswer(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	id, err := s.Ask(ctx, QuestionRequest{Asker: "x", Ref: "1", Sender: "Agent", Title: "Which size?", Fields: []askform.AskField{{Name: "size", Kind: askform.KindSize, Options: askform.OptionsOf("M", "L")}}})
	if err != nil {
		t.Fatal(err)
	}
	it, err := s.Get(ctx, id)
	if err != nil || len(it.Fields) != 1 || it.AllowText {
		t.Fatalf("%+v %v", it, err)
	}
	for _, bad := range []string{"", "M", `{}`, `{"size":"XL"}`, `{"size":"M","more":1}`} {
		if err := s.Answer(ctx, id, it.Nonce, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if err := s.Answer(ctx, id, it.Nonce, ` { "size" : "L" } `); err != nil {
		t.Fatal(err)
	}
	if it, _ = s.Get(ctx, id); it.Answer != `{"size":"L"}` {
		t.Fatal(it.Answer)
	}
}

func TestAPaymentNeverGetsAStandingYes(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	tk, err := s.RequestApproval(ctx, ApprovalRequest{Asker: "x", Ref: "1", Sender: "Skill", Title: "Pay", Payment: &askform.AskPayment{Amount: "3.00", Currency: "EUR", To: "Shop"}})
	if err != nil {
		t.Fatal(err)
	}
	it, err := s.Get(ctx, tk.ID)
	if err != nil || it.Payment == nil || *it.Payment != (askform.AskPayment{Amount: "3.00", Currency: "EUR", To: "Shop"}) {
		t.Fatalf("%+v %v", it, err)
	}
	if err := s.Decide(ctx, tk.ID, it.Nonce, AllowAlways); err == nil && s.Granted(ctx, "") {
		t.Fatal("a payment got a standing yes")
	}
}

func TestVoiceCodesAreTwoDigitsFromOneToNine(t *testing.T) {
	seen := map[string]bool{}
	for i := range 500 {
		c := VoiceCode(strings.Repeat("n", i+1))
		if len(c) != 2 || c[0] < '1' || c[0] > '9' || c[1] < '1' || c[1] > '9' {
			t.Fatalf("%q", c)
		}
		seen[c] = true
	}
	if len(seen) < 60 || VoiceCode("") != "" || VoiceCode("nonce") != "18" {
		t.Fatalf("spread %d", len(seen))
	}
}

func TestAMessageTakesThePlaceOfTheOpenOne(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	post := func(key, title string) string {
		t.Helper()
		id, err := s.Post(ctx, Message{Kind: KindInfo, Source: "system", Sender: "Server apps", SenderKey: key, Title: title, Replaces: true})
		if err != nil || id == "" {
			t.Fatal(id, err)
		}
		return id
	}
	first := post("a", "one")
	for range 50 {
		if id := post("a", "two"); id != first {
			t.Fatal("a second message", id)
		}
	}
	if post("b", "other") == first {
		t.Fatal("another key took its place")
	}
	l, _, err := s.List(ctx, FilterAll, "", 50)
	if err != nil || len(l) != 2 {
		t.Fatal(len(l), err)
	}
	for _, it := range l {
		if it.ID == first && it.Title != "two" {
			t.Fatal(it.Title)
		}
	}
}
