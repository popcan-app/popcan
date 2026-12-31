package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/tasks"
	"github.com/popcan-app/popcan/internal/toolbox"
)

// askingModel is a model that calls ask_owner with what follows "ask:" in a message, and answers everything else with a word.
type askingModel struct {
	mu      sync.Mutex
	texts   []string
	results []string
}

func (m *askingModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Messages []struct {
			Content []struct {
				Type    string          `json:"type"`
				Text    string          `json:"text"`
				Content json.RawMessage `json:"content"`
			} `json:"content"`
		} `json:"messages"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	content, stop := []any{map[string]any{"type": "text", "text": "Fine"}}, "end_turn"
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(in.Messages) > 0 {
		for _, b := range in.Messages[len(in.Messages)-1].Content {
			switch b.Type {
			case "tool_result":
				m.results = append(m.results, string(b.Content))
			case "text":
				m.texts = append(m.texts, b.Text)
				if args, ok := strings.CutPrefix(b.Text, "ask:"); ok {
					content, stop = []any{map[string]any{"type": "tool_use", "id": "toolu_1", "name": "ask_owner", "input": json.RawMessage(args)}}, "tool_use"
				}
			}
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"model": "claude-sonnet-5-5", "stop_reason": stop, "content": content, "usage": map[string]any{"input_tokens": 1, "output_tokens": 1}})
}

func (m *askingModel) said() (texts, results []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string{}, m.texts...), append([]string{}, m.results...)
}

func (e *signInEnv) askingChat() (*askingModel, string) {
	e.t.Helper()
	m := &askingModel{}
	srv := httptest.NewServer(m)
	e.t.Cleanup(srv.Close)
	e.set("agent.enabled", "true")
	e.set("agent.consent", "true")
	if _, err := e.a.Agents.Agent.Connect(e.t.Context(), agent.NewConnection{Name: "Local", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", BaseURL: srv.URL, APIKey: "test-key"}); err != nil {
		e.t.Fatal(err)
	}
	c, err := e.a.Agents.Agent.Create(e.t.Context(), "Shop", agent.SourceChat, "")
	if err != nil {
		e.t.Fatal(err)
	}
	return m, c.ID
}

func (e *signInEnv) say(chat, text string) {
	e.t.Helper()
	if _, err := e.a.Agents.Agent.Send(e.t.Context(), chat, text); err != nil {
		e.t.Fatal(err)
	}
}

func (e *signInEnv) idle(chat string) agent.Chat {
	e.t.Helper()
	c, err := e.a.Agents.Agent.Wait(e.t.Context(), chat, time.Minute)
	if err != nil || c.Status == agent.StatusRunning {
		e.t.Fatalf("%+v %v", c, err)
	}
	return c
}

func (e *signInEnv) card(chat string) inbox.InboxItem {
	e.t.Helper()
	var it inbox.InboxItem
	e.until("the card is up", func() bool {
		l, err := e.a.Surfaces.Inbox.PendingForChat(e.t.Context(), chat)
		if err == nil && len(l) == 1 {
			it = l[0]
		}
		return it.ID != ""
	})
	return it
}

func (e *signInEnv) reply(it inbox.InboxItem, answer string) {
	e.t.Helper()
	if err := e.a.Surfaces.Inbox.Answer(e.t.Context(), it.ID, it.Nonce, answer); err != nil {
		e.t.Fatal(err)
	}
}

// settled waits until nothing follows an answer any more, so that a turn too many would be seen.
func (e *signInEnv) settled() {
	e.t.Helper()
	e.until("nothing follows", func() bool {
		return len(e.a.Surfaces.Asks.Untold(e.t.Context())) == 0
	})
	time.Sleep(200 * time.Millisecond)
}

const askSize = `ask:{"question":"Which size?","options":["M","L"],"waitMs":`

func TestAnAnswerWithinTheCallMakesNoTurn(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	m, chat := e.askingChat()
	e.say(chat, askSize+`60000}`)
	e.reply(e.card(chat), `{"q1":"M"}`)
	e.idle(chat)
	e.settled()
	e.idle(chat)
	if texts, results := m.said(); len(texts) != 1 || len(results) != 1 || !strings.Contains(results[0], "answered") {
		t.Fatalf("%q %q", texts, results)
	}
}

func TestALateAnswerMakesOneTurn(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	m, chat := e.askingChat()
	e.say(chat, askSize+`1}`)
	e.idle(chat)
	it := e.card(chat)
	if left := time.Until(time.Unix(it.ExpiresAt, 0)); left < 23*time.Hour {
		t.Fatalf("the question is open for %v", left)
	}
	if _, results := m.said(); len(results) != 1 || !strings.Contains(results[0], "goes on by itself") {
		t.Fatalf("%q", results)
	}
	e.reply(it, `{"q1":"Something in between"}`)
	if err := e.a.Surfaces.Inbox.Answer(t.Context(), it.ID, it.Nonce, `{"q1":"L"}`); err == nil {
		t.Fatal("a second answer counted")
	}
	e.until("the chat goes on", func() bool { texts, _ := m.said(); return len(texts) == 2 })
	e.settled()
	e.idle(chat)
	if texts, _ := m.said(); len(texts) != 2 || !strings.Contains(texts[1], "Something in between") {
		t.Fatalf("%q", texts)
	}
}

func TestAChatWaitsForAQuestionOnce(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	_, chat := e.askingChat()
	e.say(chat, askSize+`1}`)
	e.idle(chat)
	start := time.Now()
	e.say(chat, askSize+`100000}`)
	e.idle(chat)
	if took := time.Since(start); took > 30*time.Second {
		t.Fatalf("it waited again for %v", took)
	}
	e.card(chat)
}

func (e *signInEnv) noFailure() {
	e.t.Helper()
	if l := e.get(e.owner, "/api/v1/inbox"); strings.Contains(l, "A task failed") || e.a.Notify.Pending() != 0 {
		e.t.Fatal(l)
	}
}

func TestAnOrdinaryChatThatCannotGoOnSaysWhyOnTheCard(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	m, chat := e.askingChat()
	e.say(chat, askSize+`1}`)
	e.idle(chat)
	it := e.card(chat)
	e.set("agent.enabled", "false")
	e.reply(it, `{"q1":"M"}`)
	e.until("the card says why", func() bool {
		got, err := e.a.Surfaces.Inbox.Get(t.Context(), it.ID)
		return err == nil && got.Result != nil && strings.Contains(got.Result.Reason, "turned off")
	})
	if texts, _ := m.said(); len(texts) != 1 {
		t.Fatalf("%q", texts)
	}
	e.noFailure()
}

func TestAnUnansweredQuestionLeavesAnOrdinaryChatQuiet(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	m, chat := e.askingChat()
	e.say(chat, askSize+`1}`)
	e.idle(chat)
	if err := e.a.Surfaces.Inbox.Withdraw(t.Context(), e.card(chat).ID); err != nil {
		t.Fatal(err)
	}
	e.settled()
	if texts, _ := m.said(); len(texts) != 1 {
		t.Fatalf("%q", texts)
	}
	e.noFailure()
}

func TestAStoppedChatDoesNotGoOnAfterAnAnswer(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	m, chat := e.askingChat()
	e.say(chat, askSize+`1}`)
	e.idle(chat)
	it := e.card(chat)
	e.a.Agents.Agent.Stop(t.Context(), chat)
	err := e.a.Surfaces.Inbox.Answer(t.Context(), it.ID, it.Nonce, `{"q1":"M"}`)
	if got, _ := e.a.Surfaces.Inbox.Get(t.Context(), it.ID); !errors.Is(err, inbox.ErrNoEffect) || got.Result == nil || !strings.Contains(got.Result.Reason, "was stopped") {
		t.Fatalf("%v %+v", err, got.Result)
	}
	e.settled()
	if texts, _ := m.said(); len(texts) != 1 {
		t.Fatalf("%q", texts)
	}
}

func TestAnAnswerAtTheEndOfATurnMakesNoTurnTooMany(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	m, chat := e.askingChat()
	for n := range 12 {
		before, had := m.said()
		e.say(chat, askSize+`40}`)
		it := e.card(chat)
		time.Sleep(time.Duration(30+2*n) * time.Millisecond)
		e.reply(it, `{"q1":"M"}`)
		var results []string
		e.until("the call has its result", func() bool { _, results = m.said(); return len(results) > len(had) })
		read, want := strings.Contains(results[len(had)], "answered"), 2
		if read {
			want = 1
		}
		turns := func() int { texts, _ := m.said(); return len(texts) - len(before) }
		e.until("the chat goes on", func() bool { return turns() >= want })
		e.settled()
		e.idle(chat)
		if got := turns(); got != want {
			t.Fatalf("round %d: read in the call %v, %d turns", n, read, got)
		}
	}
}

func TestOneOfTwoAnswersCounts(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	m, chat := e.askingChat()
	e.say(chat, askSize+`1}`)
	e.idle(chat)
	it := e.card(chat)
	var wg sync.WaitGroup
	var won atomic.Int32
	for _, answer := range []string{"M", "L", "Neither", "M"} {
		wg.Go(func() {
			raw, _ := json.Marshal(map[string]string{"q1": answer})
			if e.a.Surfaces.Inbox.Answer(t.Context(), it.ID, it.Nonce, string(raw)) == nil {
				won.Add(1)
			}
		})
	}
	wg.Wait()
	e.until("the chat goes on", func() bool { texts, _ := m.said(); return len(texts) == 2 })
	e.settled()
	e.idle(chat)
	if texts, _ := m.said(); won.Load() != 1 || len(texts) != 2 {
		t.Fatalf("%d answers counted, %q", won.Load(), texts)
	}
}

// answeredInStore is an answer that the server took and went down before its chat went on.
func (e *signInEnv) answeredInStore(chat string) asks.Ask {
	e.t.Helper()
	ctx := e.t.Context()
	a, err := e.a.Surfaces.Asks.Request(ctx, asks.Caller{Key: "agent:builtin", Label: "Agent", Chat: chat}, asks.Request{Kind: asks.KindQuestion, Title: "Which size?"})
	if err != nil {
		e.t.Fatal(err)
	}
	for _, q := range []string{
		`UPDATE owner_asks SET status = 'answered', answer = 'M', closed_at = unixepoch() WHERE id = '` + a.ID + `'`,
		`UPDATE inbox_items SET status = 'answered', answer = 'M' WHERE id = '` + a.Item + `'`,
	} {
		if _, err := e.a.Store.DB.ExecContext(ctx, q); err != nil {
			e.t.Fatal(err)
		}
	}
	return a
}

func TestAnAnswerBeforeARestartMakesOneTurn(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	m, chat := e.askingChat()
	e.answeredInStore(chat)
	if !e.a.Surfaces.Asks.Unread(t.Context(), chat) {
		t.Fatal("the answer is not on its way")
	}
	for range 2 {
		f := e.a.followOwner(t.Context())
		e.until("the chat goes on", func() bool { texts, _ := m.said(); return len(texts) == 1 })
		f.wg.Wait()
	}
	e.settled()
	e.idle(chat)
	if texts, _ := m.said(); len(texts) != 1 || !strings.Contains(texts[0], `"M"`) {
		t.Fatalf("%q", texts)
	}
}

func TestAStopTakesAnAnswerThatWasNotRead(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	m, chat := e.askingChat()
	a := e.answeredInStore(chat)
	e.a.Surfaces.Asks.EndChat(t.Context(), chat, stoppedChat)
	if e.a.Surfaces.Asks.Unread(t.Context(), chat) {
		t.Fatal("the answer is still on its way")
	}
	if it, err := e.a.Surfaces.Inbox.Get(t.Context(), a.Item); err != nil || it.Result == nil || it.Result.Reason != stoppedChat {
		t.Fatalf("%+v %v", it, err)
	}
	e.say(chat, "Something new")
	e.a.followOwner(t.Context()).wg.Wait()
	e.idle(chat)
	if texts, _ := m.said(); len(texts) != 1 {
		t.Fatalf("%q", texts)
	}
}

func TestAChatShowsThatTheOwnerDidNotAnswer(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	m, chat := e.askingChat()
	e.say(chat, askSize+`1}`)
	e.idle(chat)
	it := e.card(chat)
	if err := e.a.Surfaces.Inbox.Decide(t.Context(), it.ID, it.Nonce, inbox.Deny); err != nil {
		t.Fatal(err)
	}
	e.until("the chat goes on", func() bool { texts, _ := m.said(); return len(texts) == 2 })
	e.idle(chat)
	v, err := e.a.Agents.Agent.View(t.Context(), chat)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range v.Items {
		if strings.Contains(i.Text, "does not want to answer") {
			t.Fatalf("%+v", i)
		}
	}
	if texts, _ := m.said(); !strings.Contains(texts[1], "do not ask for it again") {
		t.Fatalf("%q", texts)
	}
}

func TestAChatMayWaitForAnApprovalAgain(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	o := ownerAsk{asks: e.a.Surfaces.Asks}
	ctx := chatref.With(t.Context(), chatref.Ref{Chat: "chat_1"})
	c := toolbox.Caller{Kind: "agent", ID: "builtin"}
	for kind, waits := range map[string]bool{asks.KindConfirm: true, asks.KindQuestion: false} {
		who := asker(ctx, c)
		who.OnlyOwner = true
		a, err := e.a.Surfaces.Asks.Request(ctx, who, asks.Request{Kind: kind, Title: "Go?"})
		if err != nil || a.Status != asks.StatusPending {
			t.Fatal(a, err)
		}
		if _, err := o.Answer(ctx, c, a.ID, time.Millisecond); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		if _, err := o.Answer(ctx, c, a.ID, 300*time.Millisecond); err != nil || time.Since(start) >= 300*time.Millisecond != waits {
			t.Fatalf("%s: %v %v", kind, time.Since(start), err)
		}
	}
}

type longTurn struct {
	fakeChats
	left int
}

func (l *longTurn) Wait(context.Context, string, time.Duration) (agent.Chat, error) {
	if l.left > 0 {
		l.left--
		return agent.Chat{ID: "chat_1", Status: agent.StatusRunning}, nil
	}
	return agent.Chat{ID: "chat_1", Status: agent.StatusIdle}, nil
}

func TestAnAnswerOutlivesALongTurn(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	a, err := e.a.Surfaces.Asks.Request(ctx, asks.Caller{Key: "agent:builtin", Label: "Agent", Chat: "chat_1"}, asks.Request{Kind: asks.KindQuestion, Title: "Which size?"})
	if err != nil {
		t.Fatal(err)
	}
	a.Status, a.Answer = asks.StatusAnswered, "M"
	chats := &longTurn{left: 50}
	f := &ownerFollow{ctx: ctx, asks: e.a.Surfaces.Asks, agent: chats, why: e.a.couldNot, retry: time.Millisecond, failed: func(context.Context, agent.Chat, string) { t.Error("it failed") }}
	f.chat(ctx, f.asked(a))
	f.chat(ctx, f.asked(a))
	if len(chats.sent) != 1 || !strings.Contains(chats.sent[0], "M") {
		t.Fatalf("%q", chats.sent)
	}
}

func TestWhatAChatReadsOfAnAnswer(t *testing.T) {
	t.Parallel()
	fields := []askform.AskField{
		{Name: "q1", Kind: askform.KindChoice, Label: "Which size?", Options: askform.OptionsOf("M", "L"), Own: true},
		{Name: "q2", Kind: askform.KindChoice, Label: "Which colours?", Options: askform.OptionsOf("Black", "Red"), Several: true, Own: true},
		{Name: "q3", Kind: askform.KindNumber, Label: "How many?", Own: true},
	}
	form := []askform.AskField{{Name: "size", Kind: askform.KindSize, Options: askform.OptionsOf("M", "L")}}
	for name, tc := range map[string]struct {
		fields []askform.AskField
		answer string
		want   []string
		words  string
	}{
		"picked and typed":  {fields, `{"q1":"M","q2":["Black","dark\nred"],"q3":1000000}`, []string{`"Which size?": picked "M";`, `"Which colours?": picked "Black"; typed "dark\nred";`, `"How many?": 1000000;`, "your own words"}, "Which size?: M\nWhich colours?: Black, dark red\nHow many?: 1000000"},
		"the whole card":    {fields, `{"_said":"What about Friday?"}`, []string{"It may answer it or be something new", `"What about Friday?"`}, "What about Friday?"},
		"a form of a skill": {form, `{"size":"M"}`, []string{`{"size":"M"}`}, "M"},
		"plain":             {nil, "me@example.com", []string{`"me@example.com"`}, "me@example.com"},
	} {
		w := (&ownerFollow{}).asked(asks.Ask{Kind: asks.KindQuestion, Status: asks.StatusAnswered, Title: "Some questions", Fields: tc.fields, Answer: tc.answer})
		for _, want := range append(tc.want, "Go on from where you stopped") {
			if !strings.Contains(w.text, want) {
				t.Errorf("%s: %q lacks %q", name, w.text, want)
			}
		}
		if w.answer != tc.words || w.question != "Some questions" || !w.follows {
			t.Errorf("%s: %q", name, w.answer)
		}
	}
}

func TestATaskAsksOnceEveryNight(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	m, _ := e.askingChat()
	task, err := e.a.Agents.Tasks.Create(ctx, auth.Principal{Kind: "owner"}, tasks.Input{Name: "Shop", Kind: tasks.KindAgent, Enabled: true, Cron: "0 3 * * *", Prompt: "Buy"})
	if err != nil {
		t.Fatal(err)
	}
	night := func(question string) inbox.InboxItem {
		t.Helper()
		c, err := e.a.Agents.Agent.Create(ctx, "Shop", agent.SourceTask, task.ID)
		if err != nil {
			t.Fatal(err)
		}
		e.say(c.ID, `ask:{"question":"`+question+`","options":["M","L"]}`)
		e.idle(c.ID)
		return e.card(c.ID)
	}
	first, second := night("Which size?"), night("What size do you want?")
	if it, err := e.a.Surfaces.Inbox.Get(ctx, first.ID); err != nil || it.Result == nil || it.Result.State != inbox.ResultAgain {
		t.Fatalf("%+v %v", it, err)
	}
	e.reply(second, `{"q1":"L"}`)
	e.until("the task goes on", func() bool { texts, _ := m.said(); return len(texts) == 3 })
	e.settled()
	e.idle(second.Chat)
	if texts, _ := m.said(); len(texts) != 3 || !strings.Contains(texts[2], `picked "L"`) {
		t.Fatalf("%q", texts)
	}
	e.noFailure()
}
