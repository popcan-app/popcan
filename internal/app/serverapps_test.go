package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/admin"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/calls"
	"github.com/popcan-app/popcan/internal/config"
	appdoor "github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/door/doortest"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/people"
	"github.com/popcan-app/popcan/internal/people/peopletest"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/store"
)

const notesFile = `name: notes
services:
  web:
    image: example.org/notes:1
    environment: {KEY: $KEY}
x-popcan:
  version: 1
  web: {service: web, port: 80, open: [/feed/]}
  secrets: {KEY: {make: password}}
`

func TestWhatTheOwnerReadsAboutAnApp(t *testing.T) {
	t.Parallel()
	const trouble, ended = serverapps.NoticeTrouble, serverapps.CodeEnded
	for name, x := range map[string]struct {
		n           serverapps.Notice
		title, body string
	}{
		"its last lines":   {serverapps.Notice{Kind: trouble, Title: "Notes", Code: ended, Log: []string{"no config", "bye ” now"}}, "“Notes” needs a look", "The last it wrote:\n“no config”\n“bye ' now”"},
		"no line":          {serverapps.Notice{Kind: serverapps.NoticeJob, Job: serverapps.Install, Title: "Notes", Code: ended, Log: []string{}}, "“Notes” was not installed", "It wrote nothing before."},
		"nobody could ask": {serverapps.Notice{Kind: trouble, Title: "Notes", Code: ended}, "“Notes” needs a look", "Try again."},
		"one waits":        {serverapps.Notice{Kind: trouble, Title: "Notes", Code: serverapps.CodeMemory}, "“Notes” waits for memory", "starts by itself"},
		"several wait":     {serverapps.Notice{Kind: trouble, Code: serverapps.CodeMemory, Apps: []string{"Notes", "Wiki"}}, "2 server apps wait for memory", "“Notes”, “Wiki”"},
		"no plan":          {serverapps.Notice{Kind: trouble, Title: "Notes", Code: serverapps.CodeUnreadable}, "“Notes” needs a look", "Send its file again"},
		"a silent page":    {serverapps.Notice{Kind: trouble, Title: "Films", Code: serverapps.CodeUnhealthy, Pages: []string{"Series"}}, "“Films” needs a look", "“Series” does not answer. Most likely the fault is in that program"},
		"silent pages":     {serverapps.Notice{Kind: trouble, Title: "Films", Code: serverapps.CodeUnhealthy, Pages: []string{"Series", "Find"}}, "“Films” needs a look", "“Series”, “Find” do not answer."},
		"engine":           {serverapps.Notice{Kind: serverapps.NoticeEngine}, "cannot start", "refuses to start anything"},
		"no setup":         {serverapps.Notice{Kind: serverapps.NoticeJob, Job: serverapps.Install, Title: "Notes", Code: serverapps.CodeHost, Back: true}, "“Notes” was not installed", "popcan-main/host/setup.sh"},
		"installed":        {serverapps.Notice{Kind: serverapps.NoticeReady, Title: "Notes"}, "“Notes” is ready", "You find it in Apps"},
		"no sign-in":       {serverapps.Notice{Kind: serverapps.NoticeReady, Title: "Notes", Refused: true}, "own try of its sign-in did not work", "when the app lets you in, all is well"},
		"another address":  {serverapps.Notice{Kind: serverapps.NoticeMoved, Apps: []string{"Notes"}}, "address of your server apps changed", "“Notes”"},
		"no one sign-in":   {serverapps.Notice{Kind: serverapps.NoticeSignIn, Title: "Notes"}, "Popcan’s sign-in does not work in server app “Notes”", "Until it does, only you get in, with your password. Open the page of the app in Popcan and try again."},
		"not arranged":     {serverapps.Notice{Kind: serverapps.NoticeJob, Job: serverapps.Arrange, Title: "Notes", Code: serverapps.CodeNotBuilt}, "Server app “Notes” was not set up", "This version of Popcan cannot do this yet. Nothing was changed."},
		"put away":         {serverapps.Notice{Kind: serverapps.NoticeJob, Job: serverapps.PutAway, Title: "Notes", Code: serverapps.CodeDisk, Back: true}, "“Notes” was not put away", "It is again as it was before. The server's disk is nearly full."},
		"away ends":        {serverapps.Notice{Kind: serverapps.NoticeAwayEnds, Title: "Notes", Until: 1_800_000_000}, "“Notes” is deleted for good soon", "On 15 January 2027 Popcan deletes"},
		"no copy":          {serverapps.Notice{Kind: serverapps.NoticeJob, Job: serverapps.Copy, Title: "Notes", Code: serverapps.CodeCopy}, "“Notes” was not copied", "The app and its data are as they were."},
	} {
		if title, body := serverAppNotice(x.n, ""); !strings.Contains(title, x.title) || !strings.Contains(body, x.body) {
			t.Errorf("%s: %q %q", name, title, body)
		}
	}
}

