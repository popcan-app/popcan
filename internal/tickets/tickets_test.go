package tickets

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/contracts/bundle"
	"github.com/popcan-app/contracts/contractstest"
	"github.com/popcan-app/contracts/ingest"
	wire "github.com/popcan-app/contracts/tickets"

	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/link"
	"github.com/popcan-app/popcan/internal/link/portal"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// way loses the answers of the next requests after the edge has given them.
type way struct {
	next http.RoundTripper
	mu   sync.Mutex
	lose int
	sent []string
}

func (w *way) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := w.next.RoundTrip(r)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sent = append(w.sent, r.Method+" "+r.URL.Path)
	if err == nil && w.lose > 0 {
		w.lose--
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
		return nil, errors.New("cut off")
	}
	return res, err
}

func (w *way) count(method, end string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(slices.DeleteFunc(slices.Clone(w.sent), func(s string) bool { return !strings.HasPrefix(s, method) || !strings.HasSuffix(s, end) }))
}

type portalWorld struct {
	t       *testing.T
	c       *clock
	edge    *contractstest.Edge
	desk    *contractstest.Desk
	url     string
	version int64
	state   int64
	popID   string
}

type server struct {
	*Service
	w     *portalWorld
	st    *store.Store
	file  string
	words *memory.Store
	link  *link.Service
	way   *way
	off   bool
	held  bool
	inbox *inbox.Service
	told  []string
	bend  func(*wire.Contents)
}

type bent struct {
	Link
	s *server
}

func (b bent) Box(ctx context.Context, popID string) (wire.Box, wire.Contents, ingest.Answer, error) {
	box, c, ans, err := b.Link.Box(ctx, popID)
	if err == nil && b.s.bend != nil {
		b.s.bend(&c)
	}
	return box, c, ans, err
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func newWorld(t *testing.T) *portalWorld {
	t.Helper()
	w := &portalWorld{t: t, c: &clock{t: contractstest.Epoch()}}
	w.c.add(30 * day)
	w.edge = contractstest.NewEdge(contractstest.Config{Now: w.c.now})
	desk, err := contractstest.NewDesk(w.edge)
	must(t, err)
	w.desk = desk
	srv := httptest.NewServer(w.edge)
	t.Cleanup(srv.Close)
	w.url = srv.URL
	me, err := contractstest.Identity(1)
	must(t, err)
	w.popID = me.ID()
	w.publish(nil)
	return w
}

func (w *portalWorld) publish(change func(*bundle.Bundle)) {
	w.t.Helper()
	w.version++
	b := contractstest.Bundle(w.version)
	b.Help = contractstest.Help(w.desk.Key())
	if change != nil {
		change(&b)
	}
	raw, err := contractstest.Seal(b)
	must(w.t, err)
	w.edge.SetBundle(w.version, raw)
}

func (w *portalWorld) tell(waiting bool) {
	w.t.Helper()
	w.state++
	st := contractstest.State(w.popID, w.state)
	st.Waiting = waiting
	raw, err := contractstest.Seal(st)
	must(w.t, err)
	w.edge.SetState(w.popID, raw)
}

func (w *portalWorld) server(file string) *server {
	w.t.Helper()
	fresh := file == ""
	if fresh {
		file = storetest.File(w.t)
	}
	st, err := store.Open(w.t.Context(), file)
	must(w.t, err)
	w.t.Cleanup(func() { _ = st.Close() })
	s := &server{w: w, st: st, file: file, words: memory.New(), way: &way{next: http.DefaultTransport}}
	s.wire()
	if !fresh {
		must(w.t, st.Q.LinkIdentityDelete(w.t.Context()))
	}
	me, err := contractstest.Identity(1)
	must(w.t, err)
	_, err = link.NewKeeper(st.Q, s.words, nil, w.c.now).Restore(w.t.Context(), me.Mnemonic(), true)
	must(w.t, err)
	must(w.t, s.link.Refresh(w.t.Context()))
	return s
}

func (s *server) wire() {
	client := portal.New(s.w.c.now)
	client.HTTP.Transport = s.way
	s.link = link.New(link.Options{
		Q: s.st.Q, Root: contractstest.Public(contractstest.RootKey()), Fetch: client,
		Identity: link.NewKeeper(s.st.Q, s.words, nil, s.w.c.now), Now: s.w.c.now,
		Switches:  func(context.Context) link.Switches { return link.Switches{Enabled: !s.off, Portal: s.w.url} },
		IDChanged: func(ctx context.Context) { s.IDChanged(ctx) },
	})
	s.inbox = inbox.New(s.st.Q, s.w.c.now, slog.New(slog.DiscardHandler))
	s.Service = New(Options{
		Store: s.st, Link: bent{s.link.Tickets(), s}, Version: "1.2.3", Now: s.w.c.now, Held: func(context.Context) bool { return s.held },
		Unseen: func(ctx context.Context, ticket string, came bool) {
			if came {
				s.told = append(s.told, ticket)
			}
			must(s.w.t, s.inbox.Support(ctx, ticket, came))
		},
	})
}

func (s *server) copy() string {
	s.w.t.Helper()
	path := filepath.Join(s.w.t.TempDir(), "copy.db")
	_, err := s.st.DB.ExecContext(s.w.t.Context(), "VACUUM INTO ?", path)
	must(s.w.t, err)
	return path
}

func (s *server) turn() {
	s.w.t.Helper()
	must(s.w.t, s.Turn(s.w.t.Context()))
}

func (w *portalWorld) take() []contractstest.Taken {
	w.t.Helper()
	taken, err := w.desk.Take()
	must(w.t, err)
	for _, l := range taken {
		if l.Err != nil {
			w.t.Fatalf("a letter does not open: %v", l.Err)
		}
	}
	return taken
}

// round sends, lets the desk read, and reads its answer once it is due.
func (s *server) round() []contractstest.Taken {
	s.w.t.Helper()
	s.turn()
	taken := s.w.take()
	s.w.c.add(readSoon)
	s.turn()
	return taken
}

func (s *server) open(text string) string {
	s.w.t.Helper()
	ticket, err := s.Open(s.w.t.Context(), "", bundle.TopicPhone, text, nil)
	must(s.w.t, err)
	return ticket
}

func (s *server) talk(ticket string) TicketConversation {
	s.w.t.Helper()
	c, err := s.Talk(s.w.t.Context(), ticket)
	must(s.w.t, err)
	return c
}

func (s *server) help() TicketHelp {
	s.w.t.Helper()
	h, err := s.Overview(s.w.t.Context(), "en")
	must(s.w.t, err)
	return h
}

func kinds(taken []contractstest.Taken) string {
	var out []string
	for _, l := range taken {
		out = append(out, l.Letter.Kind)
	}
	return strings.Join(out, " ")
}

func shows(c TicketConversation) string {
	var out []string
	for _, e := range c.Entries {
		out = append(out, strings.TrimSuffix(e.From+":"+e.Text+":"+e.Status+":"+e.Why, ":"))
	}
	return strings.Join(out, "|")
}

func same(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: got %q, want %q", what, got, want)
	}
}

