package serverapps_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const writing = `
  messages:
    heads: {Authorization: "Bearer {token}"}
    there: {path: /sender, has: ['"to":"'], lacks: ['"to":""', '"to":"{messages}"']}
    do:
      - {path: /senders, body: 'Popcan {messages}', status: 201, unless: {path: /senders, has: ["Popcan "]}}
      - {path: /senders, keep: {id: 'n([0-9]+)=Popcan'}}
      - {method: PUT, path: "/senders/{id}", body: 'events'}
    check: {path: /senders, has: ["+events"], keep: {id: 'n([0-9]+)=Popcan'}}
    try: {method: POST, path: "/senders/{id}/test", status: 204}
  mail:
    set: {web: {SMTP_HOST: $PopcanMailHost, SMTP_PORT: $PopcanMailPort, SMTP_FROM: $PopcanMailFrom}}
    try: {path: /mail/test, heads: {Authorization: "Bearer {token}"}, body: '{ownermail}', has: ["sent"]}
`

// ways keeps what the store of messages keeps, and hears at once what an app sends.
type ways struct {
	st *store.Store

	mu    sync.Mutex
	came  map[appposts.Kind]int
	tries []appposts.Kind
}

func (w *ways) Way(ctx context.Context, app string, kind appposts.Kind) (appposts.Way, error) {
	row, err := w.st.Q.AppPostWayGet(ctx, db.AppPostWayGetParams{App: app, Kind: string(kind)})
	if errors.Is(err, sql.ErrNoRows) {
		return appposts.Way{State: appposts.New}, nil
	}
	return appposts.Way{State: appposts.State(row.State), Why: appposts.Why(row.Why)}, err
}

func (w *ways) SetWay(ctx context.Context, app string, kind appposts.Kind, state appposts.State, why appposts.Why) error {
	if slices.Contains([]appposts.State{appposts.Working, appposts.New, appposts.None, appposts.Elsewhere}, state) {
		return appposts.ErrInvalid
	}
	return w.put(ctx, app, kind, state, why)
}

func (w *ways) put(ctx context.Context, app string, kind appposts.Kind, state appposts.State, why appposts.Why) error {
	return w.st.Q.AppPostWayPut(ctx, db.AppPostWayPutParams{App: app, Kind: string(kind), State: string(state), Why: string(why)})
}

func (w *ways) arrives(kind appposts.Kind) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.came[kind]++
}

func (w *ways) Prove(ctx context.Context, app string, kind appposts.Kind, try func(context.Context) error) (bool, error) {
	w.mu.Lock()
	before := w.came[kind]
	w.tries = append(w.tries, kind)
	w.mu.Unlock()
	if err := try(ctx); err != nil {
		return false, errors.Join(err, w.put(ctx, app, kind, appposts.Failed, appposts.WhyRefused))
	}
	w.mu.Lock()
	came := w.came[kind] > before
	w.mu.Unlock()
	if !came {
		return false, w.put(ctx, app, kind, appposts.Failed, appposts.WhySilent)
	}
	return true, w.put(ctx, app, kind, appposts.Working, "")
}

// sender is a library that can write messages and mail.
type sender struct {
	*library
	w *ways
	// to is the one address it has room for, senders are its entries.
	to      string
	senders []string
	asks    []string
	// deaf sends nothing though it says so, sick takes no events.
	deaf, sick bool
	hears      string
}

