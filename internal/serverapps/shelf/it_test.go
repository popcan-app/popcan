//go:build it

package shelf_test

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/packs"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

// scripts/it-shelf.sh runs this inside a machine that is made like Popcan's, with the whole server on it.

var (
	app     = flag.String("app", "", "the app to test")
	now     = flag.String("packs", "", "the folder with packs/ of this server")
	before  = flag.String("before", "", "that of the server of before, whose packs an update begins from")
	homeAt  = flag.String("first", "", "an address of this machine")
	movedAt = flag.String("second", "", "another one")
)

const (
	conf      = "/etc/conf.d/popcan"
	ownerWord = "correct horse battery staple 1"
	appWord   = "Shelf-test-0123456789"
	notTested = 75
)

// limited says that a registry gave no more images, which tells nothing about the app.
var limited bool

func TestMain(m *testing.M) {
	flag.Parse()
	code := m.Run()
	if code != 0 && limited {
		code = notTested
	}
	os.Exit(code)
}

// place is where the panel and the app are opened.
type place struct{ panel, appsPort string }

// fixed is what the settings name. An address of the home network is found out.
func (p place) fixed() string {
	if p.panel == *homeAt {
		return ""
	}
	return p.panel
}

type machine struct {
	t     *testing.T
	at    place
	panel *http.Client
	// began is what the engine had before the app came.
	began held
}

// held is what an engine keeps: the volumes nobody named and the locks that are free.
type held struct{ volumes, locks int }

func client(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	var d net.Dialer
	return &http.Client{
		Jar: jar, Timeout: 2 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{DialContext: func(ctx context.Context, network, to string) (net.Conn, error) {
			if host, port, err := net.SplitHostPort(to); err == nil && strings.HasSuffix(host, "localhost") {
				to = net.JoinHostPort("127.0.0.1", port)
			}
			return d.DialContext(ctx, network, to)
		}},
	}
}