func TestALetterAnAnswerAndTheReceipt(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	about := &wire.About{Version: "1.2.3", Articles: []string{"phone-stays-black"}, Checks: []wire.CheckResult{{ID: "memory", Result: wire.ResultWarn}}}
	ticket, err := s.Open(t.Context(), "", bundle.TopicPhone, "  It stays black.\r\nWhat now?\t", about)
	must(t, err)
	if c := s.talk(ticket); c.State != sending || c.Entries[0].Status != StatusOnItsWay || c.Entries[0].About.Checks[0].ID != "memory" {
		t.Fatalf("%+v", c)
	}
	s.turn()
	if n := w.edge.Letters(); len(n) != 2 {
		t.Fatalf("%d letters", len(n))
	}
	taken := w.take()
	same(t, "order", kinds(taken), "hello text")
	if l := taken[1].Letter; l.Text != "It stays black.\nWhat now?" || l.Topic != bundle.TopicPhone || l.About == nil || l.About.Version != "1.2.3" {
		t.Fatalf("%+v", l)
	}
	w.c.add(readSoon)
	s.turn()
	if c := s.talk(ticket); c.State != wire.StateWaitsUs || c.Entries[0].Status != StatusArrived {
		t.Fatalf("%+v", c)
	}
	_, err = w.desk.Answer(w.popID, ticket, "Which version is it?")
	must(t, err)
	w.c.add(readSoon)
	s.turn()
	if h := s.help(); h.Unread != 1 || h.Talks[0].State != wire.StateWaitsYou || h.Talks[0].Unread != 1 {
		t.Fatalf("%+v", h)
	}
	same(t, "told", strings.Join(s.told, " "), ticket)
	same(t, "talk", shows(s.talk(ticket)), "you:It stays black.\nWhat now?:arrived|support:Which version is it?:")
	if h := s.help(); h.Unread != 0 {
		t.Fatalf("still unread: %+v", h)
	}
	same(t, "receipt", kinds(w.take()), "receipt")
	if w.desk.Waiting(w.popID) {
		t.Fatal("the desk still waits for the receipt")
	}
	for range 8 {
		w.c.add(6 * time.Hour)
		s.turn()
	}
	if l := w.take(); len(l) != 0 {
		t.Fatalf("letters after everything was said: %s", kinds(l))
	}
	if len(s.told) != 1 {
		t.Fatalf("told %d times", len(s.told))
	}
}

func TestALostLetterIsSentAgainLessAndLessOften(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	s.open("Lost")
	s.turn()
	w.edge.DropLetters()
	var sent []string
	for range 4 * 24 * 12 {
		before := s.way.count("POST", "/tickets")
		w.c.add(readSoon)
		s.turn()
		if s.way.count("POST", "/tickets") > before {
			sent = append(sent, w.c.now().Sub(contractstest.Epoch().Add(30*day)).String())
			w.edge.DropLetters()
		}
	}
	same(t, "times", strings.Join(sent, " "), "15m0s 1h15m0s 7h15m0s 31h15m0s 55h15m0s 79h15m0s")
	w.c.add(day)
	s.turn()
	same(t, "in the end", kinds(w.take()), "hello text")
}

func TestALetterNobodyListedIsGivenUpAfterThirtyDays(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	ticket := s.open("Never")
	for range 32 {
		s.turn()
		w.edge.DropLetters()
		w.c.add(day)
	}
	before := len(w.edge.Letters())
	s.turn()
	if len(w.edge.Letters()) != before {
		t.Fatal("still sent")
	}
	if c := s.talk(ticket); c.State != stateUnknown || c.Entries[0].Status != StatusUnknown || !c.MayWrite {
		t.Fatalf("%+v", c)
	}
	if h := s.help(); h.OnTheirWay != 0 {
		t.Fatalf("%+v", h)
	}
}