func TestTheInboxAndThePanelSayTheSame(t *testing.T) {
	t.Parallel()
	panel, err := os.ReadFile("../../web/vendor/translations/locales/en.ts")
	if err != nil {
		t.Fatal(err)
	}
	same := func(key, says string) {
		t.Helper()
		b, err := json.Marshal(says)
		if err != nil {
			t.Fatal(err)
		}
		if !regexp.MustCompile(`"serverapps\.` + regexp.QuoteMeta(key) + `":\s*` + regexp.QuoteMeta(string(b))).Match(panel) {
			t.Errorf("the panel has other words for %s than %q", key, says)
		}
	}
	for code, says := range serverapps.Troubles {
		same("why."+regexp.MustCompile(`-.`).ReplaceAllStringFunc(code, func(s string) string { return strings.ToUpper(s[1:]) }), says)
	}
	same("card.refusedText", serverAppRefused)
	same("card.address", serverAppAddress)
	same("why.noCopy", serverAppNoCopy)
}

// TestAServerAppFromItsFileToAVisitor goes the whole way through the server's own ports. Only the engine, the registry
// and the pipe are made up.
func TestAServerAppFromItsFileToAVisitor(t *testing.T) {
	t.Parallel()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "the app\n")
		if r.URL.Path == "/live" {
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
		}
	}))
	defer page.Close()
	fake := runtest.NewFake(time.Now)
	d := openDoor(t, func(a *App) {
		a.serverSide.ground = &serverAppGround{
			runtimes: serverappstest.Runtimes{"": fake}, digests: &serverappstest.Digests{},
			dialer: doortest.Dialer{"notes/web:80": strings.TrimPrefix(page.URL, "http://")},
		}
	})
	d.at(t, withAppsPort(ports("0.0.0.0:8080", "0.0.0.0:8081"), "0.0.0.0:8085"), "localhost:8080")
	const panel, at = "http://localhost:8080", "http://notes.apps.localhost:8085"
	call := func(method, path, body string, who *http.Cookie, want int, into any) *http.Response {
		t.Helper()
		var cookies []*http.Cookie
		if who != nil {
			cookies = append(cookies, who)
		}
		res := d.ask(method, panel+"/api/v1"+path, body, map[string]string{api.CSRFHeader: "1", "Content-Type": "application/json"}, cookies...)
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("%s %s: %d, want %d: %s", method, path, res.StatusCode, want, b)
		}
		if into != nil {
			if err := json.Unmarshal(b, into); err != nil {
				t.Fatal(err)
			}
		}
		return res
	}
	ended := func(j *serverapps.ServerJob, owner *http.Cookie) {
		t.Helper()
		for end := time.Now().Add(30 * time.Second); j.Status == serverapps.JobRunning && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			call(http.MethodGet, "/server-jobs/"+j.ID, "", owner, http.StatusOK, j)
		}
		if j.Status != serverapps.JobDone {
			t.Fatalf("%+v", j)
		}
	}
	file, err := json.Marshal(serverapps.ServerAppFiles{Compose: notesFile})
	if err != nil {
		t.Fatal(err)
	}
	owner := d.setUp(panel, nil).Cookies()[0]
	call(http.MethodPut, "/server-apps/notes/draft", string(file), owner, http.StatusConflict, nil)
	d.turn(t, "true")

	var c serverapps.ServerAppCheck
	call(http.MethodPut, "/server-apps/notes/draft", string(file), owner, http.StatusOK, &c)
	if c.Plan == nil || !c.Plan.NeedsMe || len(c.Plan.Wishes) != 1 {
		t.Fatalf("%+v", c)
	}
	call(http.MethodPost, "/server-apps/notes/apply", `{"plan":"`+c.Plan.Hash+`"}`, owner, http.StatusConflict, nil)
	var done serverapps.ServerAppApplied
	call(http.MethodPost, "/server-apps/notes/apply", `{"plan":"`+c.Plan.Hash+`","yes":true}`, owner, http.StatusOK, &done)
	ended(done.Job, owner)
	var is serverapps.ServerAppDetail
	call(http.MethodGet, "/server-apps/notes", "", owner, http.StatusOK, &is)
	if is.State != serverapps.Running || is.Address != at || is.Files.Compose != notesFile {
		t.Fatalf("%+v", is)
	}

	var inv people.PersonInvitation
	call(http.MethodPost, "/people", `{"name":"Mara","apps":["notes"]}`, owner, http.StatusOK, &inv)
	var ceremony people.PersonCeremony
	call(http.MethodPost, "/me/invitation/begin", `{"token":"`+inv.Token+`"}`, nil, http.StatusOK, &ceremony)
	key := peopletest.NewKey(t)
	made := key.Make(t, auth.RP{ID: "localhost", Origin: panel}, ceremony.Options)
	mara := call(http.MethodPost, "/me/invitation/finish", `{"ceremony":"`+ceremony.Ceremony+`","response":`+string(made)+`}`, nil, http.StatusOK, nil).Cookies()[0]
	call(http.MethodPut, "/people/"+inv.Person.ID+"/logins/notes", `{"login":"mara","password":"hers"}`, owner, http.StatusNoContent, nil)
	hers := func() []people.MyApp {
		t.Helper()
		var out []people.MyApp
		call(http.MethodGet, "/me/apps", "", mara, http.StatusOK, &out)
		return out
	}
	if my := hers(); len(my) != 1 || !my[0].Works || !my[0].Login || my[0].Address != at {
		t.Fatalf("%+v", my)
	}

	port := httptest.NewServer(d.a.AppsHandler())
	defer port.Close()
	visit := func(path string, cookies ...*http.Cookie) *http.Response {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, port.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Host = "notes.apps.localhost:8085"
		r.Header.Set("Sec-Fetch-Mode", "navigate")
		for _, c := range cookies {
			r.AddCookie(c)
		}
		res, err := http.DefaultTransport.RoundTrip(r)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = res.Body.Close() })
		return res
	}
	enter := func(who *http.Cookie, want int) *http.Cookie {
		t.Helper()
		res := visit("/live")
		nonce := res.Cookies()[0]
		hash, ok := strings.CutPrefix(res.Header.Get("Location"), panel+"/open/notes?n=")
		if !ok {
			t.Fatal(res.StatusCode, res.Header)
		}
		var to struct{ URL string }
		call(http.MethodPost, "/door/notes/enter", `{"nonce":"`+hash+`"}`, who, want, &to)
		if want != http.StatusOK {
			return nil
		}
		res = visit(strings.TrimPrefix(to.URL, at), nonce)
		for _, c := range res.Cookies() {
			if c.Name == "popcan_door" {
				return c
			}
		}
		t.Fatal(res.StatusCode, res.Header)
		return nil
	}
	pass, owners := enter(mara, http.StatusOK), enter(owner, http.StatusOK)
	live, his := visit("/live", pass), visit("/live", owners)
	open := bufio.NewReader(live.Body)
	if line, err := open.ReadString('\n'); line != "the app\n" {
		t.Fatal(live.StatusCode, line, err)
	}
	still := bufio.NewReader(his.Body)
	if line, err := still.ReadString('\n'); line != "the app\n" {
		t.Fatal(his.StatusCode, line, err)
	}

	before := time.Now()
	call(http.MethodPut, "/people/"+inv.Person.ID+"/apps", `{"apps":[]}`, owner, http.StatusOK, nil)
	if _, err := open.ReadByte(); err == nil || time.Since(before) > 20*time.Second {
		t.Fatal("what was open went on after the right was taken away", err)
	}
	if res := visit("/", pass); res.StatusCode != http.StatusForbidden {
		t.Fatal("the app opens without the right", res.StatusCode)
	}
	enter(mara, http.StatusForbidden)
	if my := hers(); len(my) != 0 {
		t.Fatalf("%+v", my)
	}
	if res := visit("/", owners); res.StatusCode != http.StatusOK {
		t.Fatal("the owner lost the app too", res.StatusCode)
	}

	var gone serverapps.ServerJob
	call(http.MethodDelete, "/server-apps/notes?data=true", "", owner, http.StatusOK, &gone)
	ended(&gone, owner)
	call(http.MethodGet, "/server-apps/notes", "", owner, http.StatusNotFound, nil)
	if res := visit("/", owners); res.StatusCode != http.StatusMisdirectedRequest {
		t.Fatal("a removed app has a name", res.StatusCode)
	}
	if _, err := (serverFiles{d.a.Agents.Skills}).Get(t.Context(), "notes", ""); err == nil {
		t.Fatal("the files of a removed app are still here")
	}
	if n := d.a.Surfaces.Stash.Count(t.Context()); n != 0 {
		t.Fatalf("%d entries are left in Stash", n)
	}
}

