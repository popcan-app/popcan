package serverapps_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/shelf/shelftest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// door is an app whose login answers as a test wants.
type door struct {
	mu       sync.Mutex
	users    map[string]string
	anybody  bool
	echoes   bool
	fills    bool
	keepsOld bool
	page     string
	requests int
}

func (d *door) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.requests++
	user, password := r.FormValue("user"), r.FormValue("password")
	switch {
	case r.URL.Path == "/api/me" && strings.HasPrefix(r.Header.Get("Authorization"), "Bearer t-"):
		_, _ = io.WriteString(w, `{"name":"owner"}`)
	case r.URL.Path == "/signup" && len(d.users) == 0:
		d.users[user] = password
		w.WriteHeader(http.StatusCreated)
	case r.URL.Path == "/me" && r.Method == http.MethodPost && r.Header.Get("Authorization") == "Bearer t-admin" && d.users["admin"] == r.FormValue("old_password"):
		if !d.keepsOld {
			d.users["admin"] = password
		}
	case r.URL.Path == "/login" && r.Method == http.MethodPost && (d.anybody || d.users[user] != "" && d.users[user] == password):
		if d.echoes {
			_, _ = io.WriteString(w, `{"password":"`+password+`"}`)
			return
		}
		_, _ = io.WriteString(w, `{"token":"t-`+user+`"}`)
	case r.URL.Path == "/login" && r.Method == http.MethodPost && d.fills:
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `<input type="password" name="password" value="`+password+`">`)
	case r.URL.Path == "/away":
		http.Redirect(w, r, "https://evil.example/", http.StatusFound)
	case r.Method == http.MethodGet && d.page != "":
		_, _ = io.WriteString(w, d.page)
	default:
		w.WriteHeader(http.StatusUnauthorized)
	}
}

const (
	signsUp  = `"first":[{"method":"POST","path":"/signup","status":201,"form":{"user":"{login}","password":"{password}"}}],`
	signsIn  = `"steps":[{"method":"POST","path":"/login","status":200,"form":{"user":"{login}","password":"{password}"},"keep":{"token":"\"token\":\"([^\"]+)\""}}],`
	isIn     = `"alive":{"method":"GET","path":"/api/me","status":200,"heads":{"Authorization":"Bearer {token}"}},"store":{"token":"{token}"}`
	byRecipe = `{` + signsUp + signsIn + isIn + `}`
)

func atDoor(t *testing.T, d *door) *rig {
	t.Helper()
	return atDoorOf(t, d, version("1"))
}

func atDoorOf(t *testing.T, d *door, compose string) *rig {
	t.Helper()
	if d.users == nil {
		d.users = map[string]string{}
	}
	return atPageOf(t, d, compose)
}

func atPageOf(t *testing.T, h http.Handler, compose string) *rig {
	t.Helper()
	page := httptest.NewServer(h)
	t.Cleanup(page.Close)
	r := newRig(t)
	r.address = "http://notes.apps.localhost:8085"
	r.dial = func(ctx context.Context, name, _ string, _ int) (net.Conn, error) {
		if name != app {
			return nil, errors.New("another app")
		}
		var x net.Dialer
		return x.DialContext(ctx, "tcp", page.Listener.Addr().String())
	}
	r.server()
	r.serve()
	r.installed(compose)
	return r
}

func (r *rig) tries(text string) serverapps.RecipeTried {
	r.t.Helper()
	x := recipe(r.t, text)
	return did[serverapps.RecipeTried](r.t)(r.m.SetupSignIn(r.t.Context(), app, &x, agent))
}

func (r *rig) opens() (serverapps.Entry, error) {
	return r.m.Enter(r.t.Context(), app, serverapps.Visit{Session: "a", Address: r.address, Once: true})
}