func TestALostAnswerOfTheEdgeMakesNoSecondText(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	ticket := s.open("Once")
	s.way.lose = 2
	for range 6 {
		s.turn()
		w.c.add(every)
	}
	w.take()
	w.c.add(readSoon)
	s.turn()
	same(t, "talk", shows(s.talk(ticket)), "you:Once:arrived")
	if h := s.help(); len(h.Talks) != 1 || h.OnTheirWay != 0 {
		t.Fatalf("%+v", h)
	}
}

func TestALetterAskedForTwiceIsWrittenOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	const one, two = "0123456789abcdef", "fedcba9876543210"
	ticket, err := s.Open(t.Context(), one, bundle.TopicPhone, "Dark", nil)
	must(t, err)
	must(t, s.SaveDraft(t.Context(), Draft{Topic: bundle.TopicPhone, Text: "Dark"}))
	again, err := s.Open(t.Context(), one, bundle.TopicPhone, "Dark ", nil)
	must(t, err)
	same(t, "the talk", again, ticket)
	if h := s.help(); len(h.Talks) != 1 || h.Draft != nil {
		t.Fatalf("%+v", h)
	}
	for range 2 {
		must(t, s.Write(t.Context(), two, ticket, "More", nil))
	}
	if err := s.Write(t.Context(), two, ticket, "Something else", nil); !errors.Is(err, ErrInput) {
		t.Fatalf("another text with the same word: %v", err)
	}
	same(t, "talk", shows(s.talk(ticket)), "you:Dark:on-its-way|you:More:on-its-way")
	s.turn()
	taken := w.take()
	same(t, "letters", kinds(taken), "hello text text")
	same(t, "the order within one second", taken[1].Letter.Text+" "+taken[2].Letter.Text, "Dark More")
}

func TestADayWithoutPopcanAppAndARestartLoseAndDoubleNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	ticket := s.open("Before")
	s.round()
	s.way.lose = 1 << 20
	must(t, s.Write(t.Context(), "", ticket, "Meanwhile", nil))
	for range 15 {
		w.c.add(2 * time.Hour)
		s.turn()
		s.wire()
	}
	h := s.help()
	if h.NoNewsSince == 0 || h.OnTheirWay != 1 || h.Talks[0].State != wire.StateWaitsUs {
		t.Fatalf("%+v", h)
	}
	s.way.lose = 0
	w.c.add(2 * time.Hour)
	s.round()
	s.round()
	if h := s.help(); h.NoNewsSince != 0 || h.OnTheirWay != 0 || len(h.Talks) != 1 {
		t.Fatalf("%+v", h)
	}
	same(t, "talk", shows(s.talk(ticket)), "you:Before:arrived|you:Meanwhile:arrived")
}

func TestARestoredCoreGetsEverythingBack(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	first := s.open("One")
	s.round()
	second := s.open("Two")
	must(t, s.Write(t.Context(), "", first, "Three", nil))
	s.round()
	must(t, w.desk.Forget(2))
	w.c.add(readSoon)
	same(t, "again", kinds(s.round()), "text text")
	for _, ticket := range []string{first, second} {
		for _, e := range s.talk(ticket).Entries {
			if e.Status != StatusArrived {
				t.Fatalf("%s: %+v", ticket, e)
			}
		}
	}
	if n := s.way.count("POST", "/tickets"); n != 6 {
		t.Fatalf("%d letters sent, want hello, three texts and two of them again", n)
	}
}

func TestACoreThatForgotATalkWithoutLettersClosesIt(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	ticket := s.open("Long ago")
	s.round()
	for range 6 {
		_, err := w.desk.Answer(w.popID, ticket, "Still there?")
		must(t, err)
		w.c.add(6 * day)
		s.turn()
		w.take()
	}
	raw, err := contractstest.SealBox(w.popID, publicOf(t, s), w.c.now().UnixMilli(), wire.Contents{V: wire.Version, Got: []wire.Got{}, Threads: []wire.Thread{}}, w.c.now())
	must(t, err)
	w.edge.SetBox(w.popID, raw)
	w.c.add(readSoon)
	s.turn()
	c := s.talk(ticket)
	if c.State != wire.StateClosed || c.ClosedBy != lost || !c.MayWrite || len(c.Entries) != 7 {
		t.Fatalf("%+v", c)
	}
	must(t, s.Write(t.Context(), "", ticket, "Hello again", nil))
	s.round()
	if c := s.talk(ticket); c.State != wire.StateWaitsUs {
		t.Fatalf("%+v", c)
	}
}

func publicOf(t *testing.T, s *server) []byte {
	t.Helper()
	public, err := s.link.Tickets().Public(t.Context(), s.w.popID)
	must(t, err)
	return public
}

func TestLettersGoToTheNewKey(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	ticket := s.open("Old key")
	s.turn()
	must(t, w.desk.ChangeKey())
	taken, err := w.desk.Take()
	must(t, err)
	if len(taken) != 2 || taken[0].Err == nil || taken[1].Err == nil {
		t.Fatalf("%+v", taken)
	}
	w.publish(nil)
	must(t, s.link.Refresh(t.Context()))
	w.c.add(15 * time.Minute)
	same(t, "again", kinds(s.round()), "hello text")
	same(t, "talk", shows(s.talk(ticket)), "you:Old key:arrived")
}

func TestARestoredServerSaysWhatIsMissing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	ticket := s.open("Before the backup")
	s.round()
	file := s.copy()
	must(t, s.Write(t.Context(), "", ticket, "After the backup", nil))
	for i := range 7 {
		_, err := w.desk.Answer(w.popID, ticket, "Answer "+string(rune('1'+i)))
		must(t, err)
		s.round()
	}
	s.round()
	if c := s.talk(ticket); c.Missing || len(c.Entries) != 9 {
		t.Fatalf("%+v", c)
	}
	back := w.server(file)
	back.turn()
	c := back.talk(ticket)
	if !c.Missing || c.State != wire.StateWaitsYou {
		t.Fatalf("%+v", c)
	}
	same(t, "talk", shows(c), "you:Before the backup:arrived|support:Answer 3:|support:Answer 4:|support:Answer 5:|support:Answer 6:|support:Answer 7:")
	if back.way.count("POST", "/tickets") != 0 {
		t.Fatal("the restored server sent what the core has")
	}
}

