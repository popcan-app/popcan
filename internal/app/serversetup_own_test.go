package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const mealApp = "mealie"

// kitchen is a checked app that comes with a password everybody knows.
type kitchen struct {
	mu       sync.Mutex
	password string
	keeps    bool
	tells    bool
	down     bool
	paused   chan struct{}
	held     chan struct{}
}

func (k *kitchen) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	k.mu.Lock()
	paused := k.paused
	k.mu.Unlock()
	if paused != nil && r.Method == http.MethodPost {
		select {
		case k.held <- struct{}{}:
		default:
		}
		select {
		case <-paused:
		case <-r.Context().Done():
			return
		}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	switch {
	case r.URL.Path == "/api/auth/token" && r.FormValue("username") == "changeme@example.com" && (r.FormValue("password") == k.password || k.keeps && r.FormValue("password") == "MyPassword"):
		token := "t1"
		if k.tells && r.FormValue("password") != "MyPassword" {
			token = k.password
		}
		_, _ = fmt.Fprintf(w, `{"access_token":%q}`, token)
	case r.URL.Path == "/api/users/password" && r.Header.Get("Authorization") == "Bearer t1":
		var in struct{ CurrentPassword, NewPassword string }
		b, _ := io.ReadAll(r.Body)
		if json.Unmarshal(b, &in) == nil && in.CurrentPassword == k.password {
			k.password = in.NewPassword
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	case r.URL.Path == "/" && k.down:
		w.WriteHeader(http.StatusInternalServerError)
	case r.URL.Path == "/":
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<!doctype html><html><body>Recipes</body></html>")
	default:
		w.WriteHeader(http.StatusUnauthorized)
	}
}

func newOwnEnv(t *testing.T, plays func(string) string) (*setupEnv, *kitchen) {
	t.Helper()
	k := &kitchen{password: "MyPassword", held: make(chan struct{}, 1)}
	page := httptest.NewServer(k)
	t.Cleanup(page.Close)
	s := newSetupEnvAt(t, plays, map[string]string{mealApp + "/mealie:9000": strings.TrimPrefix(page.URL, "http://")})
	s.app = mealApp
	return s, k
}

func (s *setupEnv) told(chat string) (out []string) {
	s.t.Helper()
	v, err := s.a.Agents.Agent.View(s.t.Context(), chat)
	if err != nil {
		s.t.Fatal(err)
	}
	for _, it := range v.Items {
		if it.Role == "popcan" {
			out = append(out, it.Said)
		}
		if strings.Contains(it.Text, "server_app_look says") {
			s.t.Error("the owner sees what is for the agent alone")
		}
	}
	return out
}

func (s *setupEnv) without() {
	s.t.Helper()
	all, err := s.a.Agents.Agent.Connections(s.t.Context())
	if err != nil {
		s.t.Fatal(err)
	}
	for _, c := range all {
		if err := s.a.Agents.Agent.Disconnect(s.t.Context(), c.ID, false); err != nil {
			s.t.Fatal(err)
		}
	}
}

func proves(t *testing.T, is serverapps.ServerAppSetup, list serverapps.ProvedList, codes ...serverapps.ProvedCode) {
	t.Helper()
	for _, code := range codes {
		if is.Report == nil || !slices.Contains(is.Report.Proved, serverapps.ServerAppProved{List: list, Code: code}) {
			t.Errorf("%s %s is not in the report: %+v", list, code, is.Report)
		}
	}
}

func TestACheckedAppNeedsNoModel(t *testing.T) {
	t.Parallel()
	for name, connected := range map[string]bool{"with an agent": true, "without an agent": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, k := newOwnEnv(t, usual(nil))
			if !connected {
				s.without()
			}
			if is := s.setup(); !is.Can || !is.Own || (is.NoWish == "") != connected {
				t.Fatalf("%+v", is)
			}
			began := s.press("")
			if began.State != serverapps.SetupWaits || began.Plan == "" || began.Chat == "" {
				t.Fatalf("the plan is not there at once: %+v", began)
			}
			if got := s.told(began.Chat); !slices.Equal(got, []string{"plan"}) {
				t.Errorf("%q", got)
			}
			if again := s.press(""); again.Chat != began.Chat || again.Plan != began.Plan {
				t.Errorf("a second press: %+v", again)
			}
			s.agrees()
			is := s.comes(serverapps.SetupDone)
			proves(t, is, serverapps.ListWorks, serverapps.ProvedRuns, serverapps.ProvedSignIn, serverapps.ProvedReplaced, serverapps.ProvedPage, serverapps.ProvedCopy)
			rest := slices.DeleteFunc(slices.Clone(is.Report.Proved), func(p serverapps.ServerAppProved) bool { return p.Code == serverapps.ProvedOneSignIn })
			if len(rest) != 5 || is.Report.By != "" {
				t.Errorf("%+v", is.Report)
			}
			if got := s.told(began.Chat); !slices.Equal(got, []string{"plan", "installed", "replaced", "copying", "tried", "reported"}) {
				t.Errorf("%q", got)
			}
			if heard := s.agent.all(); len(heard) != 0 {
				t.Errorf("a model was called %d times: %q", len(heard), heard)
			}
			if s.questions() != 0 || k.password == "MyPassword" || len(k.password) < 20 {
				t.Error("the first password stays")
			}
			if again := s.press(""); again.Chat == began.Chat || again.Kind != serverapps.SetupFurther {
				t.Errorf("%+v", again)
			}
			s.comes(serverapps.SetupDone)
			if len(s.agent.all()) != 0 {
				t.Error("a second look called a model")
			}
		})
	}
}