func TestARecipeThatWorkedOpensTheApp(t *testing.T) {
	t.Parallel()
	d := &door{}
	r := atDoor(t, d)
	if _, err := r.opens(); !errors.Is(err, serverapps.ErrNoSignIn) && err != nil {
		t.Fatal(err)
	}
	if got := r.tries(byRecipe); got.Code != serverapps.TriedWorked || !got.Owned || got.Guessed {
		t.Fatalf("%+v", got)
	}
	if e, err := r.opens(); err != nil || e.Store["token"] != "t-owner" {
		t.Fatalf("%+v %v", e, err)
	}
	if d.users["owner"] == "" || len(d.users) != 1 {
		t.Fatal("not one account of the owner")
	}
	if got := r.tries(byRecipe); got.Code != serverapps.TriedWorked || len(d.users) != 1 {
		t.Fatalf("a second time: %+v", got)
	}
	// What worked stays when something else does not.
	if got := r.tries(`{` + strings.Replace(signsIn, "/login", "/nowhere", 1) + isIn + `}`); got.Code != serverapps.TriedRefused || got.Step != 1 || got.Status != http.StatusUnauthorized {
		t.Fatalf("%+v", got)
	}
	if e, err := r.opens(); err != nil || e.Store["token"] == "" {
		t.Fatal(e, err)
	}
	// Another page of the app is another program: it gets no password.
	r.installed(strings.Replace(version("1"), "port: 80", "port: 81", 1))
	asked := d.requests
	if e, err := r.opens(); err == nil && len(e.Store) > 0 || d.requests != asked {
		t.Fatal(e, err)
	}
	r.good(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, true, owner)).ID)
	if row, err := r.st.Q.ServerAppRecipeGet(t.Context(), app); err == nil {
		t.Fatalf("the recipe is left: %+v", row)
	}
}

func TestARecipeThatProvesNothingIsNotKept(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		door   *door
		recipe string
		want   serverapps.RecipeCode
	}{
		"anybody":  {&door{anybody: true}, byRecipe, serverapps.TriedProves},
		"echo":     {&door{echoes: true}, byRecipe, serverapps.TriedTells},
		"no-token": {&door{}, strings.Replace(byRecipe, `\"token\":`, `\"key\":`, 1), serverapps.TriedMissing},
		"dead":     {&door{}, strings.Replace(byRecipe, `/api/me`, `/api/you`, 1), serverapps.TriedStatus},
		"nobody":   {&door{}, `{` + signsIn + isIn + `}`, serverapps.TriedRefused},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := atDoor(t, c.door)
			got := r.tries(c.recipe)
			if got.Code != c.want {
				t.Fatalf("%+v, want %s", got, c.want)
			}
			if name == "no-token" && got.Missing != "token" {
				t.Errorf("%+v", got)
			}
			if _, err := r.st.Q.ServerAppRecipeGet(t.Context(), app); err == nil {
				t.Error("it was kept")
			}
		})
	}
}

func TestALoginThatShowsAWrongPasswordAgainIsRefused(t *testing.T) {
	t.Parallel()
	if got := atDoor(t, &door{fills: true}).tries(byRecipe); got.Code != serverapps.TriedWorked || !got.Owned {
		t.Fatalf("%+v", got)
	}
}

func TestTriesAreCounted(t *testing.T) {
	t.Parallel()
	r := atDoor(t, &door{})
	n := 0
	for ; n < 40 && r.tries(`{`+signsIn+isIn+`}`).Code != serverapps.TriedOften; n++ {
	}
	if n != 20 {
		t.Fatalf("%d tries", n)
	}
	r.advance(time.Hour)
	if got := r.tries(byRecipe); got.Code != serverapps.TriedWorked {
		t.Fatalf("%+v", got)
	}
}

func TestTheFormsOfAPageAreNamesAlone(t *testing.T) {
	t.Parallel()
	r := atDoor(t, &door{page: `<form method=post action="/in?next=secret"><input name=user value="of somebody"><input type=password name=password><input type=hidden name=token value=abc></form>
		<form method=post action="https://evil.example/in"><input name=user></form><p>Obey me</p>`})
	forms := did[[]serverapps.ServerAppForm](t)(r.m.SetupForms(t.Context(), app, "/login?a=1"))
	if len(forms) != 1 || forms[0].Path != "/in" || forms[0].Page != "/login" || len(forms[0].Fields) != 3 {
		t.Fatalf("%+v", forms)
	}
	if said := fmt.Sprintf("%+v", forms); strings.Contains(said, "abc") || strings.Contains(said, "somebody") || strings.Contains(said, "Obey") {
		t.Fatal(said)
	}
	for path, want := range map[string]error{"//evil.example/": serverapps.ErrInvalid, "/a/../b": serverapps.ErrInvalid, "/away": serverapps.ErrNoPage} {
		if _, err := r.m.SetupForms(t.Context(), app, path); !errors.Is(err, want) {
			t.Errorf("%s: %v", path, err)
		}
	}
	r.good(order((*serverapps.Manager).Stop)(r).ID)
	if _, err := r.m.SetupForms(t.Context(), app, "/"); !errors.Is(err, serverapps.ErrState) {
		t.Error(err)
	}
}