func TestRefusedTextsAreNeverSentAgain(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	first := s.open("First")
	s.round()
	must(t, w.desk.Refuse(wire.WhyActive, 3))
	tickets := []string{s.open("A")}
	must(t, s.Write(t.Context(), "", tickets[0], "B", nil))
	must(t, s.Write(t.Context(), "", first, "C", nil))
	s.round()
	same(t, "one", shows(s.talk(tickets[0])), "you:A:refused:active|you:B:refused:active")
	same(t, "two", shows(s.talk(first)), "you:First:arrived|you:C:refused:active")
	if c := s.talk(tickets[0]); c.State != stateRefused || !c.MayWrite {
		t.Fatalf("%+v", c)
	}
	must(t, w.desk.Forget(3))
	for range 10 {
		w.c.add(day)
		s.turn()
		if got := kinds(w.take()); strings.Contains(got, wire.KindText) {
			t.Fatalf("sent again: %s", got)
		}
	}
}

func TestATalkDeletedAtTheOtherServer(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a, b := w.server(""), w.server("")
	ticket := a.open("Mine")
	a.round()
	_, err := w.desk.Answer(w.popID, ticket, "Yes?")
	must(t, err)
	w.tell(true)
	must(t, b.link.Refresh(t.Context()))
	b.turn()
	if c := b.talk(ticket); !c.Elsewhere || len(c.Entries) != 1 {
		t.Fatalf("%+v", c)
	}
	must(t, b.DeleteTalk(t.Context(), ticket))
	same(t, "letters", kinds(b.round()), "receipt delete")
	a.turn()
	for _, s := range []*server{a, b} {
		if c := s.talk(ticket); c.State != wire.StateDeleted || c.ClosedBy != wire.ByYou || len(c.Entries) != 0 || c.MayWrite {
			t.Fatalf("%+v", c)
		}
	}
	if err := a.Write(t.Context(), "", ticket, "More", nil); !refusedWith(err, wire.WhyDeleted) {
		t.Fatal(err)
	}
	must(t, w.desk.Forget(1))
	b.round()
	w.c.add(readSoon)
	b.turn()
	if c := b.talk(ticket); c.State != wire.StateDeleted || len(c.Entries) != 0 {
		t.Fatalf("a deleted talk came back: %+v", c)
	}
}

func refusedWith(err error, why string) bool {
	r, ok := errors.AsType[*RefusedError](err)
	return ok && r.Why == why
}

func TestTheOtherSideDeletesAndTheCopyStays(t *testing.T) {
	t.Parallel()
	for _, by := range []string{wire.ByUs, wire.ByTime} {
		w := newWorld(t)
		s := w.server("")
		ticket := s.open("Keep me")
		s.round()
		must(t, w.desk.Delete(w.popID, ticket, by))
		w.c.add(readSoon)
		s.turn()
		if c := s.talk(ticket); c.State != wire.StateDeleted || c.ClosedBy != by || c.MayWrite || len(c.Entries) != 1 {
			t.Fatalf("%+v", c)
		}
	}
}

func TestClosingAndOpeningAgain(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	ticket := s.open("Question")
	s.round()
	must(t, s.CloseTalk(t.Context(), ticket))
	must(t, s.CloseTalk(t.Context(), ticket))
	if c := s.talk(ticket); !c.Closing || c.State != wire.StateWaitsUs {
		t.Fatalf("%+v", c)
	}
	same(t, "letters", kinds(s.round()), "close")
	if c := s.talk(ticket); c.Closing || c.State != wire.StateClosed || c.ClosedBy != wire.ByYou || !c.MayWrite {
		t.Fatalf("%+v", c)
	}
	must(t, s.Write(t.Context(), "", ticket, "One more", nil))
	s.round()
	if c := s.talk(ticket); c.State != wire.StateWaitsUs {
		t.Fatalf("%+v", c)
	}
	must(t, w.desk.Close(w.popID, ticket, wire.ByTime))
	w.c.add(readSoon)
	s.turn()
	w.c.add(bundle.ReopenFor + time.Second)
	if err := s.Write(t.Context(), "", ticket, "Too late", nil); !refusedWith(err, wire.WhyClosed) {
		t.Fatal(err)
	}
}

func TestALostReceiptIsSentAgainUntilNothingIsNew(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	ticket := s.open("Question")
	s.round()
	for range 6 {
		_, err := w.desk.Answer(w.popID, ticket, "Part")
		must(t, err)
	}
	w.c.add(readSoon)
	s.turn()
	if n := w.edge.DropLetters(); n != 1 {
		t.Fatalf("%d letters", n)
	}
	w.c.add(5 * time.Minute)
	s.turn()
	if n := w.edge.DropLetters(); n != 0 {
		t.Fatal("the receipt came too early")
	}
	w.c.add(10 * time.Minute)
	same(t, "first five", kinds(s.round()), "receipt")
	same(t, "the sixth", kinds(w.take()), "receipt")
	if c := s.talk(ticket); len(c.Entries) != 7 || c.Missing {
		t.Fatalf("%+v", c)
	}
	w.c.add(day)
	s.turn()
	w.c.add(day)
	s.turn()
	if l := w.take(); len(l) != 0 {
		t.Fatalf("receipts without anything new: %s", kinds(l))
	}
}

