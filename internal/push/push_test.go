package push_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/push"
	"github.com/popcan-app/popcan/internal/push/pushtest"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

type env struct {
	t   *testing.T
	st  *store.Store
	in  *inbox.Service
	svc *push.Service
	far *pushtest.Service
	sec secrets.Store
	now time.Time
}

func (e *env) clock() time.Time { return e.now }

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := &env{t: t, st: st, far: pushtest.New(t), sec: memory.New(), now: time.Now().Truncate(time.Second)}
	e.in = inbox.New(st.Q, e.clock, store.NopLogger())
	e.svc = e.open(e.far.Client())
	e.in.OnPush(func(context.Context, inbox.PushKind) bool { return true }, func(context.Context) {})
	return e
}

func (e *env) open(c *http.Client) *push.Service {
	return push.New(push.Options{Q: e.st.Q, Items: e.in, Secrets: e.sec, Client: c, Now: e.clock, Log: store.NopLogger()})
}

func (e *env) signIn(session string) push.SignedIn {
	e.t.Helper()
	ends := e.now.Add(30 * 24 * time.Hour)
	if err := e.st.Q.CreateSession(e.t.Context(), db.CreateSessionParams{TokenHash: auth.HashToken(session), CreatedAt: e.now.Unix(), ExpiresAt: ends.Unix()}); err != nil {
		e.t.Fatal(err)
	}
	return push.SignedIn{Session: session, Ends: ends, UserAgent: "Browser " + session}
}

func sub(b *pushtest.Browser) push.Subscription {
	return push.Subscription{Endpoint: b.Endpoint, Key: b.Key, Secret: b.Secret}
}

func (e *env) browser(session string, words bool) (*pushtest.Browser, push.PushDevice) {
	e.t.Helper()
	key, err := e.svc.Key(e.t.Context())
	if err != nil {
		e.t.Fatal(err)
	}
	b := e.far.Subscribe(key)
	d, err := e.svc.Add(e.t.Context(), sub(b), words, e.signIn(session))
	if err != nil {
		e.t.Fatal(err)
	}
	return b, d
}

func (e *env) after(d time.Duration) {
	e.now = e.now.Add(d)
	e.svc.Pass(e.t.Context())
}

func (e *env) got(b *pushtest.Browser) []pushtest.Notice {
	e.t.Helper()
	if r := e.far.Refusals(); len(r) > 0 {
		e.t.Fatal(r)
	}
	return e.far.Got(b)
}