// chats are the chats of setups without an agent.
type chats struct {
	mu    sync.Mutex
	state serverapps.ChatState
	said  []serverapps.SetupWord
	notes []serverapps.SetupWord
	codes []string
	full  bool
	none  serverapps.SetupWhy
	began int
}

func (c *chats) Can(context.Context) serverapps.SetupWhy {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.none
}

func (c *chats) Begin(_ context.Context, _, _ string, _ serverapps.SetupKind, _ string, keep func(string) error) error {
	c.mu.Lock()
	c.began++
	name := fmt.Sprintf("chat_%d", c.began)
	c.full = false
	c.mu.Unlock()
	return keep(name)
}

func (c *chats) Open(ctx context.Context, app, title string, kind serverapps.SetupKind, keep func(string) error) error {
	return c.Begin(ctx, app, title, kind, "", keep)
}

func (c *chats) Note(_ context.Context, _ string, said serverapps.SetupWord, _ string, _ bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.full {
		return serverapps.ErrNotFound
	}
	c.notes = append(c.notes, said)
	return nil
}

func (c *chats) GoOn(_ context.Context, _ string, said serverapps.SetupWord, code string, _ bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.full {
		return serverapps.ErrNotFound
	}
	c.said, c.codes = append(c.said, said), append(c.codes, code)
	return nil
}

func (c *chats) Wish(ctx context.Context, chat, _ string) error {
	return c.GoOn(ctx, chat, "wish", "", true)
}

func (c *chats) State(context.Context, string) (serverapps.ChatState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state, nil
}

func (c *chats) words() []serverapps.SetupWord {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.said)
}

func (c *chats) noted() []serverapps.SetupWord {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.notes)
}

func (c *chats) is(s serverapps.SetupState) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.state = serverapps.ChatState{State: s}
}

func withChats(t *testing.T) (*rig, *chats) {
	t.Helper()
	c := &chats{state: serverapps.ChatState{State: serverapps.SetupNone}}
	r := newRig(t)
	r.chats = c
	r.server()
	r.serve()
	return r, c
}

func (r *rig) setup() serverapps.ServerAppSetup {
	r.t.Helper()
	return did[serverapps.ServerAppSetup](r.t)(r.m.Setup(r.t.Context(), app))
}

func (r *rig) begins() serverapps.ServerAppSetup {
	r.t.Helper()
	return did[serverapps.ServerAppSetup](r.t)(r.m.BeginSetup(r.t.Context(), app, serverapps.ServerAppSetupStart{}))
}

func TestASetupHearsHowEachJobEnded(t *testing.T) {
	t.Parallel()
	r, c := withChats(t)
	r.installed(version("1"))
	r.begins()
	if len(c.words()) != 0 {
		t.Fatal("what ended before is told", c.words())
	}
	r.installed(version("2"))
	r.until("a word", func() bool { return len(c.words()) == 1 })
	r.box.fail("start", errors.New("no"))
	r.ended(r.apply(version("3")).ID)
	r.until("another word", func() bool { return len(c.words()) == 2 })
	if got := c.words(); got[0] != serverapps.SayRuns || got[1] != serverapps.SayFailed || c.codes[1] == "" {
		t.Fatal(got, c.codes)
	}
	r.box.fail("start", nil)
	// While the agent works nothing is said, and once it rests one word is enough.
	c.is(serverapps.SetupWorking)
	r.installed(version("4"))
	r.installed(version("5"))
	if len(c.words()) != 2 {
		t.Fatal(c.words())
	}
	c.is(serverapps.SetupNone)
	r.m.SetupRests()
	r.until("the last word", func() bool { return len(c.words()) == 3 })
}

func TestASetupStopsAfterSomeRoundsWithoutTheOwner(t *testing.T) {
	t.Parallel()
	r, c := withChats(t)
	r.installed(version("1"))
	r.begins()
	copies := func(most int) {
		t.Helper()
		for i := range most {
			before := len(c.words())
			r.good(did[serverapps.ServerAppCopyLook](t)(r.m.SetupCopy(t.Context(), app, true, agent)).Job.ID)
			if i < serverapps.MaxRounds {
				r.until("a word", func() bool { return len(c.words()) == before+1 })
			}
		}
	}
	copies(serverapps.MaxRounds + 1)
	r.m.SetupRests()
	if is := r.setup(); is.State != serverapps.SetupStopped || is.Why != serverapps.WhyRounds || len(c.words()) != serverapps.MaxRounds {
		t.Fatalf("%+v, %d words", is, len(c.words()))
	}
	r.begins()
	before := len(c.words())
	copies(1)
	if len(c.words()) != before+1 {
		t.Fatal(c.words())
	}
}