func TestAWishNeedsFewCallsUntilThePlan(t *testing.T) {
	t.Parallel()
	s, _ := newOwnEnv(t, usual(nil))
	s.press("Only for my family")
	is := s.comes(serverapps.SetupWaits)
	if n := s.agent.used(); is.Plan == "" || n > 6 || n != 1 {
		t.Fatalf("%d calls, %+v", n, is)
	}
	first := s.agent.all()[0]
	for _, x := range []string{"Only for my family", `"installed":false`, "server_app_check says", "ghcr.io/mealie-recipes"} {
		if !strings.Contains(first, x) {
			t.Errorf("%q is not in the first message", x)
		}
	}
	s.agrees()
	is = s.comes(serverapps.SetupDone)
	proves(t, is, serverapps.ListWorks, serverapps.ProvedSignIn, serverapps.ProvedCopy)
	if is.Report.By == "" || len(is.Report.Works) != 1 {
		t.Errorf("%+v", is.Report)
	}
	woken := slices.DeleteFunc(s.agent.all(), func(x string) bool { return !strings.HasPrefix(x, "Popcan ") })
	if len(woken) != 1 || s.agent.used() != 2 {
		t.Errorf("woken %d times, %d tools", len(woken), s.agent.used())
	}
}

func TestAListedAppNeedsFewCallsUntilThePlan(t *testing.T) {
	t.Parallel()
	s := newSetupEnv(t, usual(nil))
	s.press("")
	s.comes(serverapps.SetupWaits)
	if n := s.agent.used(); n > 8 || n != 1 {
		t.Fatalf("%d calls", n)
	}
	s.agrees()
	is := s.comes(serverapps.SetupDone)
	proves(t, is, serverapps.ListWorks, serverapps.ProvedRuns, serverapps.ProvedSignIn, serverapps.ProvedPage, serverapps.ProvedCopy)
	if heard := s.agent.all(); len(heard) != 2 {
		t.Errorf("the agent heard %d messages", len(heard))
	}
}

func TestAnAgentReadsSixPagesBeforeThePlan(t *testing.T) {
	t.Parallel()
	n, refused := 0, ""
	s := newSetupEnv(t, func(said string) string {
		if strings.Contains(said, "enough pages") {
			refused = said
			return use("server_app_draft", map[string]any{"apply": true})
		}
		if strings.Contains(said, `"asks":true`) || n > 20 {
			return "Agree to it."
		}
		n++
		return use("http_fetch", map[string]any{"url": fmt.Sprintf("https://docs.invalid/%d", n)})
	})
	s.press("")
	if is := s.comes(serverapps.SetupWaits); is.Plan == "" || n != serverapps.MaxPages+1 || strings.Count(refused, ".") != 1 {
		t.Fatalf("%d pages, %q", n, refused)
	}
}

