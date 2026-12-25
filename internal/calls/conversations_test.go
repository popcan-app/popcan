package calls

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/store/db"
)

type sent struct {
	id, peer, text, code, blocked, status string
	at                                    int64
	out                                   bool
}

func (e *env) sms(t *testing.T, line string, msgs ...sent) {
	t.Helper()
	for _, m := range msgs {
		dir, unread := "in", int64(1)
		if m.out {
			dir = "out"
		}
		if m.out || m.blocked != "" {
			unread = 0
		}
		thread, err := e.st.Q.TelThreadUpsert(t.Context(), db.TelThreadUpsertParams{ID: "tt_" + m.id, LineID: line, Peer: m.peer, LastText: m.text, LastDir: dir, LastAt: m.at, Unread: unread})
		if err != nil {
			t.Fatal(err)
		}
		if n, err := e.st.Q.TelMessageInsert(t.Context(), db.TelMessageInsertParams{
			ID: "ts_" + m.id, ThreadID: thread, Direction: dir, Text: m.text, Code: m.code, Source: "poll", At: m.at, CreatedAt: m.at, BlockedReason: m.blocked, Status: m.status, Folded: strings.ToLower(m.text),
		}); err != nil || n != 1 {
			t.Fatal(n, err)
		}
	}
}

func (e *env) called(t *testing.T, id, line, peer, status string, at int64) {
	t.Helper()
	old := e.clock.Swap(at)
	e.svc.logCall(t.Context(), id, line, peer, "in", status, "", "")
	e.clock.Store(old)
}

func rowsOf(l ConversationList) string {
	var out []string
	for _, r := range l.Items {
		out = append(out, fmt.Sprintf("%s:%s:%d", r.Peer, r.Event.ID, r.Unread))
	}
	return strings.Join(out, " ")
}