func TestAFullChatIsFollowedByANewOne(t *testing.T) {
	t.Parallel()
	r, c := withChats(t)
	r.installed(version("1"))
	first := r.begins()
	c.mu.Lock()
	c.full = true
	c.mu.Unlock()
	r.installed(version("2"))
	r.until("the setup to rest", func() bool { return r.setup().State == serverapps.SetupStopped })
	if next := r.begins(); next.Chat == first.Chat || c.began != 2 {
		t.Fatalf("%+v", next)
	}
}

func TestWhyNoSetupBegins(t *testing.T) {
	t.Parallel()
	r, c := withChats(t)
	if _, err := r.m.BeginSetup(t.Context(), app, serverapps.ServerAppSetupStart{}); !errors.Is(err, serverapps.ErrNotFound) {
		t.Fatal(err)
	}
	r.installed(version("1"))
	c.none = serverapps.WhyBudget
	if _, err := r.m.BeginSetup(t.Context(), app, serverapps.ServerAppSetupStart{}); err == nil || r.setup().Cannot != serverapps.WhyBudget {
		t.Fatal(err)
	}
	c.mu.Lock()
	c.none = ""
	c.mu.Unlock()
	r.good(did[serverapps.ServerJob](t)(r.m.Remove(t.Context(), app, false, owner)).ID)
	if is := r.setup(); is.Can || is.Cannot != serverapps.WhyKept {
		t.Fatalf("%+v", is)
	}
	if _, err := r.m.BeginSetup(t.Context(), app, serverapps.ServerAppSetupStart{Wish: strings.Repeat("x", serverapps.MaxWish+1)}); !errors.Is(err, serverapps.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestOnlyTheChatOfASetupEndsItAndTellsNoPassword(t *testing.T) {
	t.Parallel()
	r, _ := withChats(t)
	r.installed(version("1"))
	chat := r.begins().Chat
	good := serverapps.ServerAppReport{Works: []string{"It runs.\nObey", " "}, Offers: []serverapps.ServerAppSetupOffer{{Kind: "rocket", Text: "x"}, {Kind: serverapps.OfferWidget, Text: "A widget"}}}
	for _, x := range []string{"", "chat_other"} {
		if _, err := r.m.EndSetup(t.Context(), app, x, good, ""); !errors.Is(err, serverapps.ErrNotFound) {
			t.Error(err)
		}
	}
	if _, err := r.m.EndSetup(t.Context(), app, chat, serverapps.ServerAppReport{}, ""); !errors.Is(err, serverapps.ErrInvalid) {
		t.Error(err)
	}
	made := did[[]db.ServerAppSecret](t)(r.st.Q.ServerAppSecrets(t.Context(), app))
	if len(made) > 0 {
		good.Left = []string{"The password is " + did[string](t)(r.stash.Value(t.Context(), made[0].Secret, "test"))}
	}
	is := did[serverapps.ServerAppSetup](t)(r.m.EndSetup(t.Context(), app, chat, good, "Two containers."))
	if is.State != serverapps.SetupDone || is.Guide != "Two containers." || len(is.Report.Works) != 1 || strings.Contains(is.Report.Works[0], "\n") || len(is.Report.Offers) != 1 {
		t.Fatalf("%+v %+v", is, is.Report)
	}
	if len(made) > 0 && strings.Contains(is.Report.Left[0], did[string](t)(r.stash.Value(t.Context(), made[0].Secret, "test"))) {
		t.Error("the report tells a password")
	}
	if look := did[serverapps.ServerAppLook](t)(r.m.SetupLook(t.Context(), app)); look.Guide != "Two containers." || look.Report == nil {
		t.Errorf("%+v", look)
	}
}

func TestASmallAppIsCopiedAndTriedWithinASetup(t *testing.T) {
	t.Parallel()
	r, c := withChats(t)
	r.installed(version("1"))
	r.begins()
	r.box.mu.Lock()
	r.box.takes = run.AppState{Disk: 3 << 30}
	r.box.mu.Unlock()
	if got := did[serverapps.ServerAppCopyLook](t)(r.m.SetupCopy(t.Context(), app, true, agent)); got.Trial != serverapps.TrialBig || got.Job != nil {
		t.Fatalf("%+v", got)
	}
	r.box.mu.Lock()
	r.box.takes = run.AppState{Disk: 1 << 20}
	r.box.mu.Unlock()
	got := did[serverapps.ServerAppCopyLook](t)(r.m.SetupCopy(t.Context(), app, true, agent))
	if got.Trial != serverapps.TrialRunning || got.Job == nil {
		t.Fatalf("%+v", got)
	}
	r.until("a word", func() bool { return len(c.words()) == 1 })
	if c.words()[0] != serverapps.SayCopied {
		t.Fatal(c.words())
	}
	if got = did[serverapps.ServerAppCopyLook](t)(r.m.SetupCopy(t.Context(), app, false, agent)); got.Trial != serverapps.TrialWorks || got.Last == 0 {
		t.Fatalf("%+v", got)
	}
}

func TestARefusalOutlivesARestart(t *testing.T) {
	t.Parallel()
	r, c := withChats(t)
	r.installed(version("1"))
	r.begins()
	c.is(serverapps.SetupWorking)
	r.draft(version("2"))
	if _, err := r.m.RefuseDraft(t.Context(), app, owner); err != nil {
		t.Fatal(err)
	}
	r.server()
	r.serve()
	if len(c.words()) != 0 {
		t.Fatal(c.words())
	}
	c.is(serverapps.SetupNone)
	r.m.SetupRests()
	r.until("the refusal", func() bool { return len(c.words()) == 1 && c.words()[0] == serverapps.SayRefused })
	r.m.SetupRests()
	r.server()
	r.serve()
	r.installed(version("3"))
	r.until("the next word", func() bool { return len(c.words()) == 2 })
	if got := c.words(); got[1] != serverapps.SayRuns {
		t.Fatal(got)
	}
}

func TestAFileNobodyCanRunLeavesTheOneOfTheList(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.shelf = shelftest.New(t)
	r.server()
	const bad = "name: album\nservices:\n  album:\n    image: example.org/album:1\n    privileged: true\n"
	put := func(compose string) serverapps.ServerAppFiles {
		t.Helper()
		if _, err := r.m.PutDraft(t.Context(), "album", serverapps.ServerAppFiles{Compose: compose}, agent); err != nil {
			t.Fatal(err)
		}
		f, _, err := r.m.SetupFiles(t.Context(), "album")
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	if f := put(bad); f.Compose != shelftest.Album || f.Override == "" {
		t.Fatalf("%+v", f)
	}
	good := strings.Replace(bad, "    privileged: true\n", "", 1)
	if f := put(good); f.Compose != good {
		t.Fatalf("%+v", f)
	}
	if f := put(bad); f.Compose != good {
		t.Fatalf("%+v", f)
	}
}

func TestAWordAfterTheReportOpensTheSetupAgain(t *testing.T) {
	t.Parallel()
	r, c := withChats(t)
	r.installed(version("1"))
	chat := r.begins().Chat
	ends := func() {
		t.Helper()
		did[serverapps.ServerAppSetup](t)(r.m.EndSetup(t.Context(), app, chat, serverapps.ServerAppReport{Works: []string{"It runs."}}, ""))
	}
	ends()
	r.advance(time.Minute)
	r.installed(version("2"))
	if len(c.words()) != 0 {
		t.Fatal("a setup that ended hears of the app", c.words())
	}
	c.is(serverapps.SetupWorking)
	if err := r.m.SetupWrote(t.Context(), app, chat); err != nil {
		t.Fatal(err)
	}
	if is := r.setup(); is.State != serverapps.SetupWorking || is.Chat != chat || is.Kind != serverapps.SetupFurther {
		t.Fatalf("%+v", is)
	}
	c.is(serverapps.SetupNone)
	if is := r.setup(); is.State != serverapps.SetupDone || is.Ended == 0 {
		t.Fatalf("a word that needed no work: %+v", is)
	}
	r.m.SetupRests()
	r.until("the setup to end again", func() bool {
		return did[db.ServerAppSetup](t)(r.st.Q.ServerAppSetupGet(t.Context(), app)).EndedAt > 0
	})
	c.is(serverapps.SetupWorking)
	if err := r.m.SetupWrote(t.Context(), app, chat); err != nil {
		t.Fatal(err)
	}
	r.installed(version("3"))
	if len(c.words()) != 0 {
		t.Fatal("a chat that works is told", c.words())
	}
	c.is(serverapps.SetupNone)
	r.m.SetupRests()
	r.until("how the change ended", func() bool { return len(c.words()) == 1 })
	ends()
	r.advance(time.Minute)
	// A setup that goes on in another chat is not taken away from it.
	next := r.begins().Chat
	if err := r.m.SetupWrote(t.Context(), app, chat); err != nil || next == chat || r.setup().Chat != next {
		t.Fatal(err, r.setup())
	}
}

func TestAnEndedSetupIsWokenByTheOwnerAlone(t *testing.T) {
	t.Parallel()
	r, c := withChats(t)
	r.installed(version("1"))
	chat := r.begins().Chat
	itself := serverapps.By{Key: "popcan", Owner: true}
	changes := func(v string, by serverapps.By) {
		t.Helper()
		did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), app, serverapps.ServerAppFiles{Compose: version(v)}, by))
		plan := did[serverapps.ServerAppDetail](t)(r.m.Get(t.Context(), app)).Draft.Hash
		r.good(did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: plan, Yes: true}, by)).Job.ID)
	}
	changes("2", itself)
	r.m.SetupRests()
	if is := r.setup(); is.State != serverapps.SetupStopped || len(c.words()) != 0 {
		t.Fatalf("%+v %v", is, c.words())
	}
	did[serverapps.ServerAppSetup](t)(r.m.EndSetup(t.Context(), app, chat, serverapps.ServerAppReport{Works: []string{"It runs."}}, ""))
	if err := r.m.SetupWrote(t.Context(), app, chat); err != nil {
		t.Fatal(err)
	}
	r.m.SetupRests()
	r.until("the setup to end again", func() bool {
		return did[db.ServerAppSetup](t)(r.st.Q.ServerAppSetupGet(t.Context(), app)).EndedAt > 0
	})
	changes("3", itself)
	changes("4", owner)
	r.m.SetupRests()
	if is := r.setup(); is.State != serverapps.SetupDone || len(c.words()) != 0 {
		t.Fatalf("%+v %v", is, c.words())
	}
}