func TestAJobThatFailsWakesTheAgentOnce(t *testing.T) {
	t.Parallel()
	s, _ := newOwnEnv(t, usual(func(said string) string {
		if strings.HasPrefix(said, "The job went back") {
			return "I do not know."
		}
		return ""
	}))
	s.a.serverSide.ground.runtimes.(serverappstest.Runtimes)[""] = neverWell{s.fake}
	s.press("")
	s.agrees()
	if is := s.comes(serverapps.SetupStopped); !is.Can {
		t.Fatalf("%+v", is)
	}
	time.Sleep(50 * time.Millisecond)
	heard := s.agent.all()
	if len(heard) != 1 || !strings.HasPrefix(heard[0], "The job went back or failed: ") || !strings.Contains(heard[0], "server_app_look says") {
		t.Fatalf("%q", heard)
	}
}

func TestAJobThatFailsWithoutAnAgentIsReported(t *testing.T) {
	t.Parallel()
	s, _ := newOwnEnv(t, usual(nil))
	s.without()
	s.a.serverSide.ground.runtimes.(serverappstest.Runtimes)[""] = neverWell{s.fake}
	chat := s.press("").Chat
	s.agrees()
	is := s.comes(serverapps.SetupDone)
	if len(is.Report.Works) != 0 || slices.ContainsFunc(is.Report.Proved, func(p serverapps.ServerAppProved) bool { return p.List == serverapps.ListWorks }) {
		t.Fatalf("%+v", is.Report)
	}
	if got := s.told(chat); !slices.Equal(got, []string{"plan", "not-installed", "reported"}) {
		t.Errorf("%q", got)
	}
}

func TestAFirstPasswordThatStaysIsSaid(t *testing.T) {
	t.Parallel()
	s, k := newOwnEnv(t, usual(nil))
	k.keeps = true
	chat := s.press("").Chat
	s.agrees()
	is := s.comes(serverapps.SetupDone)
	if at := s.a.appOpens(t.Context(), mealApp, spec.Web{}); at != "http://mealie.apps.localhost:8085" {
		t.Fatalf("the test hangs on the network of this machine: %q", at)
	}
	if heard := s.agent.all(); len(heard) != 0 || !slices.Contains(s.told(chat), "no-sign-in") {
		t.Fatalf("%q %q", heard, s.told(chat))
	}
	proves(t, is, serverapps.ListLeft, serverapps.ProvedKnown)
	if slices.Contains(is.Report.Proved, serverapps.ServerAppProved{List: serverapps.ListWorks, Code: serverapps.ProvedReplaced}) {
		t.Errorf("it claims to have replaced it: %+v", is.Report)
	}
}

func TestAPageThatDoesNotAnswerIsNoSuccess(t *testing.T) {
	t.Parallel()
	s, k := newOwnEnv(t, usual(nil))
	k.down = true
	s.press("")
	s.agrees()
	is := s.comes(serverapps.SetupDone)
	proves(t, is, serverapps.ListFails, serverapps.ProvedPage)
	if heard := s.agent.all(); len(heard) != 1 || !strings.Contains(heard[0], "page does not answer") {
		t.Fatalf("%q", heard)
	}
}

func TestTheOwnerRefusesAPlanOfPopcan(t *testing.T) {
	t.Parallel()
	s, _ := newOwnEnv(t, usual(nil))
	first := s.press("")
	s.ask(http.MethodDelete, "", "", http.StatusOK)
	is := s.comes(serverapps.SetupDone)
	proves(t, is, serverapps.ListFails, serverapps.ProvedRefused)
	if len(s.agent.all()) != 0 || len(is.Report.Proved) != 1 {
		t.Errorf("%+v", is.Report)
	}
	if next := s.press(""); next.Chat == first.Chat || next.State != serverapps.SetupWaits {
		t.Fatalf("%+v", next)
	}
}