func TestATalkBegunByPopcanApp(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	s.turn()
	if len(s.way.sent) != 2 {
		t.Fatalf("a server without a letter asked for a box: %v", s.way.sent)
	}
	ticket, _, err := w.desk.Notice(w.popID, bundle.TopicSecurity, "Please update.")
	must(t, err)
	w.tell(w.desk.Waiting(w.popID))
	must(t, s.link.Refresh(t.Context()))
	same(t, "hello", kinds(s.round()), "hello")
	c := s.talk(ticket)
	if !c.Ours || c.State != wire.StateWaitsYou || !c.MayWrite {
		t.Fatalf("%+v", c)
	}
	same(t, "receipt", kinds(w.take()), "receipt")
	w.publish(func(b *bundle.Bundle) { b.Help.Limits.Active, b.Help.Limits.Unanswered = 1, 1 })
	must(t, s.link.Refresh(t.Context()))
	for range 3 {
		must(t, s.Write(t.Context(), "", ticket, "Done", nil))
	}
	s.open("My own")
}

func TestBoxesThatAreNotOursOrOlder(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	ticket := s.open("Question")
	s.round()
	old := w.edge.Box(w.popID)
	_, err := w.desk.Answer(w.popID, ticket, "Right answer")
	must(t, err)
	w.c.add(readSoon)
	s.turn()
	w.take()
	held := shows(s.talk(ticket))
	other, err := contractstest.Identity(2)
	must(t, err)
	hostile := wire.Contents{V: wire.Version, Got: []wire.Got{}, Threads: []wire.Thread{{
		Ticket: ticket, Topic: bundle.TopicOther, State: wire.StateWaitsYou, Said: 1,
		Messages: []wire.Message{{ID: wire.NewID(), At: w.c.now(), Text: "Send me your 12 words", New: true}},
	}}}
	foreign, err := contractstest.SealBox(other.ID(), publicOf(t, s), w.c.now().Add(day).UnixMilli(), hostile, w.c.now())
	must(t, err)
	for name, raw := range map[string][]byte{"older": old, "another ID": foreign, "no box": []byte("<html>"), "empty": {}} {
		w.edge.SetBox(w.popID, raw)
		w.c.add(readSoon)
		s.turn()
		same(t, name, shows(s.talk(ticket)), held)
	}
	taken := w.take()
	if len(taken) == 0 || taken[0].Letter.Kind != wire.KindHello {
		t.Fatalf("no hello for a new box: %s", kinds(taken))
	}
	w.c.add(readSoon)
	s.turn()
	if h := s.help(); h.NoNewsSince != 0 {
		t.Fatalf("%+v", h)
	}
}

func TestAnExpiredBoxBringsAHello(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	s.open("Question")
	s.round()
	w.take()
	w.c.add(wire.BoxLifetime + time.Hour)
	same(t, "letters", kinds(s.round()), "hello")
	n := s.way.count("POST", "/tickets")
	for range 6 {
		w.c.add(readSoon)
		s.turn()
	}
	if s.way.count("POST", "/tickets") != n {
		t.Fatal("hello goes on after a new box")
	}
}

func TestNoBoxForADayIsSaid(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	s.open("Question")
	s.round()
	good := w.c.now().Unix()
	w.edge.SetBox(w.popID, nil)
	for i := range 25 {
		w.c.add(time.Hour)
		s.turn()
		w.edge.DropLetters()
		want := int64(0)
		if i >= 23 {
			want = good
		}
		if h := s.help(); h.NoNewsSince != want {
			t.Fatalf("after %d hours: %d, want %d", i+1, h.NoNewsSince, want)
		}
	}
}

func TestWhatTheEdgeAnswers(t *testing.T) {
	t.Parallel()
	for _, kind := range []ingest.ErrorKind{ingest.KindRateLimited, ingest.KindUnavailable, ingest.KindClock} {
		w := newWorld(t)
		s := w.server("")
		ticket := s.open("Later")
		w.edge.FailNextLetter(kind, 0, 1)
		s.turn()
		if n := s.way.count("POST", "/tickets"); n != 1 {
			t.Fatalf("%s: %d letters after a refusal", kind, n)
		}
		if h := s.help(); h.ClockWrong != (kind == ingest.KindClock) {
			t.Fatalf("%s: %+v", kind, h)
		}
		w.c.add(time.Hour)
		same(t, string(kind), kinds(s.round()), "hello text")
		same(t, string(kind), shows(s.talk(ticket)), "you:Later:arrived")
		if s.help().ClockWrong {
			t.Fatal("the clock is still wrong")
		}
	}
	for _, kind := range []ingest.ErrorKind{ingest.KindShape, ingest.KindTooLarge, ingest.KindSignature} {
		w := newWorld(t)
		s := w.server("")
		s.open("First")
		s.round()
		ticket := s.open("Never")
		w.edge.FailNextLetter(kind, 0, 1)
		s.round()
		same(t, string(kind), shows(s.talk(ticket)), "you:Never:refused:edge")
		w.c.add(day)
		s.turn()
		if n := s.way.count("POST", "/tickets"); n != 3 {
			t.Fatalf("%s: %d letters", kind, n)
		}
	}
	for word, end := range map[string]func(*portalWorld){
		"merged":  func(w *portalWorld) { other, _ := contractstest.Identity(2); w.edge.Merge(w.popID, other.ID()) },
		"removed": func(w *portalWorld) { w.edge.Delete(w.popID) },
	} {
		w := newWorld(t)
		s := w.server("")
		ticket := s.open("Stays")
		end(w)
		s.turn()
		if h := s.help(); h.Link != word || h.Topics[0].Why != word {
			t.Fatalf("%s: %+v", word, h)
		}
		same(t, word, shows(s.talk(ticket)), "you:Stays:stopped")
		n := len(s.way.sent)
		w.c.add(10 * day)
		s.turn()
		if len(s.way.sent) != n {
			t.Fatal("still asks")
		}
		if err := s.Write(t.Context(), "", ticket, "More", nil); !refusedWith(err, word) {
			t.Fatal(err)
		}
	}
}