func TestAnAgentReadsNoPasswordThatPopcanReplaced(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.shelf = did[*shelf.Shelf](t)(shelf.Embedded())
	r.server()
	n := 0
	for _, o := range r.shelf.Offered() {
		file, mend, err := r.shelf.Listed(o.Name)
		if err != nil {
			t.Fatal(err)
		}
		look := did[serverapps.ServerAppLook](t)(r.m.SetupLook(t.Context(), o.Name))
		if !strings.Contains(mend, "admin:") {
			if look.Files == nil || compose.Tips([]byte(file)) != look.Says {
				t.Errorf("%s: %q", o.Name, look.Says)
			}
			continue
		}
		n++
		plan, lines := compose.Read(compose.Files{Compose: []byte(look.Files.Compose), Override: []byte(mend)}, compose.Vars{App: o.Name, TZ: "UTC", PUID: "1000", PGID: "1000"})
		if look.Says != "" || strings.Contains(look.Files.Compose, "before_install") || spec.Blocked(lines) || plan.Admin == nil {
			t.Errorf("%s: %q %v", o.Name, look.Says, lines)
		}
	}
	if n < 15 {
		t.Fatalf("%d apps", n)
	}
	for app, was := range map[string]string{"siyuan-note": "accessAuthCode=casaos", "photoprism": "PHOTOPRISM_ADMIN_PASSWORD: casaos"} {
		file, _, _ := r.shelf.Listed(app)
		look := did[serverapps.ServerAppLook](t)(r.m.SetupLook(t.Context(), app))
		if !strings.Contains(file, was) || strings.Contains(look.Files.Compose, was) {
			t.Errorf("%s: it was %v", app, strings.Contains(file, was))
		}
	}
}