func TestTheEngineIsAskedForOnlyWhileServerAppsAreOn(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	wish := func() string {
		b, _ := os.ReadFile(filepath.Join(wishesDir(d.a.Config), "apps"))
		return string(b)
	}
	until := func(want string) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); wish() != want; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("root is told %q, want %q", wish(), want)
			}
		}
	}
	e := d.a.serverSide.engine
	serve := func() (stop func()) {
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); e.run(ctx) }()
		return func() { cancel(); <-done }
	}
	stop := serve()
	stop()
	if files, _ := os.ReadDir(d.a.Config.DataDir); wish() != "" || e.runtime() != nil {
		t.Fatal("something is there while the part is off", files)
	}
	if _, err := e.Dial(t.Context(), "notes", "web", 80); !errors.Is(err, appdoor.ErrAway) {
		t.Fatal(err)
	}
	stop = serve()
	d.turn(t, "true")
	until("on\n")
	d.turn(t, "false")
	until("off\n")
	d.turn(t, "true")
	until("on\n")
	if err := d.a.Settings.Set(t.Context(), calls.KeyPublic, "198.51.100.7"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(wishesDir(d.a.Config), "addresses")); strings.TrimSpace(string(b)) != "198.51.100.7" {
		t.Fatalf("root is told of %q", b)
	}
	stop()
	if wish() != "on\n" {
		t.Fatal("the apps stop with the server")
	}
	d.turn(t, "false")
	stop = serve()
	until("off\n")
	d.turn(t, "true")
	until("on\n")
	old := &oldApps{}
	e.mu.Lock()
	e.open = func(context.Context) (appsEraser, error) { return old, nil }
	e.mu.Unlock()
	fill(t, d.a.Config.DataDir, []string{"popcan.db"})
	if err := d.a.Surfaces.Admin.Reset(t.Context(), admin.ResetPhrase); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(20 * time.Second); old.tries.Load() < 2 && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
	}
	until("off\n")
	stop()
}