func TestPopcansStepsAreStoppedAndGoOn(t *testing.T) {
	t.Parallel()
	s, k := newOwnEnv(t, usual(nil))
	hold := make(chan struct{})
	k.paused = hold
	chat := s.press("").Chat
	s.agrees()
	for end := time.Now().Add(20 * time.Second); !slices.Contains(s.told(chat), "installed"); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(s.told(chat))
		}
	}
	s.a.Agents.Agent.Stop(t.Context(), chat)
	if is := s.setup(); is.State != serverapps.SetupStopped || is.Why != serverapps.WhyOwner {
		t.Fatalf("%+v", is)
	}
	k.mu.Lock()
	k.paused = nil
	k.mu.Unlock()
	close(hold)
	if again := s.press(""); again.Chat != chat {
		t.Fatalf("%+v", again)
	}
	proves(t, s.comes(serverapps.SetupDone), serverapps.ListWorks, serverapps.ProvedSignIn, serverapps.ProvedCopy)
	if len(s.agent.all()) != 0 {
		t.Error("a model was called")
	}
}

func TestPopcansStepsOutliveTheServer(t *testing.T) {
	t.Parallel()
	s, k := newOwnEnv(t, usual(nil))
	chat := s.press("").Chat
	s.restarts(nil)
	if is := s.setup(); is.State != serverapps.SetupWaits || is.Chat != chat {
		t.Fatalf("%+v", is)
	}
	hold := make(chan struct{})
	k.mu.Lock()
	k.paused = hold
	k.mu.Unlock()
	s.agrees()
	for end := time.Now().Add(20 * time.Second); !slices.Contains(s.told(chat), "installed"); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(s.told(chat))
		}
	}
	s.restarts(func() {
		k.mu.Lock()
		k.paused = nil
		k.mu.Unlock()
		close(hold)
	})
	is := s.comes(serverapps.SetupDone)
	proves(t, is, serverapps.ListWorks, serverapps.ProvedRuns, serverapps.ProvedSignIn, serverapps.ProvedReplaced, serverapps.ProvedCopy)
	if is.Chat != chat || len(s.agent.all()) != 0 {
		t.Errorf("%+v", is)
	}
}

func (s *setupEnv) until(chat, said string) {
	s.t.Helper()
	for end := time.Now().Add(2 * time.Minute); !slices.Contains(s.told(chat), said); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			s.t.Fatal(s.told(chat))
		}
	}
}

func TestAStopHoldsPopcansNextStepsToo(t *testing.T) {
	t.Parallel()
	s, k := newOwnEnv(t, usual(nil))
	hold := make(chan struct{})
	k.paused = hold
	chat := s.press("").Chat
	s.agrees()
	select {
	case <-k.held:
	case <-time.After(time.Minute):
		t.Fatal("Popcan never signed in", s.told(chat))
	}
	s.a.Agents.Agent.Stop(t.Context(), chat)
	k.mu.Lock()
	k.paused = nil
	k.mu.Unlock()
	close(hold)
	s.until(chat, "replaced")
	time.Sleep(300 * time.Millisecond)
	if is := s.setup(); is.State != serverapps.SetupStopped || len(s.copies.Saves()) != 0 {
		t.Fatalf("it went on after the stop: %+v %q", is, s.told(chat))
	}
	if again := s.press(""); again.Chat != chat {
		t.Fatalf("%+v", again)
	}
	s.comes(serverapps.SetupDone)
}

func TestABackupThatFailsIsNoFailedInstallation(t *testing.T) {
	t.Parallel()
	s, _ := newOwnEnv(t, usual(func(said string) string {
		if strings.HasPrefix(said, "No backup of the app") {
			return use("server_app_backup", map[string]any{"try": true})
		}
		return ""
	}))
	s.copies.Fail(errors.New("no room"))
	chat := s.press("").Chat
	s.agrees()
	is := s.comes(serverapps.SetupDone)
	if told := s.told(chat); slices.Contains(told, "not-installed") || slices.Contains(told, "failed") || !slices.Contains(told, "open") {
		t.Errorf("%q", told)
	}
	proves(t, is, serverapps.ListWorks, serverapps.ProvedRuns, serverapps.ProvedPage)
	if woken := slices.DeleteFunc(s.agent.all(), func(x string) bool { return !strings.HasPrefix(x, "No backup of the app") }); len(woken) != 1 {
		t.Errorf("woken %d times", len(woken))
	}
}