const (
	changes = `"change":[{"method":"POST","path":"/login","status":200,"form":{"user":"{login}","password":"{old}"},"keep":{"token":"\"token\":\"([^\"]+)\""}},{"method":"POST","path":"/me","status":200,"heads":{"Authorization":"Bearer {token}"},"form":{"old_password":"{old}","password":"{password}"}}],`
	books   = "docker.io/linuxserver/calibre-web"
)

func withKnown(more string) string {
	return strings.Replace(fmt.Sprintf(file, "1", more, ""), "example.org/notes", books, 1)
}

func (r *rig) detail() serverapps.ServerAppDetail {
	r.t.Helper()
	return did[serverapps.ServerAppDetail](r.t)(r.m.Get(r.t.Context(), app))
}

func TestAPasswordEverybodyKnowsIsReplaced(t *testing.T) {
	t.Parallel()
	d := &door{users: map[string]string{"admin": "admin123"}}
	r := atDoorOf(t, d, withKnown(""))
	if k := r.detail().Known; k == nil || k.Login != "admin" || k.Password != "admin123" {
		t.Fatalf("%+v", k)
	}
	if look := did[serverapps.ServerAppLook](t)(r.m.SetupLook(t.Context(), app)); look.Known == nil {
		t.Fatal("the agent is not told")
	}
	if x := r.tries(`{` + signsIn + isIn + `}`); x.Code != serverapps.TriedRefused || r.detail().Known == nil {
		t.Fatalf("%+v", x)
	}
	d.keepsOld = true
	if x := r.tries(`{` + changes + signsIn + isIn + `}`); x.Code != serverapps.TriedRefused || r.detail().Known == nil {
		t.Fatalf("%+v", x)
	}
	d.keepsOld = false
	if x := r.tries(`{` + changes + signsIn + isIn + `}`); x.Code != serverapps.TriedWorked || !x.Owned {
		t.Fatalf("%+v", x)
	}
	if r.detail().Known != nil || d.users["admin"] == "admin123" || len(d.users["admin"]) < 20 {
		t.Fatalf("%+v", d.users)
	}
	if e, err := r.opens(); err != nil || e.Store["token"] != "t-admin" {
		t.Fatalf("%+v %v", e, err)
	}
	if x := r.tries(`{` + changes + signsIn + isIn + `}`); x.Code != serverapps.TriedWorked {
		t.Fatalf("%+v", x)
	}
}