type heard struct {
	words string
	once  sync.Once
	yes   chan struct{}
}

func (h *heard) Write(b []byte) (int, error) {
	if strings.Contains(string(b), h.words) {
		h.once.Do(func() { close(h.yes) })
	}
	return len(b), nil
}

func TestTurningOffEndsTheAppsAlsoWithoutARuntime(t *testing.T) {
	t.Parallel()
	failed := &heard{words: "the engine for server apps cannot be used", yes: make(chan struct{})}
	a, err := Build(t.Context(), config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", slog.New(slog.NewTextHandler(failed, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := os.WriteFile(machineDir(a.Config), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); a.serverSide.engine.run(ctx) }()
	defer func() { cancel(); <-done }()
	if err := a.Settings.Set(t.Context(), serverapps.Setting, "true"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-failed.yes:
	case <-time.After(20 * time.Second):
		t.Fatal("the test needs a runtime that cannot be made")
	}
	if err := a.Settings.Set(t.Context(), serverapps.Setting, "false"); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		b, _ := os.ReadFile(filepath.Join(wishesDir(a.Config), "apps"))
		if string(b) == "off\n" {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("root is still told %q", b)
		}
	}
}

func TestTheOwnerHearsAboutServerApps(t *testing.T) {
	t.Parallel()
	a, err := Build(t.Context(), config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for _, x := range []struct {
		n    serverapps.Notice
		want string
	}{
		{serverapps.Notice{App: "notes", Title: "Notes", Kind: serverapps.NoticeAsks, By: "Claude"}, "“Claude” asks to install or change the server app “Notes”"},
		{serverapps.Notice{App: "notes", Title: "Notes", Kind: serverapps.NoticeTrouble, Code: serverapps.CodeLimit}, "Server app “Notes” needs a look"},
		{serverapps.Notice{App: "notes", Title: "Notes", Kind: serverapps.NoticeJob, Job: serverapps.Change, Back: true}, "Server app “Notes” was not changed"},
		{serverapps.Notice{Kind: serverapps.NoticeAway}, "The machine of your server apps does not answer"},
	} {
		a.tellServerApp(t.Context(), x.n)
		items, _, err := a.Surfaces.Inbox.List(t.Context(), inbox.FilterAll, "", 10)
		if err != nil {
			t.Fatal(err)
		}
		heard := false
		for _, it := range items {
			heard = heard || it.Title == x.want
		}
		if !heard {
			t.Errorf("not told: %s", x.want)
		}
	}
}

func TestAPlanLeavesTheOwnersAnswersAsTheyAreWritten(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t, func(*App) {})
	files, own := serverFiles{e.a.Agents.Skills}, `{"B":"2","A":"<1>"}`
	compose := "name: notes\nservices: {web: {image: example.org/notes:1}}\n"
	tree, err := e.a.Agents.Skills.PutServerFiles(t.Context(), "notes", map[string]string{"compose.yaml": compose, "answers.json": own}, nil, "Owner")
	if err != nil {
		t.Fatal(err)
	}
	f, err := files.Get(t.Context(), "notes", "")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := files.Put(t.Context(), "notes", f, serverapps.By{Owner: true}); err != nil || again != tree {
		t.Fatal("the same answers made another version", again, err)
	}
}