func (s *sender) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	ours := strings.HasPrefix(r.URL.Path, "/sender") || strings.HasPrefix(r.URL.Path, "/mail")
	if !ours {
		s.mu.Unlock()
		s.library.ServeHTTP(w, r)
		return
	}
	defer s.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	what := r.Method + " " + r.URL.Path
	s.asks = append(s.asks, what)
	switch {
	case r.Header.Get("Authorization") != "Bearer t-u1":
		w.WriteHeader(http.StatusUnauthorized)
	case what == "GET /sender":
		_, _ = fmt.Fprintf(w, `{"to":"%s"}`, s.to)
	case what == "GET /senders":
		for i, x := range s.senders {
			_, _ = fmt.Fprintf(w, "n%d=%s\n", i, x)
		}
	case what == "POST /senders":
		s.senders = append(s.senders, string(body))
		w.WriteHeader(http.StatusCreated)
	case r.Method == http.MethodPut && s.sick:
		w.WriteHeader(http.StatusBadRequest)
	case r.Method == http.MethodPut:
		for i := range s.senders {
			if r.URL.Path == fmt.Sprintf("/senders/%d", i) {
				s.senders[i] += " +" + string(body)
			}
		}
	case strings.HasSuffix(what, "/test") && r.URL.Path != "/mail/test":
		if !s.deaf {
			s.w.arrives(appposts.Message)
		}
		w.WriteHeader(http.StatusNoContent)
	case what == "POST /mail/test":
		s.hears = string(body)
		if !s.deaf {
			s.w.arrives(appposts.Mail)
		}
		_, _ = io.WriteString(w, "sent")
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (s *sender) did(what string) (n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.asks {
		if a == what {
			n++
		}
	}
	return n
}

func (s *sender) set(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

type wrote struct {
	*arranged
	s *sender
	w *ways
}

func writes(t *testing.T, blocks string, also ...func(r *rig)) *wrote {
	t.Helper()
	p := &provider{names: map[string]string{"": "owner"}, codes: map[string]coded{}}
	l := &library{open: true, set: map[string]any{}, fails: map[string]bool{}, by: p}
	w := &ways{came: map[appposts.Kind]int{}}
	s := &sender{library: l, w: w}
	r := demoOf(t, packWith(t, blocks), s.ServeHTTP, append([]func(*rig){func(r *rig) {
		w.st, r.posting, r.asked, r.unfollowed = r.st, w, p, true
	}}, also...)...)
	a := &arranged{r, l, p}
	a.asksHere()
	a.installDemo(false)
	return &wrote{a, s, w}
}

func (w *wrote) stands(message, mail appposts.State) {
	w.t.Helper()
	for kind, want := range map[appposts.Kind]appposts.State{appposts.Message: message, appposts.Mail: mail} {
		if got := did[appposts.Way](w.t)(w.w.Way(w.t.Context(), "demo", kind)); got.State != want {
			w.t.Errorf("%s is %s (%s), not %s", kind, got.State, got.Why, want)
		}
	}
}

func (w *wrote) why(kind appposts.Kind) appposts.Why {
	w.t.Helper()
	return did[appposts.Way](w.t)(w.w.Way(w.t.Context(), "demo", kind)).Why
}

func (w *wrote) slot() run.Slot {
	w.box.mu.Lock()
	defer w.box.mu.Unlock()
	return w.box.slot
}

func TestAnAppIsToldToWriteToPopcanAndProvesIt(t *testing.T) {
	t.Parallel()
	w := writes(t, writing)
	slot := w.slot()
	if got := slot.Plan.Ways(); !slices.Equal(got, []spec.Way{{Name: spec.WayMessages, Port: 9002}, {Name: spec.WayMail, Port: 9003}}) {
		t.Errorf("the containers have %v", got)
	}
	if slot.Given[spec.GivenMailHost] != "popcan.internal" || slot.Given[spec.GivenMailPort] != "9003" || slot.Given[spec.GivenMailFrom] != "demo@popcan.internal" {
		t.Error(slot.Given)
	}
	if web, _ := slot.Plan.Service("web"); !slices.ContainsFunc(web.Env, func(v spec.Var) bool { return v.Name == "SMTP_HOST" }) {
		t.Errorf("%+v", web.Env)
	}
	w.stands(appposts.New, appposts.New)
	w.arrange(true)
	w.stands(appposts.Working, appposts.Working)
	if !slices.Equal(w.s.senders, []string{"Popcan popcan.internal:9002 +events"}) || w.s.hears != appposts.OwnerMail {
		t.Errorf("%v, a mail to %q", w.s.senders, w.s.hears)
	}
	w.arrange(false)
	if n := w.s.did("POST /senders/0/test"); n != 1 || len(w.s.senders) != 1 {
		t.Errorf("%d tests, %v", n, w.s.senders)
	}
	if r := did[appposts.App](t)(w.m.Posts().App(t.Context(), "demo")); !r.Here || !r.Pack || !r.Messages.Sets || !r.Mail.Tests || r.Login == "" || !slices.Equal(r.Own, []string{demoAt}) {
		t.Errorf("%+v", r)
	}
}

func TestAStopBetweenTwoStepsLeavesOneEntry(t *testing.T) {
	t.Parallel()
	w := writes(t, writing)
	w.s.set(func() { w.s.sick, w.s.senders = true, []string{"Mine elsewhere"} })
	w.arrange(true)
	w.stands(appposts.Failed, appposts.Working)
	if w.why(appposts.Message) != appposts.WhyRefused || len(w.s.senders) != 2 {
		t.Error(w.why(appposts.Message), w.s.senders)
	}
	w.s.set(func() { w.s.sick = false })
	w.arrange(false)
	w.stands(appposts.Working, appposts.Working)
	if !slices.Equal(w.s.senders, []string{"Mine elsewhere", "Popcan popcan.internal:9002 +events"}) {
		t.Error(w.s.senders)
	}
}

func TestATestThatDoesNotArriveIsNoFaultOfTheApp(t *testing.T) {
	t.Parallel()
	w := writes(t, writing+firstSettings)
	w.s.set(func() { w.s.deaf = true })
	w.arrange(true)
	w.stands(appposts.Failed, appposts.Failed)
	if w.why(appposts.Mail) != appposts.WhySilent {
		t.Error(w.why(appposts.Mail))
	}
	w.is("", "", done, done)
	w.s.set(func() { w.s.deaf = false })
	w.arrange(false)
	w.stands(appposts.Working, appposts.Working)
	if len(w.s.senders) != 1 {
		t.Error(w.s.senders)
	}
}

func TestMessagesAreSetUpThoughASettingFails(t *testing.T) {
	t.Parallel()
	w := writes(t, writing+firstSettings)
	w.l.change(func() { w.l.fails["POST /libs"] = true })
	w.refused(serverapps.StepSettings)
	w.stands(appposts.Working, appposts.Working)
}

func TestWhatTheOwnerSetUpIsNotTouched(t *testing.T) {
	t.Parallel()
	w := writes(t, writing)
	w.s.set(func() { w.s.to = "https://mine.example" })
	w.arrange(true)
	w.stands(appposts.Yours, appposts.Working)
	if w.s.did("POST /senders") != 0 || w.s.did("POST /senders/0/test") != 0 {
		t.Error(w.s.asks)
	}

	w = writes(t, strings.Replace(writing, "SMTP_PORT: $PopcanMailPort,", "", 1))
	f := did[serverapps.ServerAppDetail](t)(w.m.Get(t.Context(), "demo")).Files
	f.Override = "services: {web: {environment: {SMTP_HOST: mail.example}}}\n"
	c := did[serverapps.ServerAppCheck](t)(w.m.PutDraft(t.Context(), "demo", f, owner))
	w.good(did[serverapps.ServerAppApplied](t)(w.m.Apply(t.Context(), "demo", serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner)).Job.ID)
	w.arrange(true)
	w.stands(appposts.Working, appposts.Yours)
	web, _ := w.slot().Plan.Service("web")
	if slices.ContainsFunc(web.Env, func(v spec.Var) bool { return v.Name == "SMTP_FROM" }) || w.s.hears != "" {
		t.Errorf("a mail server of the owner is mixed with Popcan: %+v %q", web.Env, w.s.hears)
	}
}

func TestWithoutATestTheFirstOneIsTheProof(t *testing.T) {
	t.Parallel()
	w := writes(t, strings.Replace(writing, `    try: {method: POST, path: "/senders/{id}/test", status: 204}`+"\n", "", 1))
	w.arrange(true)
	w.stands(appposts.Waiting, appposts.Working)
	if len(w.s.senders) != 1 || slices.Contains(w.w.tries, appposts.Message) {
		t.Error(w.s.senders, w.w.tries)
	}
	if _, err := w.m.Posts().Try(t.Context(), "demo"); err != nil {
		t.Error("the mail can be tried", err)
	}
}

func TestOlderDataIsAskedAgain(t *testing.T) {
	t.Parallel()
	w := writes(t, writing)
	w.arrange(true)
	w.s.set(func() { w.s.senders = nil })
	if err := w.m.ArrangementRestored(t.Context(), "demo", 1); err != nil {
		t.Fatal(err)
	}
	w.stands(appposts.Wanted, appposts.Wanted)
	w.arrange(false)
	w.stands(appposts.Working, appposts.Working)
	if len(w.s.senders) != 1 {
		t.Error(w.s.senders)
	}
}

func TestTheOwnerSendsATestAndSetsUpAgain(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := writes(t, writing)
	if _, err := w.m.Posts().Try(ctx, "demo"); !errors.Is(err, appposts.ErrNothing) {
		t.Error("a test before it is set up", err)
	}
	w.arrange(true)
	w.good(did[string](t)(w.m.Posts().Try(ctx, "demo")))
	if w.s.did("POST /senders/0/test") != 2 || w.s.did("POST /senders") != 1 || len(w.l.libs) != 0 {
		t.Error(w.s.asks)
	}
	starts := w.starts()
	w.good(did[string](t)(w.m.Posts().Setup(ctx, "demo")))
	if w.starts() != starts+1 {
		t.Error("the app was not started anew")
	}
	w.stands(appposts.Wanted, appposts.Wanted)
	w.arrange(false)
	w.stands(appposts.Working, appposts.Working)
	if w.s.did("PUT /senders/0") != 1 {
		t.Error("what was done is done again", w.s.asks)
	}
	if _, err := w.m.Posts().Setup(ctx, "gone"); !errors.Is(err, appposts.ErrNoApp) {
		t.Error(err)
	}
}

func TestWhatIsNotSetUpYetIsDoneByItself(t *testing.T) {
	t.Parallel()
	w := writes(t, writing, func(r *rig) { r.unfollowed = false })
	w.until("both ways", func() bool {
		ctx := t.Context()
		return did[appposts.Way](t)(w.w.Way(ctx, "demo", appposts.Mail)).State == appposts.Working && !w.m.Works()
	})
	w.stands(appposts.Working, appposts.Working)
	w.good(did[string](t)(w.m.Posts().Setup(t.Context(), "demo")))
	w.until("both ways again", func() bool {
		ctx := t.Context()
		return did[appposts.Way](t)(w.w.Way(ctx, "demo", appposts.Mail)).State == appposts.Working && !w.m.Works()
	})
	w.stands(appposts.Working, appposts.Working)
}

func TestAnAppWithoutAPackGetsItsWaysByHand(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := newRig(t)
	w := &ways{st: r.st, came: map[appposts.Kind]int{}}
	r.posting, r.address = w, firstAddress
	r.server()
	r.serve()
	r.installed(version("1"))
	slot := func() []spec.Way {
		r.box.mu.Lock()
		defer r.box.mu.Unlock()
		return r.box.slot.Plan.Ways()
	}
	if got := slot(); len(got) != 0 {
		t.Error("an app nobody set up reaches Popcan", got)
	}
	r.good(did[string](t)(r.m.Posts().Setup(ctx, app)))
	if got := slot(); len(got) != 2 {
		t.Error(got)
	}
	for _, kind := range []appposts.Kind{appposts.Message, appposts.Mail} {
		if got := did[appposts.Way](t)(w.Way(ctx, app, kind)); got.State != appposts.Hand {
			t.Errorf("%s is %s", kind, got.State)
		}
	}
	if a := did[appposts.App](t)(r.m.Posts().App(ctx, app)); a.Pack || a.Mail.Sets || a.Messages.Tests {
		t.Errorf("%+v", a)
	}
}

func TestAnAppOnAnotherMachineGetsNoWay(t *testing.T) {
	t.Parallel()
	w := writes(t, writing)
	w.list = []machines.AppMachine{}
	s := w.slot()
	s.Plan = did[spec.Plan](t)(spec.Decode(did[[]byte](t)(spec.Encode(s.Plan.WithWays().WithSignIn(false)))))
	s.Plan.Opens = nil
	far, err := w.m.WithWays(t.Context(), s, "m1")
	if err != nil || len(far.Plan.Ways()) != 0 {
		t.Error(far.Plan.Ways(), err)
	}
	here, err := w.m.WithWays(t.Context(), s, "")
	if err != nil || len(here.Plan.Ways()) != 2 {
		t.Error(here.Plan.Ways(), err)
	}
}