func (m *machine) run(name string, args ...string) string {
	m.t.Helper()
	out, err := exec.CommandContext(m.t.Context(), name, args...).CombinedOutput()
	if err != nil {
		m.t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
	return string(out)
}

// open starts the server so that its panel is at this place, and signs in there.
func (m *machine) open(at place) {
	m.t.Helper()
	settings, err := os.ReadFile(conf)
	if err != nil {
		m.t.Fatal(err)
	}
	was, _, _ := bytes.Cut(settings, []byte("\n# it\n"))
	if err := os.WriteFile(conf, fmt.Appendf(was, "\n# it\nADDRESS=%s\nAPPS_PORT=%s\n", at.fixed(), at.appsPort), 0o644); err != nil {
		m.t.Fatal(err)
	}
	m.run("popcan-server")
	m.look(at)
}

// moves gives the machine another address as a router does. Nobody runs popcan-server.
func (m *machine) moves(to place) {
	m.t.Helper()
	m.run("sh", "-c", `set -eu
card="$(ip -4 route show default | sed -n 's/.* dev \([^ ]*\).*/\1/p')" way="$(ip -4 route show default | sed -n 's/^default via \([^ ]*\).*/\1/p')"
long="$(ip -4 -o addr show dev "$card" | sed -n "s|.* inet $1/\([0-9]*\) .*|\1|p")"
ip addr del "$1/$long" dev "$card"
ip addr add "$2/$long" dev "$card"
ip route replace default via "$way"`, "sh", m.at.panel, to.panel)
	m.until("the new address of the panel", 2*time.Minute, func() (bool, string) {
		b, err := os.ReadFile(conf + ".address")
		return err == nil && strings.HasPrefix(string(b), to.panel+":"), string(b)
	})
	m.look(to)
}

// look goes to the panel at this place.
func (m *machine) look(at place) {
	m.t.Helper()
	m.at, m.panel = at, client(m.t)
	var state struct{ HasOwner bool }
	m.call(http.MethodGet, "/session", nil, &state)
	if state.HasOwner {
		m.signIn()
		return
	}
	links := regexp.MustCompile(`/setup#([A-Za-z0-9_-]+)`).FindAllStringSubmatch(m.run("podman", "logs", "popcan"), -1)
	if len(links) == 0 {
		m.t.Fatal("no setup link in the log")
	}
	m.call(http.MethodPost, "/session/setup", map[string]string{"token": links[len(links)-1][1], "name": "Owner", "password": ownerWord}, nil)
	m.call(http.MethodPut, "/settings/"+serverapps.Setting, map[string]string{"value": "true"}, nil)
}

func (m *machine) signIn() {
	m.t.Helper()
	m.call(http.MethodPost, "/session/password", map[string]string{"password": ownerWord}, nil)
}

func (m *machine) ask(method, path string, in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	base := "http://" + net.JoinHostPort(m.at.panel, "8080")
	r, err := http.NewRequestWithContext(m.t.Context(), method, base+"/api/v1"+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", base)
	r.Header.Set(api.CSRFHeader, "1")
	res, err := m.panel.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err = io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		limited = limited || strings.Contains(string(b), `"`+serverapps.CodeRegistryLimit+`"`)
		return fmt.Errorf("%s %s: %d %s", method, path, res.StatusCode, b)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(b, out)
}

func (m *machine) call(method, path string, in, out any) {
	m.t.Helper()
	if err := m.ask(method, path, in, out); err != nil {
		m.t.Fatal(err)
	}
}

// until asks again while ready says no.
func (m *machine) until(what string, most time.Duration, ready func() (bool, string)) {
	m.t.Helper()
	last := ""
	for end := time.Now().Add(most); time.Now().Before(end); time.Sleep(time.Second) {
		var ok bool
		if ok, last = ready(); ok {
			return
		}
	}
	m.t.Fatalf("%s took more than %s: %s\n%s", what, most, last, m.log())
}

// job waits for the end of a job that an answer brought.
func (m *machine) job(j serverapps.ServerJob) {
	m.t.Helper()
	began := time.Now()
	m.until(string(j.Kind), 25*time.Minute, func() (bool, string) {
		if err := m.ask(http.MethodGet, "/server-jobs/"+j.ID, nil, &j); err != nil {
			return false, err.Error()
		}
		return j.Status != serverapps.JobRunning, string(j.Step) + " " + j.Code
	})
	if j.Status != serverapps.JobDone {
		limited = limited || j.Code == serverapps.CodeRegistryLimit
		m.t.Fatalf("%s: %s at %s: %s\n%s", j.Kind, j.Status, j.Step, j.Code, m.log())
	}
	m.t.Logf("%s: %s", j.Kind, time.Since(began).Round(time.Second))
}

func (m *machine) log() string {
	var l serverapps.ServerAppLog
	if err := m.ask(http.MethodGet, "/server-apps/"+*app+"/logs?most=60", nil, &l); err != nil {
		return err.Error()
	}
	out := strings.Builder{}
	for _, x := range l.Lines {
		fmt.Fprintf(&out, "%s: %s\n", x.Service, x.Text)
	}
	return out.String()
}

func (m *machine) detail() (d serverapps.ServerAppDetail) {
	m.t.Helper()
	m.call(http.MethodGet, "/server-apps/"+*app, nil, &d)
	return d
}

// visit is one browser at the app.
type visit struct {
	m     *machine
	c     *http.Client
	at    string
	words map[string]string
	// silent is a page that forbids its referrer, after which a browser sends a form as Origin: null. The door's script in a
	// page takes that back.
	silent bool
}

var forbids = regexp.MustCompile(`(?i)<meta[^>]+name="referrer"[^>]+content="(?:no-referrer|never)"`)

// enter opens the app as somebody does who is signed in to the panel.
func (m *machine) enter(words map[string]string) *visit {
	m.t.Helper()
	var d serverapps.ServerAppDetail
	m.until("the app at its address", 5*time.Minute, func() (bool, string) {
		d = m.detail()
		return d.State == serverapps.Running && d.Code == "" && strings.Contains(d.Address, m.at.panel), fmt.Sprint(d.State, " ", d.Code, " ", d.Address)
	})
	v := &visit{m: m, c: client(m.t), at: d.Address, words: maps.Clone(words)}
	v.words["address"] = d.Address
	res, _ := v.do(http.MethodGet, d.Opens, nil, "")
	to, err := url.Parse(res.Header.Get("Location"))
	if err != nil || to.Query().Get("n") == "" {
		m.t.Fatalf("the door answered %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	var in struct{ URL string }
	m.call(http.MethodPost, "/door/"+*app+"/enter", map[string]string{"nonce": to.Query().Get("n")}, &in)
	res, b := v.do(http.MethodGet, in.URL, nil, "")
	if _, page := givenBy(b); !page && res.StatusCode != http.StatusSeeOther && res.StatusCode != http.StatusFound {
		m.t.Fatalf("the way in answered %d %.300s", res.StatusCode, b)
	}
	return v
}

func (v *visit) do(method, to string, heads map[string]string, body string) (*http.Response, string) {
	v.m.t.Helper()
	r, err := http.NewRequestWithContext(v.m.t.Context(), method, to, strings.NewReader(body))
	if err != nil {
		v.m.t.Fatal(err)
	}
	r.Header.Set("Accept", "text/html,application/json;q=0.9,*/*;q=0.8")
	r.Header.Set("Origin", v.at)
	r.Header.Set("Referer", v.at+"/")
	for k, x := range heads {
		r.Header.Set(k, x)
	}
	res, err := v.c.Do(r)
	if err != nil {
		v.m.t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		v.m.t.Fatal(err)
	}
	if strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		v.silent = forbids.Match(b) && !bytes.Contains(b, []byte("/.popcan/c.js")) || res.Header.Get("Referrer-Policy") == "no-referrer"
	}
	return res, string(b)
}

// steps makes the requests of a test one after another and answers what the first wrong one was.
func (v *visit) steps(list []shelf.Request) error {
	v.m.t.Helper()
	for _, q := range list {
		path, heads, body := q.Filled(v.words)
		if q.Form != nil && v.silent {
			heads["Origin"], heads["Referer"] = "null", ""
		}
		res, b := v.do(q.Method, v.at+path, heads, body)
		if err := q.Takes(res.StatusCode, b, v.words); err != nil {
			return fmt.Errorf("%w: %.600s", err, b)
		}
	}
	return nil
}

func (v *visit) must(what string, list []shelf.Request) {
	v.m.t.Helper()
	if err := v.steps(list); err != nil {
		v.m.t.Fatalf("%s: %v\n%s", what, err, v.m.log())
	}
}

func TestITShelf(t *testing.T) {
	next, ok := packIn(t, *now)
	if !ok {
		t.Fatalf("no pack has the app %q", *app)
	}
	test, a, m := next.Test, next.App, &machine{t: t}
	was, updates := packIn(t, *before)
	if updates = updates && was.Version < next.Version && was.App.Compose != a.Compose; updates {
		a = was.App
		m.server("latest", "before")
	}
	home, moved := place{*homeAt, ""}, place{*movedAt, ""}
	if strings.Contains(a.Compose, "secure: true") {
		home, moved = place{"localhost", "8082"}, place{"localhost", "8092"}
	}
	m.open(home)
	m.call(http.MethodPost, "/packs/notice", map[string]int{"version": packs.NoticeVersion}, nil)
	var offer serverapps.ServerAppOffered
	m.call(http.MethodGet, "/server-shelf/"+a.Name, nil, &offer)
	if offer.Files.Compose != a.Compose || offer.Broken {
		t.Fatal("this server has another file on its shelf, or it is marked as broken")
	}
	for _, x := range offer.Missing {
		// A processor joins the list only after this test passed on it.
		if x != serverapps.MissingProcessor {
			t.Fatalf("this machine lacks %v", offer.Missing)
		}
	}

	m.until("the engine", time.Minute, func() (bool, string) {
		out, err := exec.CommandContext(t.Context(), "podman", "--url", appsEngine, "info").CombinedOutput()
		return err == nil, string(out)
	})
	m.began = m.holds()
	files := serverapps.ServerAppFiles{Compose: a.Compose, Answers: test.Answers}
	var c serverapps.ServerAppCheck
	m.call(http.MethodPut, "/server-apps/"+a.Name+"/draft", files, &c)
	if c.Plan == nil {
		t.Fatalf("no plan: %+v %v", c.Lines, c.Unanswered)
	}
	var done serverapps.ServerAppApplied
	m.call(http.MethodPost, "/server-apps/"+a.Name+"/apply", serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true, Secrets: test.Secrets}, &done)
	m.job(*done.Job)

	d := m.detail()
	words := map[string]string{"login": "owner", "password": appWord}
	state, made := arrangedAs(a)
	switch {
	case made:
		for _, x := range m.arranged(state).Settings {
			if x.State != serverapps.SettingDone {
				t.Fatalf("%s is %s", x.Name, x.State)
			}
		}
		words["login"], words["password"] = m.known()
	case d.Card == nil:
		t.Fatal("nothing says how to sign in")
	case d.Card.Refused:
		t.Fatal("the app refused the try Popcan made of its own sign-in")
	case d.Card.Kind == serverapps.CardPassword:
		var shown serverapps.ServerAppShown
		m.signIn()
		m.call(http.MethodPost, "/server-apps/"+a.Name+"/secrets/"+d.Card.Secret+"/show", nil, &shown)
		words["login"], words["password"] = d.Card.Login, shown.Value
	}
	v := m.enter(words)
	if !made {
		v.must("first", test.First)
	}
	v.must("sign in", test.SignIn)
	empty := m.copy()
	v.must("write", test.Write)
	v.must("read", test.Read)
	words = v.words
	still := func(when string) {
		t.Helper()
		v := m.enter(words)
		v.must(when+": sign in", test.SignIn)
		v.must(when+": read", test.Read)
		m.whole(when)
		t.Log("still there " + when)
	}

	var j serverapps.ServerJob
	m.call(http.MethodPost, "/server-apps/"+a.Name+"/restart", nil, &j)
	m.job(j)
	still("after a restart")

	since := time.Now().Unix()
	if home.panel == *homeAt {
		m.moves(moved)
	} else {
		m.open(moved)
	}
	if strings.Contains(files.Compose, "$Popcan") {
		m.until("the restart for the new address", 5*time.Minute, func() (bool, string) {
			d := m.detail()
			return d.Job != nil && d.Job.Started >= since && d.Job.Status == serverapps.JobDone, fmt.Sprint(d.State, " ", d.Code)
		})
	}
	still("at another address")

	full := m.copy()
	if !updates {
		t.Log("no earlier version with another file, so no update was tried")
	} else {
		m.server("before", "latest")
		m.run("popcan-server")
		m.look(m.at)
		still("on the next Popcan")
		if d := m.detail(); d.Files.Compose != a.Compose || d.Checked != serverapps.CheckedAsIs || !d.Newer {
			t.Fatalf("on the next Popcan it is %q, newer %v", d.Checked, d.Newer)
		}
		a = next.App
		var v serverapps.ServerAppVersions
		m.call(http.MethodGet, "/server-apps/"+a.Name+"/versions", nil, &v)
		if v.Plan == nil || v.Misfit != "" {
			t.Fatalf("no update is offered: %+v", v)
		}
		m.call(http.MethodPost, "/server-apps/"+a.Name+"/update", serverapps.ServerAppUpdate{Plan: v.Plan.Hash, Yes: true}, &j)
		m.job(j)
		if d := m.detail(); d.Files.Compose != a.Compose || d.Checked != serverapps.CheckedAsIs {
			t.Fatalf("after the update it is %q", d.Checked)
		}
		if state, arranges := arrangedAs(a); arranges {
			if made {
				m.arranged(state)
			} else {
				m.giveLogin(words["login"], words["password"], state)
			}
			made = true
		}
		still("after the update")
	}
	if (made || d.Card.Kind == serverapps.CardPassword) && test.Enter != nil {
		m.entered(test)
	}

	m.restore(empty)
	v = m.enter(words)
	v.must("after the first copy: sign in", test.SignIn)
	if v.steps(test.Read) == nil {
		t.Fatal("what was written later is there after the first copy came back")
	}
	m.restore(full)
	still("after the second copy")

	m.putAway()
	still("after it was put away")

	m.signIn()
	m.call(http.MethodDelete, "/server-apps/"+a.Name+"?data=true", nil, &j)
	m.job(j)
	if err := m.ask(http.MethodGet, "/server-apps/"+a.Name, nil, &d); err == nil {
		t.Errorf("the app is still %s", d.State)
	}
	m.nothingLeft()
}

// arrangedAs is how an app ends that Popcan sets up after the start, which then has an account of the owner already.
func arrangedAs(a shelf.App) (serverapps.OneSignInState, bool) {
	p := planOf(a)
	if p.OneSignIn != nil {
		return serverapps.OneSignInOn, true
	}
	return "", len(p.Settings) > 0
}

func packIn(t *testing.T, folder string) (shelf.Packed, bool) {
	t.Helper()
	if folder == "" {
		return shelf.Packed{}, false
	}
	all, err := shelf.FromPacks(os.DirFS(folder))
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(all, func(p shelf.Packed) bool { return p.App.Name == *app })
	if i < 0 {
		return shelf.Packed{}, false
	}
	return all[i], true
}

// server names the image popcan-server starts next.
func (m *machine) server(from, to string) {
	m.t.Helper()
	b, err := os.ReadFile(conf)
	if err != nil {
		m.t.Fatal(err)
	}
	out := regexp.MustCompile(`(?m)^(IMAGE=localhost/.*:)`+from+`$`).ReplaceAll(b, []byte("${1}"+to))
	if bytes.Equal(b, out) {
		m.t.Fatalf("the settings name no server %s", from)
	}
	if err := os.WriteFile(conf, out, 0o644); err != nil {
		m.t.Fatal(err)
	}
}

// entered opens the app from the panel and asks as its page would whether Popcan signed the owner in.
func (m *machine) entered(test shelf.Test) {
	m.t.Helper()
	m.signIn()
	v, res, _ := m.opens()
	m.t.Logf("the way in answered %d", res.StatusCode)
	var s serverapps.ServerAppSignIn
	m.call(http.MethodGet, "/server-apps/"+*app+"/signin", nil, &s)
	if s.Last != serverapps.SignInDone {
		m.t.Fatalf("Popcan did not sign the owner in: %+v\n%s", s.Last, m.log())
	}
	v.words["login"] = s.Login
	alive := test.Enter.Alive
	if alive == nil {
		m.t.Log("the owner is signed in, as the sign-in itself says")
		return
	}
	for _, name := range regexp.MustCompile(`\{([a-z]+)\}`).FindAllStringSubmatch(fmt.Sprint(alive.Path, alive.Heads, alive.Body, alive.Form), -1) {
		if v.words[name[1]] == "" {
			m.t.Logf("the owner is signed in; only the page itself knows the %s it asks with", name[1])
			return
		}
	}
	v.must("signed in by Popcan", []shelf.Request{*alive})
	m.t.Log("the owner is signed in, and the app says so")
}

// whole waits until all parts of the app have run for a while: its page answers without some of them.
func (m *machine) whole(when string) {
	m.t.Helper()
	good := 0
	m.until("the whole app "+when, 5*time.Minute, func() (bool, string) {
		d := m.detail()
		good++
		said := fmt.Sprint(d.State, " ", d.Code)
		for _, x := range d.Services {
			if x.State != run.Healthy && (x.State != run.Stopped || x.Exit != 0) {
				good, said = 0, fmt.Sprint(said, " ", x.Name, " ", x.State, " ", x.Exit)
			}
		}
		if d.State != serverapps.Running || d.Code != "" {
			good = 0
		}
		return good >= 20, said
	})
}

func (m *machine) copy() string {
	m.t.Helper()
	var j serverapps.ServerJob
	m.call(http.MethodPost, "/server-apps/"+*app+"/copies", nil, &j)
	m.job(j)
	var c serverapps.ServerAppCopies
	m.call(http.MethodGet, "/server-apps/"+*app+"/copies", nil, &c)
	if len(c.Copies) == 0 || c.Copies[0].Status != "done" {
		m.t.Fatalf("no copy: %+v", c)
	}
	return c.Copies[0].ID
}

func (m *machine) restore(id string) {
	m.t.Helper()
	m.signIn()
	var j serverapps.ServerJob
	m.call(http.MethodPost, "/server-apps/"+*app+"/restore", serverapps.ServerAppRestore{Copy: id}, &j)
	m.job(j)
}

// putAway puts the app away, looks that nothing of it is left on the machine, and brings it back.
func (m *machine) putAway() {
	m.t.Helper()
	m.signIn()
	var look serverapps.ServerAppAwayLook
	m.call(http.MethodGet, "/server-apps/"+*app+"/put-away", nil, &look)
	if look.Problem != "" || look.Broken {
		m.t.Fatalf("it cannot be put away: %+v", look)
	}
	var j serverapps.ServerJob
	m.call(http.MethodPost, "/server-apps/"+*app+"/put-away", serverapps.ServerAppPutAway{}, &j)
	m.job(j)
	m.nothingLeft()
	var all []serverapps.ServerAppAway
	m.call(http.MethodGet, "/server-apps-away", nil, &all)
	if len(all) != 1 || all[0].App != *app || !all[0].Proved || all[0].Way != "" || all[0].Taken {
		m.t.Fatalf("put away: %+v", all)
	}
	m.signIn()
	m.call(http.MethodPost, "/server-apps-away/"+all[0].ID+"/bring", serverapps.ServerAppBringAway{}, &j)
	m.job(j)
	m.call(http.MethodGet, "/server-apps-away", nil, &all)
	if len(all) != 0 {
		m.t.Fatalf("it is back and still put away: %+v", all)
	}
}

const appsEngine = "unix:///run/popcan-apps/podman.sock"

func (m *machine) holds() held {
	m.t.Helper()
	free, err := strconv.Atoi(strings.TrimSpace(m.run("podman", "--url", appsEngine, "info", "--format", "{{.Host.FreeLocks}}")))
	if err != nil {
		m.t.Fatal(err)
	}
	return held{strings.Count(m.run("podman", "--url", appsEngine, "volume", "ls", "--format", "{{.Anonymous}}"), "true"), free}
}

// nothingLeft looks at the machine itself. Shared folders stay on purpose.
func (m *machine) nothingLeft() {
	m.t.Helper()
	const home = "/var/lib/popcan-apps"
	engine := func(args ...string) string {
		return m.run("podman", append([]string{"--url", appsEngine}, args...)...)
	}
	for _, what := range []string{
		engine("ps", "-a", "--format", "{{.Names}}"),
		engine("network", "ls", "--format", "{{.Name}}"),
		engine("volume", "ls", "--format", "{{.Name}}"),
	} {
		for line := range strings.Lines(what) {
			if strings.Contains(line, *app) {
				m.t.Errorf("left: %s", line)
			}
		}
	}
	// The cache of the copies has a name and one lock, and stays. A helper may be at work just now.
	var now held
	m.until("the volumes and locks of before", time.Minute, func() (bool, string) {
		now = m.holds()
		return now.volumes <= m.began.volumes && now.locks >= m.began.locks-1, fmt.Sprintf("%+v, before %+v", now, m.began)
	})
	left, err := filepath.Glob(filepath.Join(home, "data", *app+"*"))
	if err != nil || len(left) > 0 {
		m.t.Errorf("left: %v %v", left, err)
	}
}