func (e *env) list(t *testing.T, in ConversationsInput) ConversationList {
	t.Helper()
	l, err := e.svc.Conversations(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func talks(t *testing.T) (*env, string, string) {
	t.Helper()
	e := setupHTTP(t)
	a := e.trunk(t, SipTrunkInput{}).Line
	b := e.trunk(t, SipTrunkInput{Name: "Work", Host: "sip.example.net", Username: "work", Password: "pw", Number: "+1 555 0102"}).Line
	e.sms(t, a,
		sent{id: "1", peer: "+15550142", text: "Dinner at Café Example?", at: 100},
		sent{id: "2", peer: "+15550160", text: "Your code is 482913", code: "482913", at: 130},
		sent{id: "3", peer: "+15550160", text: "Thanks", at: 140, out: true},
		sent{id: "4", peer: "+15550170", text: "You won ПРИЗ", at: 300, blocked: "spam"},
	)
	e.called(t, "tc_missed", a, "+15550142", "missed", 150)
	e.called(t, "tc_vm", a, "", "voicemail", 120)
	e.called(t, "tc_other", b, "+15550142", "completed", 200)
	e.svc.logCall(t.Context(), "tc_refused", a, "+15550171", "in", "blocked", "", "blocked")
	return e, a, b
}

func TestMessagesAndCallsAreOneList(t *testing.T) {
	t.Parallel()
	e, a, _ := talks(t)
	for name, c := range map[string]struct {
		in   ConversationsInput
		want string
	}{
		"all":                {ConversationsInput{}, "+15550170:ts_4:0 +15550142:tc_other:0 +15550142:tc_missed:2 +15550160:ts_3:1 anonymous:tc_vm:1"},
		"a line":             {ConversationsInput{Line: a}, "+15550170:ts_4:0 +15550142:tc_missed:2 +15550160:ts_3:1 anonymous:tc_vm:1"},
		"unread":             {ConversationsInput{Filter: "unread"}, "+15550142:tc_missed:2 +15550160:ts_3:1 anonymous:tc_vm:1"},
		"missed":             {ConversationsInput{Filter: "missed"}, "+15550142:tc_missed:2"},
		"voicemail":          {ConversationsInput{Filter: "voicemail"}, "anonymous:tc_vm:1"},
		"task":               {ConversationsInput{Filter: "task"}, ""},
		"blocked":            {ConversationsInput{Filter: "blocked"}, "+15550171:tc_refused:0 +15550170:ts_4:0"},
		"words":              {ConversationsInput{Query: "café"}, "+15550142:ts_1:2"},
		"words put aside":    {ConversationsInput{Query: "приз"}, "+15550170:ts_4:0"},
		"digits":             {ConversationsInput{Query: "555 0160"}, "+15550160:ts_3:1"},
		"a name":             {ConversationsInput{Query: "mira"}, "+15550142:tc_other:0 +15550142:tc_missed:2"},
		"a search in a line": {ConversationsInput{Query: "mira", Line: a, Filter: "missed"}, "+15550142:tc_missed:2"},
	} {
		if got := rowsOf(e.list(t, c.in)); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		var paged []string
		in := c.in
		in.Limit = 1
		for range 10 {
			l := e.list(t, in)
			if len(l.Items) > 0 {
				paged = append(paged, rowsOf(l))
			}
			if in.Cursor = l.Next; in.Cursor == "" {
				break
			}
		}
		if got := strings.Join(paged, " "); got != c.want {
			t.Errorf("%s page by page: %q, want %q", name, got, c.want)
		}
	}
	for _, bad := range []ConversationsInput{{Filter: "x"}, {Cursor: "1.a"}, {Cursor: strings.Repeat("0", 24) + "tc_' OR 1"}, {Query: "a\x00"}} {
		if _, err := e.svc.Conversations(t.Context(), bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}

func TestACodeIsNotInTheList(t *testing.T) {
	t.Parallel()
	e, a, _ := talks(t)
	if err := e.st.Q.CallLogInsert(t.Context(), db.CallLogInsertParams{ID: "tc_code", LineID: a, Peer: "+15550181", Direction: "in", Status: "completed", At: 90, Wait: "cw_1"}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.Q.TranscriptAsk(t.Context(), db.TranscriptAskParams{CallID: "tc_code", At: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.Q.TranscriptEnd(t.Context(), db.TranscriptEndParams{State: "done", Text: "your code is 771204", Folded: "your code is 771204", CallID: "tc_code"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.Q.CallLogSetMedia(t.Context(), db.CallLogSetMediaParams{Media: "recording", ID: "tc_code"}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"", "?q=code", "?filter=unread", "?q=771204", "?q=482913"} {
		status, body := e.a.Do(http.MethodGet, "/api/v1/conversations"+q, "")
		if status != 200 || strings.Contains(body, "482913") || strings.Contains(body, "771204") {
			t.Errorf("%q: %d %s", q, status, body)
		}
	}
	if l := e.list(t, ConversationsInput{Query: "482913"}); len(l.Items) != 1 || !l.Items[0].Event.SMS.HasCode {
		t.Fatalf("%+v", l)
	}
	d, err := e.svc.Conversation(t.Context(), ConversationInput{ID: "ts_2"})
	if err != nil || d.Events[0].SMS.Code != "482913" {
		t.Fatalf("%+v %v", d, err)
	}
}

func TestAConversationIsReadPageByPage(t *testing.T) {
	t.Parallel()
	e := setup(t)
	line := e.trunk(t, SipTrunkInput{}).Line
	var want []string
	for i := range 9 {
		id := strconv.Itoa(i)
		if i%3 == 1 {
			e.called(t, "tc_"+id, line, "+15550142", "missed", int64(100+i))
			want = append(want, "tc_"+id)
		} else {
			e.sms(t, line, sent{id: id, peer: "+15550142", text: "m" + id, at: int64(100 + i)})
			want = append(want, "ts_"+id)
		}
	}
	read := func(in ConversationInput) (ConversationDetail, []string) {
		t.Helper()
		in.ID = "tt_0"
		d, err := e.svc.Conversation(t.Context(), in)
		if err != nil {
			t.Fatal(err)
		}
		ids := []string{}
		for _, ev := range d.Events {
			ids = append(ids, ev.ID)
		}
		return d, ids
	}
	d, ids := read(ConversationInput{Limit: 4})
	if !slices.Equal(ids, want[5:]) || d.Newer != "" || d.Messages != 6 || d.Calls != 3 || d.Unread != 9 {
		t.Fatalf("%v %+v", ids, d)
	}
	d, ids = read(ConversationInput{Limit: 4, Before: d.Older})
	if !slices.Equal(ids, want[1:5]) {
		t.Fatal(ids)
	}
	if last, ids := read(ConversationInput{Limit: 4, Before: d.Older}); !slices.Equal(ids, want[:1]) || last.Older != "" {
		t.Fatal(ids)
	}
	if last, ids := read(ConversationInput{Limit: 4, After: d.Newer}); !slices.Equal(ids, want[5:]) || last.Newer != "" {
		t.Fatal(ids)
	}
	for at, w := range map[string][]string{"tc_4": want[2:6], "ts_0": want[:4], "ts_8": want[6:]} {
		if _, ids := read(ConversationInput{Limit: 4, At: at}); !slices.Equal(ids, w) {
			t.Errorf("around %s: %v, want %v", at, ids, w)
		}
	}
	e.called(t, "tc_else", line, "+15550199", "missed", 100)
	for _, bad := range []ConversationInput{{ID: "tt_0", At: "tc_else"}, {ID: "tt_0", At: "tt_0"}, {ID: "tc_none"}, {ID: "x"}} {
		if _, err := e.svc.Conversation(t.Context(), bad); !errors.Is(err, ErrNotFound) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if _, err := e.svc.Conversation(t.Context(), ConversationInput{ID: "tt_0", Before: "x"}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

func TestAConversationIsSeen(t *testing.T) {
	t.Parallel()
	e, _, _ := talks(t)
	ctx := t.Context()
	unseen := func() int64 { n, _ := e.st.Q.CallsUnseen(ctx); return n }
	if unseen() != 2 {
		t.Fatal(unseen())
	}
	for _, id := range []string{"tc_missed", "tc_vm"} {
		if err := e.svc.MarkConversation(ctx, id, false); err != nil {
			t.Fatal(err)
		}
	}
	if l := e.list(t, ConversationsInput{Filter: "unread"}); unseen() != 0 || rowsOf(l) != "+15550160:ts_3:1" {
		t.Fatal(unseen(), rowsOf(l))
	}
	if err := e.svc.MarkConversation(ctx, "tc_vm", true); err != nil || unseen() != 1 {
		t.Fatal(err, unseen())
	}
	if err := e.svc.MarkConversation(ctx, "ts_1", true); err != nil || unseen() != 1 {
		t.Fatal(err, unseen())
	}
	if err := e.svc.MarkConversation(ctx, "tc_other", true); !errors.Is(err, ErrInvalid) {
		t.Fatal("a conversation without anything to see was marked", err)
	}
}

func TestDeletingAConversationLeavesItsCallsUnlessAsked(t *testing.T) {
	t.Parallel()
	e, a, _ := talks(t)
	path := e.svc.mediaPath("tc_missed")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		query    string
		status   int
		messages int
		calls    int
	}{{"?what=some", 422, 1, 1}, {"", 204, 0, 1}, {"", 404, 0, 1}} {
		if status, body := e.a.Do(http.MethodDelete, "/api/v1/conversations/tc_missed"+step.query, ""); status != step.status {
			t.Fatalf("%q: %d %s", step.query, status, body)
		}
		if d, err := e.svc.Conversation(t.Context(), ConversationInput{ID: "tc_missed"}); err != nil || d.Messages != step.messages || d.Calls != step.calls {
			t.Fatalf("%q: %+v %v", step.query, d, err)
		}
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	c := e.svc.newCall(a, "+15550142", "in", "ringing")
	e.svc.add(c)
	if status, _ := e.a.Do(http.MethodDelete, "/api/v1/conversations/tc_missed?what=all", ""); status != 409 {
		t.Fatal("deleted under a call", status)
	}
	e.svc.remove(c)
	if status, _ := e.a.Do(http.MethodDelete, "/api/v1/conversations/tc_missed?what=all", ""); status != 204 {
		t.Fatal(status)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("the recording is still there", err)
	}
	if got := rowsOf(e.list(t, ConversationsInput{Query: "mira"})); got != "+15550142:tc_other:0" {
		t.Fatal("another line lost its conversation:", got)
	}
}

func TestConversationsAreTheOwnersAlone(t *testing.T) {
	t.Parallel()
	e, _, _ := talks(t)
	_, tok, err := e.a.Auth.CreateAPIToken(t.Context(), "agent", []string{"numbers.read", "numbers.write"})
	if err != nil {
		t.Fatal(err)
	}
	e.a.Token = tok
	for _, c := range [][3]string{
		{http.MethodGet, "/api/v1/conversations", ""},
		{http.MethodGet, "/api/v1/conversations/tc_missed", ""},
		{http.MethodPatch, "/api/v1/conversations/tc_missed", `{"unread":false}`},
		{http.MethodDelete, "/api/v1/conversations/tc_missed?what=all", ""},
	} {
		if status, _ := e.a.Do(c[0], c[1], c[2]); status != 403 {
			t.Errorf("%s %s: %d", c[0], c[1], status)
		}
	}
}

func FuzzConversationPlace(f *testing.F) {
	f.Add("000000000100000000000000tc_missed")
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		if p, ok := placeOf(s); ok && p != "" && (len(p) <= placeID || strings.ContainsAny(p, " '%\x00")) {
			t.Fatalf("%q", p)
		}
	})
}

func TestExcerptsAreShort(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("ş", 300) + " Needle " + strings.Repeat("я", 300)
	for _, needle := range []string{"", "needle", "none"} {
		got := excerpt(long, needle)
		if n := len([]rune(got)); n > maxPreview+2 || needle == "needle" && !strings.Contains(got, "Needle") {
			t.Errorf("%q: %d %s", needle, n, got)
		}
	}
	_ = excerpt("İİİİ needle", "needle")
}

func TestATaskWithoutAChatIsInTheFilter(t *testing.T) {
	t.Parallel()
	e, tr, w, codes := waiting(t, WaitInput{Mode: "number"}, ForTask{Work: "w_1", Title: "Find a train"})
	e.phone.in <- newOffer(tr.ID, caller("+15550199"), "x")
	<-codes
	waitFor(t, "the call of the task", func() bool {
		l := e.list(t, ConversationsInput{Filter: "task"})
		return len(l.Items) == 1 && l.Items[0].Event.Call.Task != nil && l.Items[0].Event.Call.Task.Title == "Find a train"
	})
	_ = e.svc.StopWait(w.ID)
}

func TestWhatWasPutAsideIsNeverUnread(t *testing.T) {
	t.Parallel()
	e, _, _ := talks(t)
	if err := e.svc.MarkConversation(t.Context(), "ts_4", true); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if n, _ := e.st.Q.TelUnread(t.Context()); n != 2 {
		t.Fatal("unread that no filter shows", n)
	}
}

func TestADeclinedCallWasSeen(t *testing.T) {
	t.Parallel()
	e, a, _ := talks(t)
	for id, c := range map[string]struct {
		status, reason string
		seen           int64
	}{"tc_1": {"missed", "declined", 1}, "tc_2": {"missed", "missed", 0}, "tc_3": {"voicemail", "declined", 0}} {
		e.called(t, id, a, "+15550190", "ringing", 400)
		if err := e.st.Q.CallLogFinish(t.Context(), db.CallLogFinishParams{Status: c.status, Duration: 7, HandledBy: "panel", Reason: c.reason, ID: id}); err != nil {
			t.Fatal(err)
		}
		if r, err := e.st.Q.CallLogGet(t.Context(), id); err != nil || r.Seen != c.seen || r.Status != c.status || r.Duration != 7 || r.HandledBy != "panel" || r.Reason != c.reason {
			t.Errorf("%s: %+v %v", id, r, err)
		}
	}
}

func TestADeletedConversationIsRemembered(t *testing.T) {
	t.Parallel()
	e, a, _ := talks(t)
	ctx := t.Context()
	d, err := e.svc.Conversation(ctx, ConversationInput{ID: "ts_1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.Q.TelMessageInsert(ctx, db.TelMessageInsertParams{ID: "ts_9", ThreadID: d.Thread, Direction: "in", Text: "x", RemoteID: "SM9", Source: "poll", At: e.clock.Load(), CreatedAt: e.clock.Load()}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ id, peer string }{{"tc_all", "+15550142"}, {"tc_one", "+15550199"}} {
		if _, err := e.st.Q.TelCallInsert(ctx, db.TelCallInsertParams{ID: c.id, LineID: a, Peer: c.peer, Direction: "in", Status: "missed", RemoteID: "CA" + c.id, At: e.clock.Load()}); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.svc.DropConversation(ctx, "ts_1", DropAll); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Delete(ctx, "tc_one"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"SM9", "CAtc_all", "CAtc_one"} {
		if n, err := e.st.Q.TelIsGone(ctx, db.TelIsGoneParams{LineID: a, RemoteID: id}); err != nil || n != 1 {
			t.Errorf("%s: %d %v", id, n, err)
		}
	}
}

func TestAMissedCallIsSeenInTheHistory(t *testing.T) {
	t.Parallel()
	e, _, _ := talks(t)
	if status, body := e.a.Do(http.MethodPost, "/api/v1/calls/tc_missed/heard", ""); status != 204 {
		t.Fatal(status, body)
	}
	if r, err := e.st.Q.CallLogGet(t.Context(), "tc_missed"); err != nil || r.Seen != 1 || r.Heard != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	if n, _ := e.st.Q.TelUnread(t.Context()); n != 2 {
		t.Fatal("its messages were marked read", n)
	}
}