func (e *env) ask(title, body string) inbox.InboxItem {
	e.t.Helper()
	id, err := e.in.Ask(e.t.Context(), inbox.QuestionRequest{Asker: "x", Sender: "Agent", Title: title, Body: body, Options: []string{"Yes"}, TTL: time.Hour})
	if err != nil {
		e.t.Fatal(err)
	}
	it, err := e.in.Get(e.t.Context(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	return it
}

const settle = 11 * time.Second

func TestAQuestionReachesALockedDevice(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	brief, _ := e.browser("phone", false)
	whole, _ := e.browser("laptop", true)
	it := e.ask("Pay 40 euros to Anna?", "The code is 482913")
	e.after(0)
	if n := e.far.Tries(); n != 0 {
		t.Fatalf("%d sent before the owner could answer in the panel", n)
	}
	e.after(settle)
	got := e.got(brief)
	if len(got) != 1 || got[0].Path != "/inbox/"+it.ID || got[0].Title != "Popcan" || got[0].Text == "" || got[0].Quiet {
		t.Fatalf("%+v", got)
	}
	if s := fmt.Sprint(got); strings.Contains(s, "Anna") || strings.Contains(s, "482913") {
		t.Errorf("a locked screen shows %s", s)
	}
	if got[0].Urgency != "high" || got[0].TTL > time.Hour || got[0].TTL < 50*time.Minute {
		t.Errorf("%+v", got[0])
	}
	if got := e.got(whole); len(got) != 1 || got[0].Title != it.Title || got[0].Text != it.Body {
		t.Errorf("the owner wanted the words: %+v", got)
	}
	e.after(settle)
	if n := e.far.Tries(); n != 2 {
		t.Errorf("%d sent, want one for each device", n)
	}
}

func TestNoKindShowsWordsOfOthersOnALockedScreen(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	b, _ := e.browser("phone", false)
	ctx := t.Context()
	const secret = "swordfish"
	for _, k := range []inbox.PushKind{inbox.PushFailure, inbox.PushServers, inbox.PushMessage} {
		if _, err := e.in.Post(ctx, inbox.Message{Kind: inbox.KindMessage, Sender: secret, Title: secret, Body: secret, Push: k}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.in.Post(ctx, inbox.Message{Kind: inbox.KindMessage, Sender: "Calls", Title: "Missed call", Body: secret, Event: "tc_1", Push: inbox.PushCall}); err != nil {
		t.Fatal(err)
	}
	for _, call := range []bool{true, false} {
		if _, err := e.in.Notify(ctx, inbox.Notification{App: "com.example.chat", AppLabel: "Chat", Key: strconv.FormatBool(call), Title: secret, Body: secret, Call: call}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.in.RequestApproval(ctx, inbox.ApprovalRequest{Asker: "x", Sender: secret, Title: secret, Body: secret}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.in.SignIn(ctx, inbox.SignInItem{Asker: "x", Request: "r", Sender: secret, Title: secret, Reason: secret}); err != nil {
		t.Fatal(err)
	}
	e.svc.Ring(ctx, "tc_2", secret)
	e.after(settle)
	got := e.got(b)
	if len(got) != 9 {
		t.Fatalf("%d notices: %+v", len(got), got)
	}
	for _, n := range got {
		if strings.Contains(fmt.Sprint(n), secret) {
			t.Errorf("%+v", n)
		}
	}
}

func TestWhatIsSettledElsewhereIsReplaced(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	phone, _ := e.browser("phone", false)
	laptop, _ := e.browser("laptop", false)
	it := e.ask("Go on?", "")
	e.after(settle)
	first := e.got(phone)
	e.got(laptop)
	if err := e.in.Answer(t.Context(), it.ID, it.Nonce, "Yes"); err != nil {
		t.Fatal(err)
	}
	e.svc.Changed(t.Context(), "laptop")
	e.after(0)
	got := e.got(phone)
	if len(got) != 1 || !got[0].Quiet || got[0].Tag != first[0].Tag || got[0].Topic != first[0].Topic {
		t.Fatalf("%+v after %+v", got, first)
	}
	if got := e.got(laptop); len(got) != 0 {
		t.Errorf("the browser the owner answered in is told: %+v", got)
	}
	e.after(time.Hour)
	if got := e.got(phone); len(got) != 0 {
		t.Errorf("told twice: %+v", got)
	}

	quick := e.ask("And now?", "")
	if err := e.in.Answer(t.Context(), quick.ID, quick.Nonce, "Yes"); err != nil {
		t.Fatal(err)
	}
	e.after(settle)
	if got := e.got(phone); len(got) != 0 {
		t.Errorf("answered before it was sent: %+v", got)
	}

	e.ask("Nobody answers", "")
	e.after(settle)
	e.got(phone)
	e.now = e.now.Add(2 * time.Hour)
	e.in.Sweep(t.Context())
	e.after(0)
	if got := e.got(phone); len(got) != 1 || !got[0].Quiet {
		t.Errorf("a question that ran out: %+v", got)
	}
}

func TestADeadSubscriptionGoes(t *testing.T) {
	t.Parallel()
	for _, status := range []int{http.StatusNotFound, http.StatusGone} {
		e := newEnv(t)
		e.browser("phone", false)
		e.far.Answer(status, "")
		e.ask("Go on?", "")
		e.after(settle)
		if all, err := e.svc.Devices(t.Context()); err != nil || len(all) != 0 {
			t.Errorf("%d: %+v %v", status, all, err)
		}
		e.after(time.Hour)
		if n := e.far.Tries(); n != 1 {
			t.Errorf("%d: %d tries", status, n)
		}
	}
}

func TestABusyServiceIsAskedAgainAndNotForever(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	b, d := e.browser("phone", false)
	e.far.Answer(http.StatusTooManyRequests, "120")
	e.ask("Go on?", "")
	e.after(settle)
	e.after(time.Minute)
	if n := e.far.Tries(); n != 1 {
		t.Fatalf("%d tries, the service asked for two minutes", n)
	}
	if all, _ := e.svc.Devices(t.Context()); len(all) != 1 || all[0].Trouble != "unreached" {
		t.Errorf("%+v", all)
	}
	e.far.Answer(0, "")
	e.after(time.Minute)
	if got := e.got(b); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	if all, _ := e.svc.Devices(t.Context()); len(all) != 1 || all[0].Trouble != "" || all[0].LastAt == 0 {
		t.Errorf("%+v", all)
	}

	before := e.far.Tries()
	e.far.Answer(http.StatusServiceUnavailable, "")
	if _, err := e.in.Post(t.Context(), inbox.Message{Kind: inbox.KindInfo, Sender: "Backups", Title: "Failed", Push: inbox.PushFailure}); err != nil {
		t.Fatal(err)
	}
	for range 400 {
		e.after(10 * time.Minute)
	}
	if n := e.far.Tries() - before; n < 4 || n > 8 {
		t.Errorf("%d tries", n)
	}

	e.far.Answer(http.StatusForbidden, "")
	if err := e.svc.Test(t.Context(), d.ID); !errors.Is(err, push.ErrRefused) {
		t.Error(err)
	}
	if all, _ := e.svc.Devices(t.Context()); len(all) != 1 || all[0].Trouble != "refused" {
		t.Errorf("%+v", all)
	}
}

func TestACallRingsAtOnceAndBecomesAMissedOne(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	b, _ := e.browser("phone", true)
	ctx := t.Context()
	e.svc.Ring(ctx, "tc_1", "Anna")
	e.after(0)
	ring := e.got(b)
	if len(ring) != 1 || ring[0].Text != "Anna" || ring[0].Urgency != "high" || ring[0].TTL > time.Minute {
		t.Fatalf("%+v", ring)
	}
	e.svc.RingOver(ctx, "tc_1")
	if _, err := e.in.Post(ctx, inbox.Message{Kind: inbox.KindMessage, Sender: "Calls", Title: "Missed call", Body: "Anna called", Event: "tc_1", Push: inbox.PushCall}); err != nil {
		t.Fatal(err)
	}
	e.after(0)
	e.after(time.Minute)
	if got := e.got(b); len(got) != 1 || got[0].Quiet || got[0].Title != "Missed call" || got[0].Tag != ring[0].Tag {
		t.Errorf("%+v", got)
	}
	e.svc.Ring(ctx, "tc_2", "Ben")
	e.after(0)
	e.svc.RingOver(ctx, "tc_2")
	e.after(4 * time.Second)
	if got := e.got(b); len(got) != 2 || !got[1].Quiet {
		t.Errorf("a call that was taken: %+v", got)
	}
}

func TestSigningOutEndsTheNotices(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	lost, _ := e.browser("lost", false)
	mine, _ := e.browser("mine", false)
	if err := e.st.Q.DeleteSession(ctx, auth.HashToken("lost")); err != nil {
		t.Fatal(err)
	}
	e.svc.SignedOut(ctx)
	e.ask("Go on?", "")
	e.after(settle)
	if got := e.got(lost); len(got) != 0 {
		t.Errorf("a browser that was signed out: %+v", got)
	}
	if got := e.got(mine); len(got) != 1 {
		t.Errorf("%+v", got)
	}
	if _, err := e.svc.Renew(ctx, "", sub(lost), e.signIn("again")); !errors.Is(err, push.ErrNotFound) {
		t.Errorf("an ended device came back by itself: %v", err)
	}
	e.now = e.now.Add(40 * 24 * time.Hour)
	if err := e.st.Q.DeleteExpiredSessions(ctx, e.now.Unix()); err != nil {
		t.Fatal(err)
	}
	e.svc.SignedOut(ctx)
	if all, _ := e.svc.Devices(ctx); len(all) != 1 {
		t.Errorf("a sign-in that ran out ended the notices: %+v", all)
	}
}

func TestSigningOutOfALongerSignInEndsTheNotices(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	e.browser("phone", false)
	longer := e.now.Add(60 * 24 * time.Hour).Unix()
	if _, err := e.st.Q.ExtendSession(ctx, db.ExtendSessionParams{ExpiresAt: longer, TokenHash: auth.HashToken("phone"), ExpiresAt_2: e.now.Unix()}); err != nil {
		t.Fatal(err)
	}
	e.svc.Pass(ctx)
	e.now = e.now.Add(40 * 24 * time.Hour)
	if err := e.st.Q.DeleteSession(ctx, auth.HashToken("phone")); err != nil {
		t.Fatal(err)
	}
	e.svc.SignedOut(ctx)
	if all, err := e.svc.Devices(ctx); err != nil || len(all) != 0 {
		t.Errorf("%+v %v", all, err)
	}
}

func TestANewAddressKeepsTheDevice(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	old, d := e.browser("phone", true)
	key, _ := e.svc.Key(t.Context())
	next := e.far.Subscribe(key)
	e.far.Unsubscribe(old)
	got, err := e.svc.Renew(t.Context(), old.Endpoint, sub(next), e.signIn("later"))
	if err != nil || got.ID != d.ID || !got.Words {
		t.Fatalf("%+v %v", got, err)
	}
	if err := e.svc.Test(t.Context(), d.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.got(next); len(got) != 1 {
		t.Errorf("%+v", got)
	}
}

func TestTheKeyStaysAndALostOneEndsTheDevices(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	b, d := e.browser("phone", false)
	key, _ := e.svc.Key(ctx)
	e.svc = e.open(e.far.Client())
	if err := e.svc.Test(ctx, d.ID); err != nil {
		t.Fatal("after a restart:", err)
	}
	if again, _ := e.svc.Key(ctx); again != key || len(e.got(b)) != 1 {
		t.Error("another key after a restart")
	}
	row, err := e.st.Q.PushKeyGet(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(row.Secret+row.PublicKey, "PRIVATE") || row.PublicKey != key {
		t.Errorf("%+v", row)
	}
	if err := e.sec.Delete(ctx, row.Secret); err != nil {
		t.Fatal(err)
	}
	e.svc = e.open(e.far.Client())
	next, err := e.svc.Key(ctx)
	if err != nil || next == key {
		t.Fatalf("%q %v", next, err)
	}
	if all, _ := e.svc.Devices(ctx); len(all) != 0 {
		t.Errorf("%+v", all)
	}
}

func TestAnAddressInTheOwnNetworkIsNeverOpened(t *testing.T) {
	t.Parallel()
	c := push.NewClient()
	for _, at := range []string{"https://127.0.0.1/", "https://192.168.1.1/", "https://169.254.169.254/", "https://[::1]/"} {
		r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, at, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		res, err := c.Do(r)
		if err == nil {
			_ = res.Body.Close()
			t.Errorf("%s was opened", at)
		} else if !errors.Is(err, push.ErrInvalid) {
			t.Errorf("%s: %v", at, err)
		}
	}
}

func TestAnAppThatNeverStopsIsHeldBack(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	b, _ := e.browser("phone", false)
	for i := range 90 {
		if _, err := e.in.Notify(t.Context(), inbox.Notification{App: "com.example.noise", AppLabel: "Noise", Key: strconv.Itoa(i), Title: strconv.Itoa(i)}); err != nil {
			t.Fatal(err)
		}
	}
	e.after(settle)
	e.after(time.Second)
	if n := len(e.got(b)); n != 60 {
		t.Errorf("%d notices", n)
	}
	e.ask("Go on?", "")
	e.after(settle)
	if n := len(e.got(b)); n != 1 {
		t.Errorf("a question was held back: %d", n)
	}
	if _, err := e.in.Notify(t.Context(), inbox.Notification{App: "com.example.old", AppLabel: "Old", Key: "old", Title: "From yesterday", Old: true}); err != nil {
		t.Fatal(err)
	}
	e.after(2 * time.Hour)
	if got := e.got(b); len(got) != 0 {
		t.Errorf("what was on the phone before Popcan looked: %+v", got)
	}
}

func (e *env) wrote(app, post, has, title string) {
	e.t.Helper()
	r := inbox.PostsRow{App: app, Sender: "Shelf", IconPath: "/icons/" + app, Day: "2027-01-01", Post: post, Has: has, Push: true, Line: inbox.InboxPost{ID: title, Title: title, Text: "swordfish", At: e.now.Unix()}}
	if err := e.in.PutPosts(e.t.Context(), e.st.Q, r); err != nil {
		e.t.Fatal(err)
	}
	e.in.PostsChanged(e.t.Context())
}

func TestTheMessagesOfAnAppOnTheServerComeTogether(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	whole, _ := e.browser("laptop", true)
	brief, _ := e.browser("phone", false)
	e.wrote("shelf", "", "", "Harbour")
	e.after(settle)
	if got := e.got(whole); len(got) != 1 || got[0].Title != "Shelf: Harbour" || got[0].Text != "swordfish" {
		t.Errorf("%+v", got)
	}
	first := e.got(brief)
	if len(first) != 1 || first[0].Title != "Shelf" || first[0].Text != "New message" {
		t.Errorf("%+v", first)
	}
	for i := range 40 {
		e.wrote("shelf", "", "", "Number "+strconv.Itoa(i))
		e.after(settle)
	}
	if got := e.got(whole); len(got) != 0 {
		t.Errorf("within ten minutes: %+v", got)
	}
	e.wrote("notes", "", "", "Of another app")
	e.wrote("shelf", "a", inbox.HasCode, "Ferry 482913")
	e.wrote("shelf", "b", inbox.HasLink, "Ferry")
	e.after(settle)
	texts := []string{}
	for _, n := range e.got(whole) {
		texts = append(texts, n.Title+"|"+n.Text)
	}
	if slices.Sort(texts); !slices.Equal(texts, []string{"Shelf: Of another app|swordfish", "Shelf|A mail with a code came. Open Popcan to see it.", "Shelf|A mail with a link came. Open Popcan to see it."}) {
		t.Errorf("%q", texts)
	}
	e.after(3 * time.Minute)
	got := e.got(whole)
	if len(got) != 1 || got[0].Text != "41 new messages" || got[0].Tag != first[0].Tag {
		t.Errorf("%+v, the first was %+v", got, first)
	}
	for _, n := range e.got(brief) {
		if s := fmt.Sprint(n); strings.Contains(s, "swordfish") || strings.Contains(s, "Ferry") || strings.Contains(s, "482913") {
			t.Errorf("a locked screen shows %s", s)
		}
	}
}

func TestWhatTheOwnerReadIsNotSentLater(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	b, _ := e.browser("phone", false)
	e.wrote("shelf", "", "", "One")
	e.after(settle)
	e.got(b)
	e.wrote("shelf", "", "", "Two")
	e.after(settle)
	all, _, err := e.in.List(t.Context(), inbox.FilterAll, "", 5)
	if err != nil || len(all) != 1 {
		t.Fatal(all, err)
	}
	if err := e.in.MarkRead(t.Context(), all[0].ID); err != nil {
		t.Fatal(err)
	}
	e.after(time.Hour)
	for _, n := range e.got(b) {
		if !n.Quiet {
			t.Errorf("%+v", n)
		}
	}
}