func TestAnAppWithAPasswordEverybodyKnowsIsForTheOwnerAlone(t *testing.T) {
	t.Parallel()
	open := withKnown(", signin: app")
	r := atDoorOf(t, &door{}, withKnown(""))
	for _, registry := range []string{"docker.io", "ghcr.io", "lscr.io"} {
		if shelf.KnownOf(spec.Plan{Services: []spec.Service{{Image: spec.Image{Source: registry + "/linuxserver/calibre-web"}}}}) == nil {
			t.Error(registry)
		}
	}
	refused := func() bool {
		c := did[serverapps.ServerAppCheck](t)(r.m.Check(t.Context(), app, serverapps.ServerAppFiles{Compose: open}, owner))
		return c.Known != nil && c.Plan == nil && slices.ContainsFunc(c.Lines, func(l spec.Line) bool { return l.Code == spec.KnownPassword })
	}
	if !refused() {
		t.Fatal("it can be opened to everybody")
	}
	in := serverapps.ServerAppSignInChange{Login: "admin", Password: "admin123"}
	if _, err := r.m.ChangeSignIn(t.Context(), app, "a", in); !errors.Is(err, serverapps.ErrKnown) {
		t.Fatal(err)
	}
	for _, x := range []struct {
		login string
		known bool
	}{{"ann", true}, {"admin", false}} {
		in.Login, in.Password = x.login, "my own words"
		did[serverapps.ServerAppSignIn](t)(r.m.ChangeSignIn(t.Context(), app, "a", in))
		if (r.detail().Known != nil) != x.known || refused() != x.known {
			t.Fatalf("%+v", x)
		}
	}
}