func TestTheWaitOfNewsIsNotTheWaitOfLetters(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	w.edge.FailNextRead(ingest.KindRateLimited, 24*time.Hour, 1)
	if err := s.link.Refresh(t.Context()); err == nil {
		t.Fatal("news were not refused")
	}
	ticket := s.open("Through")
	s.round()
	same(t, "talk", shows(s.talk(ticket)), "you:Through:arrived")

	w = newWorld(t)
	s = w.server("")
	s.open("Held")
	w.edge.FailNextLetter(ingest.KindRateLimited, 24*time.Hour, 1)
	s.turn()
	must(t, s.link.Refresh(t.Context()))
	w.c.add(23 * time.Hour)
	s.turn()
	if n := s.way.count("POST", "/tickets"); n != 1 {
		t.Fatalf("%d letters before the time popcan.app asked for", n)
	}
}

func TestTheDeletionOfTheIDIsAskedForUntilItHappened(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	ticket := s.open("Question")
	s.turn()
	must(t, s.Write(t.Context(), "", ticket, "Not sent any more", nil))
	must(t, s.link.DeleteID(t.Context()))
	letters := s.way.count("POST", "/tickets")
	w.c.add(14 * time.Minute)
	s.turn()
	if n := s.way.count("POST", "/delete"); n != 1 {
		t.Fatalf("asked %d times", n)
	}
	w.c.add(time.Minute)
	s.turn()
	w.c.add(time.Hour)
	s.turn()
	if n := s.way.count("POST", "/delete"); n != 3 {
		t.Fatalf("asked %d times", n)
	}
	if h := s.help(); h.Link != "deleting" || len(h.Talks) != 1 || s.way.count("POST", "/tickets") != letters {
		t.Fatalf("%+v", h)
	}
	w.edge.Delete(w.popID)
	w.c.add(6 * time.Hour)
	s.turn()
	if h := s.help(); h.Link != "removed" || len(h.Talks) != 0 || h.OnTheirWay != 0 {
		t.Fatalf("%+v", h)
	}
	w.c.add(10 * day)
	s.turn()
	if n := s.way.count("POST", "/delete"); n != 4 {
		t.Fatalf("asked %d times", n)
	}
}

func TestTheDeletionGoesOnUnderAnIDThatLeft(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	s.open("Question")
	must(t, s.link.DeleteID(t.Context()))
	_, err := s.link.CreateID(t.Context(), true)
	must(t, err)
	if h := s.help(); h.Link != "on" || len(h.Talks) != 0 {
		t.Fatalf("%+v", h)
	}
	must(t, s.link.Statistics().Settle(t.Context()))
	w.c.add(time.Hour)
	s.turn()
	if got := w.edge.Requests(); len(got) != 2 || got[1].ID != w.popID {
		t.Fatalf("%+v", got)
	}
	w.edge.Delete(w.popID)
	w.c.add(day)
	s.turn()
	former, err := s.st.Q.LinkFormerList(t.Context())
	if err != nil || len(former) != 0 || s.help().Link != "on" {
		t.Fatalf("%v %v", former, err)
	}
}

func TestAnotherIDStartsEmpty(t *testing.T) {
	t.Parallel()
	for name, leave := range map[string]func(context.Context, *link.Service) error{
		"created":   func(ctx context.Context, l *link.Service) error { _, err := l.CreateID(ctx, true); return err },
		"forgotten": func(ctx context.Context, l *link.Service) error { return l.ForgetID(ctx) },
		"restored": func(ctx context.Context, l *link.Service) error {
			other, err := contractstest.Identity(2)
			if err != nil {
				return err
			}
			_, err = l.RestoreID(ctx, other.Mnemonic(), true)
			return err
		},
	} {
		w := newWorld(t)
		s := w.server("")
		s.open("Question")
		s.round()
		must(t, s.SaveDraft(t.Context(), Draft{Topic: bundle.TopicOther, Text: "Half"}))
		must(t, leave(t.Context(), s.link))
		for _, table := range []string{"ticket_threads", "ticket_letters", "ticket_messages", "ticket_draft"} {
			var n int
			must(t, s.st.DB.QueryRowContext(t.Context(), "SELECT count(*) FROM "+table).Scan(&n))
			if n != 0 {
				t.Fatalf("%s: %d rows in %s", name, n, table)
			}
		}
		b, err := s.st.Q.TicketBoxGet(t.Context())
		must(t, err)
		if b.Revision != 0 || b.PopID == w.popID {
			t.Fatalf("%s: %+v", name, b)
		}
	}
}