func TestWithoutAnAgentABackupThatFailsIsSaidAsItIs(t *testing.T) {
	t.Parallel()
	for word, fails := range map[string]func(*serverappstest.Copier){
		"no-copy":      func(c *serverappstest.Copier) { c.Fail(errors.New("no room")) },
		"trial-failed": func(c *serverappstest.Copier) { c.Trying = func(context.Context) error { return errors.New("broken") } },
	} {
		t.Run(word, func(t *testing.T) {
			t.Parallel()
			s, _ := newOwnEnv(t, usual(nil))
			s.without()
			fails(s.copies)
			chat := s.press("").Chat
			s.agrees()
			s.comes(serverapps.SetupDone)
			if told := s.told(chat); !slices.Contains(told, word) || slices.Contains(told, "not-tried") || slices.Contains(told, "tried") {
				t.Errorf("%q", told)
			}
		})
	}
}

func TestASignInThatFailsHereIsNotReportedAsWorking(t *testing.T) {
	t.Parallel()
	s, k := newOwnEnv(t, usual(nil))
	k.tells = true
	s.press("")
	s.agrees()
	is := s.comes(serverapps.SetupDone)
	proves(t, is, serverapps.ListLeft, serverapps.ProvedSignIn)
	if slices.Contains(is.Report.Proved, serverapps.ServerAppProved{List: serverapps.ListWorks, Code: serverapps.ProvedSignIn}) {
		t.Errorf("%+v", is.Report)
	}
}

func TestARestartWhileABackupIsMadeMakesNoSecondOne(t *testing.T) {
	t.Parallel()
	s, _ := newOwnEnv(t, usual(nil))
	begun, once := make(chan struct{}), sync.Once{}
	s.copies.Saving = func(ctx context.Context) error {
		first := false
		once.Do(func() { first = true; close(begun) })
		if !first {
			return nil
		}
		<-ctx.Done()
		return ctx.Err()
	}
	chat := s.press("").Chat
	s.agrees()
	s.until(chat, "copying")
	select {
	case <-begun:
	case <-time.After(time.Minute):
		t.Fatal("no backup was begun", s.told(chat))
	}
	s.restarts(nil)
	s.comes(serverapps.SetupDone)
	made := map[string]bool{}
	for _, o := range s.copies.Saves() {
		made[o.ID] = true
	}
	delete(made, "")
	if told := s.told(chat); len(made) != 1 || slices.Index(told, "installed") != 1 || strings.Count(strings.Join(told, " "), "installed") != 1 {
		t.Errorf("%d backups, %q", len(made), told)
	}
	if len(s.agent.all()) != 0 {
		t.Error("a model was called")
	}
}

// TestWhatASetupCostsUntilThePlan prints what the first real setup is compared with: 26 calls, 511214 tokens, 191 s.
func TestWhatASetupCostsUntilThePlan(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, wish string
		own        bool
		calls      int
	}{{"checked", "", true, 0}, {"checked with a wish", "Only for my family", true, 1}, {"listed", "", false, 1}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := (*setupEnv)(nil)
			if c.own {
				s, _ = newOwnEnv(t, usual(nil))
			} else {
				s = newSetupEnv(t, usual(nil))
			}
			began := time.Now()
			s.press(c.wish)
			s.comes(serverapps.SetupWaits)
			took, asked, sent := time.Since(began), len(s.agent.all()), s.agent.size()
			calls := s.agent.used()
			s.agrees()
			s.comes(serverapps.SetupDone)
			t.Logf("until the plan: %d calls of tools, %d requests, %d bytes sent, %s; until the report: %d, %d, %d", calls, asked, sent, took.Round(time.Millisecond), s.agent.used(), len(s.agent.all()), s.agent.size())
			if calls != c.calls || sent > 120_000 {
				t.Errorf("%d calls, %d bytes", calls, sent)
			}
		})
	}
}