func TestWhatServerAppsNeedIsTriedAgain(t *testing.T) {
	t.Parallel()
	taken, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = taken.Close() }()
	portSaid := &heard{words: "the port for server apps did not open", yes: make(chan struct{})}
	_, port, _ := net.SplitHostPort(taken.Addr().String())
	n, _ := strconv.Atoi(port)
	cfg := config.Config{DataDir: t.TempDir(), Listen: "127.0.0.1:" + strconv.Itoa(n-2)}
	a, err := Build(t.Context(), cfg, ":memory:", slog.New(slog.NewTextHandler(portSaid, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.serverSide.retry = 5 * time.Millisecond
	for _, blocked := range []string{machineDir(a.Config), wishesDir(a.Config)} {
		if err := os.WriteFile(blocked, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.Settings.Set(t.Context(), serverapps.Setting, "true"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	var works sync.WaitGroup
	defer func() { cancel(); works.Wait() }()
	e := a.serverSide.engine
	works.Go(func() { e.run(ctx) })
	works.Go(func() { a.openAppsPort(ctx) })
	select {
	case <-portSaid.yes:
	case <-time.After(20 * time.Second):
		t.Fatal("the test needs a port that is taken")
	}
	_ = taken.Close()
	for _, blocked := range []string{machineDir(a.Config), wishesDir(a.Config)} {
		if err := os.Remove(blocked); err != nil {
			t.Fatal(err)
		}
	}
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		wish, _ := os.ReadFile(filepath.Join(wishesDir(a.Config), "apps"))
		c, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", taken.Addr().String())
		if err == nil {
			_ = c.Close()
		}
		if err == nil && string(wish) == "on\n" && e.runtime() != nil {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("root is told %q, the port says %v, a runtime is there: %v", wish, err, e.runtime() != nil)
		}
	}
}

func TestTheEngineIsStoppedBeforeItStartsAgain(t *testing.T) {
	t.Parallel()
	a := newSendEnv(t).a
	a.serverSide.retry = 5 * time.Millisecond
	if err := a.Settings.Set(t.Context(), serverapps.Setting, "true"); err != nil {
		t.Fatal(err)
	}
	e, wish := a.serverSide.engine, func() string {
		b, _ := os.ReadFile(filepath.Join(wishesDir(a.Config), "apps"))
		return string(b)
	}
	looks := 0
	e.restart(t.Context(), func() bool {
		if looks++; wish() != "off\n" {
			t.Errorf("look %d: root is told %q", looks, wish())
		}
		return looks < 3
	})
	if wish() != "on\n" || looks != 3 {
		t.Errorf("%q after %d looks", wish(), looks)
	}
	if e.again(t.Context(), "m1") == nil {
		t.Error("the engine of another machine was restarted here")
	}
}

func TestAnOldOrderDoesNotRestartTheEngineThatRunsNow(t *testing.T) {
	t.Parallel()
	a := newSendEnv(t).a
	a.serverSide.retry = 5 * time.Millisecond
	e := a.serverSide.engine
	if err := e.again(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		e.serve(ctx)
	}()
	for end := time.Now().Add(20 * time.Second); len(e.restarts) > 0; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the order stays")
		}
	}
	stop()
	<-ended
	if _, err := os.Stat(filepath.Join(wishesDir(a.Config), "apps")); !errors.Is(err, os.ErrNotExist) {
		t.Error("root was told to end the engine", err)
	}
}