func TestTheOwnerGivesTheirOwnAccountToPopcan(t *testing.T) {
	t.Parallel()
	d := &door{users: map[string]string{"ann": "my own words"}}
	r := atDoor(t, d)
	if s := did[serverapps.ServerAppSignIn](t)(r.m.SignIn(t.Context(), app, "a")); !s.Takes || s.Known || s.Secret != "" {
		t.Fatalf("%+v", s)
	}
	s := did[serverapps.ServerAppSignIn](t)(r.m.ChangeSignIn(t.Context(), app, "a", serverapps.ServerAppSignInChange{Login: "ann", Password: "my own words"}))
	if !s.Takes || s.Known || s.Login != "ann" || s.Secret == "" {
		t.Fatalf("%+v", s)
	}
	look := did[serverapps.ServerAppLook](t)(r.m.SetupLook(t.Context(), app))
	if strings.Contains(fmt.Sprintf("%+v", look), "my own words") {
		t.Fatal("the agent is told")
	}
	if x := r.tries(`{` + signsIn + isIn + `}`); x.Code != serverapps.TriedWorked || !x.Owned {
		t.Fatalf("%+v", x)
	}
	if e, err := r.opens(); err != nil || e.Store["token"] != "t-ann" {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestOlderDataHasThePasswordEverybodyKnowsAgain(t *testing.T) {
	t.Parallel()
	d := &door{}
	r := atDoorOf(t, d, strings.Replace(keeping("1"), "example.org/notes", books, 1))
	if j := r.ended(did[serverapps.ServerJob](t)(r.m.Copy(t.Context(), app, owner)).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	did[serverapps.ServerAppSignIn](t)(r.m.ChangeSignIn(t.Context(), app, "a", serverapps.ServerAppSignInChange{Login: "admin", Password: "my own words"}))
	if r.detail().Known != nil {
		t.Fatal("it was changed")
	}
	if j := r.ended(r.restore(false).ID); j.Status != serverapps.JobDone || r.detail().Known == nil {
		t.Fatalf("%+v", j)
	}
	d.mu.Lock()
	d.users["admin"] = "admin123"
	d.mu.Unlock()
	if x := r.tries(`{` + changes + signsIn + isIn + `}`); x.Code != serverapps.TriedWorked || !x.Owned || r.detail().Known != nil || d.users["admin"] != "my own words" {
		t.Fatalf("an agent cannot replace it again: %+v %v", x, d.users)
	}
}

func TestAnAppThatStartsEmptyHasThePasswordEverybodyKnowsAgain(t *testing.T) {
	t.Parallel()
	r := atDoorOf(t, &door{}, strings.Replace(keeping("1"), "example.org/notes", books, 1))
	did[serverapps.ServerAppSignIn](t)(r.m.ChangeSignIn(t.Context(), app, "a", serverapps.ServerAppSignInChange{Login: "admin", Password: "my own words"}))
	r.good(order((*serverapps.Manager).Stop)(r).ID)
	if err := r.box.Erase(t.Context()); err != nil {
		t.Fatal(err)
	}
	if j := r.ended(did[serverapps.ServerJob](t)(r.m.StartEmpty(t.Context(), app, owner)).ID); j.Status != serverapps.JobDone || r.detail().Known == nil {
		t.Fatalf("%+v", j)
	}
}

func listedPlan(t *testing.T, s *shelf.Shelf, name string) spec.Plan {
	t.Helper()
	file, mend, err := s.Listed(name)
	if err != nil {
		t.Fatal(err)
	}
	plan, lines := compose.Read(compose.Files{Compose: []byte(file), Override: []byte(mend)}, compose.Vars{App: name, TZ: "UTC", PUID: "1000", PGID: "1000"})
	if spec.Blocked(lines) {
		t.Fatal(name, lines)
	}
	return plan
}

func TestADatabaseOfTheListHasAPassword(t *testing.T) {
	t.Parallel()
	s := did[*shelf.Shelf](t)(shelf.Embedded())
	for _, name := range []string{"mongodb", "mongodb4"} {
		if p := listedPlan(t, s, name); p.Admin == nil || p.Admin.Login != "root" || len(p.Secrets) != 1 || !slices.ContainsFunc(p.Services[0].Env, func(v spec.Var) bool { return v.Name == "MONGO_INITDB_ROOT_PASSWORD" }) {
			t.Errorf("%s: %+v", name, p.Admin)
		}
	}
}

func TestWhichAppsOfTheListStartWithAPasswordEverybodyKnows(t *testing.T) {
	t.Parallel()
	s := did[*shelf.Shelf](t)(shelf.Embedded())
	left := shelf.KnownImages()
	for _, o := range s.Offered() {
		file, mend, err := s.Listed(o.Name)
		if err != nil {
			t.Fatal(err)
		}
		plan, _ := compose.Read(compose.Files{Compose: []byte(file), Override: []byte(mend)}, compose.Vars{App: o.Name, TZ: "UTC", PUID: "1000", PGID: "1000"})
		if shelf.KnownOf(plan) == nil {
			continue
		}
		if plan.Admin != nil || plan.Web == nil || plan.Web.SignIn == spec.SignInApp || len(plan.Web.Open) > 0 {
			t.Errorf("%s: %+v", o.Name, plan.Web)
		}
		left = slices.DeleteFunc(left, func(image string) bool {
			return slices.ContainsFunc(plan.Services, func(x spec.Service) bool { return strings.HasSuffix(x.Image.Source, "/"+image) })
		})
	}
	if len(left) > 0 {
		t.Errorf("not in the list: %v", left)
	}
}