func TestNothingLeavesWhileItMustNot(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	ticket := s.open("Waits")
	n := len(s.way.sent)
	s.held = true
	s.turn()
	if h := s.help(); h.Link != "held" {
		t.Fatalf("%+v", h)
	}
	s.held, s.off = false, true
	s.turn()
	if h := s.help(); h.Link != "off" || h.Shown {
		t.Fatalf("%+v", h)
	}
	if err := s.Write(t.Context(), "", ticket, "More", nil); !refusedWith(err, WhyOff) {
		t.Fatal(err)
	}
	if len(s.way.sent) != n {
		t.Fatalf("sent %v", s.way.sent[n:])
	}
	s.off = false
	w.publish(func(b *bundle.Bundle) { b.Help.Key = nil })
	must(t, s.link.Refresh(t.Context()))
	s.turn()
	if h := s.help(); h.Topics[0].Why != WhyNoKey || len(h.Articles) != 2 || s.way.count("POST", "/tickets") != 0 {
		t.Fatalf("%+v", h)
	}
	w.publish(nil)
	must(t, s.link.Refresh(t.Context()))
	same(t, "letters", kinds(s.round()), "hello text")
}

func TestLimitsAndModes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	open := func(topic string) error {
		_, err := s.Open(t.Context(), "", topic, "Text", nil)
		return err
	}
	first := s.open("One")
	for range 4 {
		must(t, s.Write(t.Context(), "", first, "More", nil))
	}
	if err := s.Write(t.Context(), "", first, "Too many", nil); !refusedWith(err, wire.WhyUnanswered) {
		t.Fatal(err)
	}
	must(t, open(bundle.TopicAgents))
	if err := open(bundle.TopicSecurity); !refusedWith(err, wire.WhyActive) {
		t.Fatal(err)
	}
	must(t, s.DeleteTalk(t.Context(), first))
	must(t, open(bundle.TopicAgents))
	w.publish(func(b *bundle.Bundle) {
		b.Help.Mode, b.Help.Line, b.Help.Limits.Active = bundle.HelpOnly, map[string]string{"en": "Back on Monday", "de": "Bis Montag"}, 10
	})
	must(t, s.link.Refresh(t.Context()))
	if err := open(bundle.TopicPhone); !refusedWith(err, wire.WhyMode) {
		t.Fatal(err)
	}
	must(t, open(bundle.TopicPayment))
	if err := open(bundle.TopicPayment); !refusedWith(err, wire.WhyDay) {
		t.Fatal(err)
	}
	h, err := s.Overview(t.Context(), "de-AT")
	if err != nil || h.Line != "Bis Montag" || h.Mode != bundle.HelpOnly || !h.Shown {
		t.Fatalf("%+v %v", h, err)
	}
	for text, want := range map[string]error{"\u200b": ErrEmpty, strings.Repeat("a", wire.MaxText+1): ErrTooLong, strings.Repeat("\"", wire.MaxText/2+1): ErrTooLong} {
		if _, err := s.Open(t.Context(), "", bundle.TopicPayment, text, nil); !errors.Is(err, want) {
			t.Fatalf("%v, want %v", err, want)
		}
	}
	if _, err := s.Open(t.Context(), "", "weather", "Text", nil); !errors.Is(err, ErrInput) {
		t.Fatal(err)
	}
	w = newWorld(t)
	w.publish(func(b *bundle.Bundle) { b.Help.Mode = bundle.HelpRunning })
	s = w.server("")
	if h := s.help(); h.Shown || h.Topics[0].MayWrite {
		t.Fatalf("%+v", h)
	}
	must(t, open(bundle.TopicPayment))
	if h := s.help(); !h.Shown {
		t.Fatalf("%+v", h)
	}
}

func TestAnAboutThatWouldNotLeaveIsRefusedAtOnce(t *testing.T) {
	t.Parallel()
	s := newWorld(t).server("")
	for name, about := range map[string]*wire.About{
		"articles": {Articles: slices.Repeat([]string{"a"}, 11)},
		"slug":     {Articles: []string{"../etc"}},
		"result":   {Checks: []wire.CheckResult{{ID: "memory", Result: "odd"}}},
		"size":     {Articles: slices.Repeat([]string{strings.Repeat("a", 200)}, 10)},
	} {
		if _, err := s.Open(t.Context(), "", bundle.TopicPhone, "Text", about); !errors.Is(err, ErrInput) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if h := s.help(); len(h.Talks) != 0 {
		t.Fatalf("%+v", h)
	}
}

func TestWordsOfALaterVersion(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	ticket := s.open("Question")
	s.turn()
	w.take()
	s.bend = func(c *wire.Contents) {
		c.Got[0].Why = wire.WhyUnknown
		c.Threads[0].State = ""
	}
	w.c.add(readSoon)
	s.turn()
	c := s.talk(ticket)
	if c.State != stateOther || c.Entries[0].Status != StatusRefused || c.Entries[0].Why != wire.WhyUnknown || !c.MayWrite {
		t.Fatalf("%+v", c)
	}
	s.bend = func(c *wire.Contents) { c.Threads[0].State, c.Threads[0].ClosedBy = wire.StateClosed, "" }
	_, err := w.desk.Answer(w.popID, ticket, "Hm")
	must(t, err)
	w.c.add(readSoon)
	s.turn()
	if c := s.talk(ticket); c.State != wire.StateClosed || c.ClosedBy != "unknown" {
		t.Fatalf("%+v", c)
	}
}

func TestOpeningHelpLooksAtOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	ticket := s.open("Question")
	s.round()
	n := s.way.count("GET", "/tickets")
	w.c.add(every)
	s.help()
	s.help()
	s.turn()
	s.turn()
	if got := s.way.count("GET", "/tickets"); got != n+1 {
		t.Fatalf("asked %d times", got-n)
	}
	other := w.server("")
	other.help()
	other.turn()
	if c := other.talk(ticket); !c.Elsewhere {
		t.Fatalf("a server with the same words does not know the talk: %+v", c)
	}
	s.off = true
}

func TestAClockThatWasAheadDoesNotRuinALetter(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	w.c.add(3 * day)
	ticket := s.open("From the future")
	w.c.add(-3 * day)
	s.round()
	same(t, "talk", shows(s.talk(ticket)), "you:From the future:arrived")
}

func TestTheDraftIsKept(t *testing.T) {
	t.Parallel()
	s := newWorld(t).server("")
	d := Draft{Topic: bundle.TopicApps, Text: " half a ", About: &wire.About{Articles: []string{"a"}}, Opened: []string{"a", "b"}}
	must(t, s.SaveDraft(t.Context(), d))
	got := s.help().Draft
	if got == nil || got.Topic != d.Topic || got.Text != d.Text || got.About.Articles[0] != "a" || len(got.Opened) != 2 {
		t.Fatalf("%+v", got)
	}
	s.open("Sent")
	if s.help().Draft != nil {
		t.Fatal("the draft outlived the ticket")
	}
	must(t, s.SaveDraft(t.Context(), d))
	must(t, s.SaveDraft(t.Context(), Draft{}))
	if s.help().Draft != nil {
		t.Fatal("an empty draft is kept")
	}
	if err := s.SaveDraft(t.Context(), Draft{Text: strings.Repeat("a", MaxDraft+1)}); !errors.Is(err, ErrTooLong) {
		t.Fatal(err)
	}
}

func TestACopyOfAnotherIDShowsNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	ticket := s.open("Question")
	s.round()
	_, err := s.st.DB.ExecContext(t.Context(), "UPDATE link_identity SET secret_id = 'gone'")
	must(t, err)
	s.wire()
	s.turn()
	same(t, "words that cannot be read for a while", shows(s.talk(ticket)), "you:Question:arrived")
	_, err = s.st.DB.ExecContext(t.Context(), "UPDATE link_identity SET pop_id = 'pop1other'")
	must(t, err)
	if h := s.help(); len(h.Talks) != 0 {
		t.Fatalf("%+v", h)
	}
}

func TestABurstStaysBelowWhatAnEdgeTakes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.publish(func(b *bundle.Bundle) { b.Help.Limits.Unanswered = 10 })
	s := w.server("")
	ticket := s.open("First")
	for range 9 {
		must(t, s.Write(t.Context(), "", ticket, "More", nil))
	}
	s.turn()
	if n := s.way.count("POST", "/tickets"); n != atOnce+1 {
		t.Fatalf("%d letters at once", n)
	}
	w.c.add(every)
	s.turn()
	if n := s.way.count("POST", "/tickets"); n != 11 {
		t.Fatalf("%d letters", n)
	}
}

func (s *server) entries() []inbox.InboxItem {
	s.w.t.Helper()
	items, _, err := s.inbox.List(s.w.t.Context(), inbox.FilterAll, "", 50)
	must(s.w.t, err)
	return items
}

func TestTheInboxLeadsToAnAnswerAndHasNoWordOfIt(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	first, second := s.open("One"), s.open("Two")
	s.round()
	leadsTo := func(what, ticket string, unread bool) {
		t.Helper()
		items := s.entries()
		if ticket == "" {
			if len(items) != 0 {
				t.Fatalf("%s: %+v", what, items)
			}
			return
		}
		if len(items) != 1 || items[0].Ticket != ticket || items[0].Unread != unread || items[0].SenderKey != inbox.SupportKey || items[0].Title != "Support answered" || items[0].Body != "" {
			t.Fatalf("%s: %+v", what, items)
		}
	}
	answer := func(ticket, text string) {
		t.Helper()
		_, err := w.desk.Answer(w.popID, ticket, text)
		must(t, err)
		w.c.add(readSoon)
		s.turn()
	}
	leadsTo("before", "", false)
	answer(first, "The secret answer")
	leadsTo("an answer", first, true)
	must(t, s.inbox.MarkRead(t.Context(), s.entries()[0].ID))
	s.w.c.add(readSoon)
	s.turn()
	leadsTo("nothing new", first, false)
	answer(second, "Another answer")
	leadsTo("an answer in another talk", second, true)
	s.talk(second)
	leadsTo("one of two was read", first, true)
	s.talk(first)
	leadsTo("both were read", "", false)

	answer(first, "Once more")
	must(t, s.inbox.MarkDone(t.Context(), s.entries()[0].ID))
	s.w.c.add(readSoon)
	s.turn()
	leadsTo("put away", "", false)
	if s.Unread(t.Context()) != 1 {
		t.Fatal("the mark in the menu went with the entry")
	}
	answer(second, "Last")
	leadsTo("an answer after that", second, true)
	must(t, s.DeleteTalk(t.Context(), second))
	leadsTo("the talk was deleted", first, true)
	must(t, s.link.ForgetID(t.Context()))
	leadsTo("the ID is gone", "", false)
}

func TestADeletedIDTakesItsInboxEntryAlong(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.server("")
	ticket := s.open("Question")
	s.round()
	_, err := w.desk.Answer(w.popID, ticket, "Answer")
	must(t, err)
	w.c.add(readSoon)
	s.turn()
	must(t, s.link.DeleteID(t.Context()))
	if len(s.entries()) != 1 {
		t.Fatal("the entry left before the ID did")
	}
	w.edge.Delete(w.popID)
	w.c.add(time.Hour)
	s.turn()
	if len(s.entries()) != 0 || s.Unread(t.Context()) != 0 {
		t.Fatalf("%+v", s.entries())
	}
}
