//go:build it

package shelf_test

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/packs"
	"github.com/popcan-app/popcan/internal/people"
	"github.com/popcan-app/popcan/internal/people/peopletest"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// insides are what a test has to know of an app to look at it from the inside.
type insides struct {
	// again gives the word token to a browser that has only the cookies of the app, where one is asked with.
	again []shelf.Request
	users shelf.Request
	// roll lists the accounts where a program of the app knows them, in place of users.
	roll func(s *scene) string
	// people reads the accounts out of the answer to users.
	people func(body string) ([]inside, error)
	// things are what the settings make. hidden says that only the owner sees them.
	things func(s *scene, v *visit) ([]string, error)
	wanted []string
	hidden bool
	// hand is the login of an account the owner makes by hand with the words login and password: admin is an administrator,
	// member somebody of the family.
	hand          string
	admin, member act
	// had is what the owner set up before Popcan did, mine something of their own that is called mineIs.
	had, mine act
	mineIs    string
	// signIn is what the app keeps about its sign-ins. foreign sets one of somebody else up, label changes a text, off
	// switches that of Popcan off.
	signIn              func(s *scene, v *visit) string
	foreign, label, off act
	labelIs             []string
	// gone takes the foreign one away where switching it off is not enough. override has it in place of foreign for an app
	// that is told of its sign-in by variables alone.
	gone     act
	override string
	// cutOff keeps the app from fetching what it needs for the sign-in, and online lets it again.
	cutOff, online act
	// family is what somebody has to be able to do in the app of the owner.
	family act
	// basic is for an app that gives a token only a few times in a minute: its requests have the word basic in place of it.
	basic bool
	// refuses is what the app says itself when it cannot ask Popcan. Without it the door has to end the circle.
	refuses string
	// live is a connection that stays open.
	live string

	// The rest is for apps where Popcan makes the accounts. who keeps the word who in place of the step of the file, and token
	// is the cookie or the key of the storage that has the word token.
	who   shelf.Request
	token string
	// tokenIs finds the word token where the storage keeps more than that under one key.
	tokenIs string
	// pages is for an app whose token opens none of its pages, so the owner signs in there too.
	pages bool
	// remove deletes an account by who.
	remove act
	// private is a page where the owner sees what the pack writes, which is the text privateIs, and the others do not.
	private   shelf.Request
	privateIs string
	// stream is an answer that does not end.
	stream shelf.Request
	// changes gives the owner the password {new}. renames gives somebody the name of the owner, which an app may allow.
	changes act
	renames shelf.Request
	// may are requests an ordinary person can send, mayNot those they cannot.
	may, mayNot []shelf.Request
	// rests is how long an app needs that counts sign-ins until it takes the next ones.
	rests time.Duration
}

// act is something the owner does in the app.
type act func(s *scene, v *visit)

type inside struct {
	ID, Name string
	Admin    bool
}

func sends(all ...shelf.Request) act {
	return func(s *scene, v *visit) {
		s.t.Helper()
		v.must("something the owner does", all)
	}
}

func says(q shelf.Request) func(*scene, *visit) string {
	return func(s *scene, v *visit) string {
		s.t.Helper()
		return v.body(q)
	}
}

func lists(q shelf.Request, names func(body string) ([]string, error)) func(*scene, *visit) ([]string, error) {
	return func(s *scene, v *visit) ([]string, error) {
		s.t.Helper()
		return names(v.body(q))
	}
}

var errDoor = errors.New("the door does not let this one through")

// guest is a person the owner lets in, with a browser at the panel and a passkey.
type guest struct {
	id, name string
	panel    *http.Client
	at       place
	key      *peopletest.Key
}

// scene is a machine with one app that has its sign-in from Popcan.
type scene struct {
	*machine
	next shelf.Packed
	plan spec.Plan
	in   insides
	how  spec.OneSignIn
	who  shelf.Request
	// password and login are how the owner gets into the app without Popcan.
	login, password string
	// owner is the id the app gave the owner, theirs those of the others.
	owner  string
	theirs map[string]string
	// set says that Popcan had set up the version before, so it knows the login of the owner.
	set bool
}

func newScene(t *testing.T, way spec.SignInWay) *scene {
	t.Helper()
	next, ok := packIn(t, *now)
	if !ok {
		t.Fatalf("no pack has the app %q", *app)
	}
	in, ok := inApps[*app]
	if !ok {
		t.Fatalf("this test does not know %q from the inside", *app)
	}
	in.hand = cmp.Or(in.hand, "maria")
	p := planOf(next.App)
	if p.OneSignIn == nil || p.OneSignIn.Way != way {
		t.Fatal("the file has no sign-in with Popcan of this way")
	}
	who := in.who
	if way == spec.WayOIDC {
		who = request(*p.OneSignIn.Who)
	}
	return &scene{machine: &machine{t: t}, next: next, plan: p, in: in, how: *p.OneSignIn, who: who, theirs: map[string]string{}}
}

func planOf(a shelf.App) spec.Plan {
	p, _ := compose.Read(compose.Files{Compose: []byte(a.Compose)}, compose.Vars{PUID: "1000", PGID: "1000", TZ: "UTC"})
	return p
}

func (s *scene) begin(at place) {
	s.t.Helper()
	s.open(at)
	s.call(http.MethodPost, "/packs/notice", map[string]int{"version": packs.NoticeVersion}, nil)
	s.call(http.MethodPut, "/settings/server.timeZone", map[string]string{"value": zone}, nil)
	s.until("the engine", time.Minute, func() (bool, string) {
		out, err := exec.CommandContext(s.t.Context(), "podman", "--url", appsEngine, "info").CombinedOutput()
		return err == nil, string(out)
	})
}

// recipe is how Popcan signs somebody in by their password.
func (s *scene) recipe() []shelf.Request {
	if e := s.next.Test.Enter; len(e.Steps) > 0 {
		return e.Steps
	}
	return s.next.Test.SignIn
}

// wordsFor are those a sign-in by password asks with.
func wordsFor(login, password string) map[string]string {
	return map[string]string{"login": login, "password": password, "device": "of-the-test", "now": "1"}
}

// makes says that the first account comes with the app and not from whoever signs up first.
func (s *scene) makes() bool { return s.plan.Admin != nil || s.set }

// installOld is the version before on the server of before, with an account the owner made themselves where the app has none.
func (s *scene) installOld() *visit {
	s.t.Helper()
	was, ok := packIn(s.t, *before)
	if !ok {
		s.t.Fatal("this needs the version before")
	}
	s.server("latest", "before")
	s.begin(place{"localhost", "8082"})
	s.install(was, nil)
	state, set := arrangedAs(planOf(was.App))
	if s.set = set; set {
		s.arranged(state)
		s.login, s.password = s.known()
	} else if s.makes() {
		card := s.detail().Card
		s.login, s.password = card.Login, s.secret(card.Secret)
	} else {
		s.login, s.password = loginOf(s.next.Test, "jo"), appWord
	}
	v := s.enter(wordsFor(s.login, s.password))
	if !s.makes() {
		v.must("first", s.next.Test.First)
	}
	v.must("sign in", s.next.Test.SignIn)
	if s.in.pages {
		v.must("sign in to the pages", s.recipe())
	}
	v.words["basic"] = base64.StdEncoding.EncodeToString([]byte(s.login + ":" + s.password))
	return v
}

func (s *scene) update() {
	s.t.Helper()
	var v serverapps.ServerAppVersions
	s.until("the offer of the new version", 5*time.Minute, func() (bool, string) {
		err := s.ask(http.MethodGet, "/server-apps/"+*app+"/versions", nil, &v)
		return err == nil && v.Plan != nil && v.Misfit == "", fmt.Sprintf("%v %+v", err, v)
	})
	if !v.Plan.NeedsMe {
		s.t.Error("the first sign-in with Popcan would come without the owner")
	}
	s.signIn()
	var j serverapps.ServerJob
	s.call(http.MethodPost, "/server-apps/"+*app+"/update", serverapps.ServerAppUpdate{Plan: v.Plan.Hash, Yes: true}, &j)
	s.job(j)
}

// arranged waits until nothing is left to do and the sign-in is as wanted.
func (m *machine) arranged(want ...serverapps.OneSignInState) (is serverapps.ServerAppOneSignIn) {
	m.t.Helper()
	m.until(fmt.Sprintf("the sign-in with Popcan to be %v", want), 5*time.Minute, func() (bool, string) {
		d := m.detail()
		if d.OneSignIn == nil {
			return false, "nothing is said about it"
		}
		is = *d.OneSignIn
		busy := d.Job != nil && d.Job.Status == serverapps.JobRunning
		open := slices.ContainsFunc(is.Settings, func(x serverapps.ServerAppSetting) bool {
			return x.State == serverapps.SettingWanted || x.State == serverapps.SettingBegun
		})
		return !busy && !open && slices.Contains(want, is.State), fmt.Sprintf("%+v, busy %v", is, busy)
	})
	return is
}

func (s *scene) settingsAre(want serverapps.ServerAppSettingState, code string) {
	s.t.Helper()
	d := s.detail()
	if d.OneSignIn == nil || len(d.OneSignIn.Settings) != len(s.plan.Settings) || d.OneSignIn.Code != code {
		s.t.Fatalf("%+v", d.OneSignIn)
	}
	for _, x := range d.OneSignIn.Settings {
		if x.State != want {
			s.t.Errorf("%s: %s, not %s", x.Name, x.State, want)
		}
	}
}

func (s *scene) arrange(anew bool, want serverapps.OneSignInState) {
	s.t.Helper()
	var j serverapps.ServerJob
	s.until("the app to be free", 5*time.Minute, func() (bool, string) {
		err := s.ask(http.MethodPost, "/server-apps/"+*app+"/arrange", serverapps.ServerAppArrange{Anew: anew}, &j)
		if err != nil && !strings.Contains(err.Error(), `"busy"`) {
			s.t.Fatal(err)
		}
		return err == nil, fmt.Sprint(err)
	})
	s.job(j)
	s.arranged(want)
}

// with asks the panel as somebody else.
func (m *machine) with(c *http.Client, do func() error) error {
	was := m.panel
	m.panel = c
	defer func() { m.panel = was }()
	return do()
}

func (m *machine) rp() auth.RP {
	return auth.RP{ID: m.at.panel, Origin: "http://" + net.JoinHostPort(m.at.panel, "8080")}
}

// invite lets a person into the app. No browser makes a passkey at a bare address, so this wants a name.
func (s *scene) invite(name string) *guest {
	s.t.Helper()
	s.signIn()
	var in people.PersonInvitation
	s.call(http.MethodPost, "/people", map[string]any{"name": name, "apps": []string{*app}}, &in)
	g := &guest{id: in.Person.ID, name: name, panel: client(s.t), at: s.at, key: peopletest.NewKey(s.t)}
	s.comes(g, "/me/invitation", people.PersonInviteToken{Token: in.Token})
	return g
}

func (s *scene) comes(g *guest, path string, begin any) {
	s.t.Helper()
	err := s.with(g.panel, func() error {
		var c people.PersonCeremony
		if err := s.ask(http.MethodPost, path+"/begin", begin, &c); err != nil {
			return err
		}
		answer := g.key.Make
		if begin == nil {
			answer = g.key.Sign
		}
		return s.ask(http.MethodPost, path+"/finish", people.PersonCeremonyEnd{Ceremony: c.Ceremony, Response: answer(s.t, s.rp(), c.Options)}, nil)
	})
	if err != nil {
		s.t.Fatalf("%s does not get into the panel: %v", g.name, err)
	}
}

// follow gives the browser of a person the session it had at the place before.
func (s *scene) follow(g *guest) {
	s.t.Helper()
	of := func(p place) *url.URL {
		return &url.URL{Scheme: "http", Host: net.JoinHostPort(p.panel, "8080"), Path: "/"}
	}
	if g.at.panel != s.at.panel {
		g.panel.Jar.SetCookies(of(s.at), g.panel.Jar.Cookies(of(g.at)))
	}
	g.at = s.at
}

func (s *scene) may(g *guest, apps ...string) {
	s.t.Helper()
	s.call(http.MethodPut, "/people/"+g.id+"/apps", map[string][]string{"apps": append([]string{}, apps...)}, nil)
}

var gives = regexp.MustCompile(`<script data-give="([^"]*)"`)

type given struct {
	Who, To string
	Store   map[string]string
}

func givenBy(body string) (g given, ok bool) {
	found := gives.FindStringSubmatch(body)
	return g, found != nil && json.Unmarshal([]byte(html.UnescapeString(found[1])), &g) == nil
}

// browse opens an address of the app as a browser does and takes the ways of the door, until the app answers or the door
// sends the browser back to it. who has the session of the panel.
func (v *visit) browse(who *http.Client, to string) (*http.Response, string, error) {
	v.m.t.Helper()
	panel := "http://" + net.JoinHostPort(v.m.at.panel, "8080") + serverapps.OpenPath("", "")
	for range 8 {
		asked := to
		res, b := v.do(http.MethodGet, to, nil, "")
		loc := res.Header.Get("Location")
		g, page := givenBy(b)
		switch {
		case strings.HasPrefix(loc, panel):
			at, err := url.Parse(loc)
			if err != nil {
				return nil, "", err
			}
			var in struct{ URL string }
			if err := v.m.with(who, func() error {
				return v.m.ask(http.MethodPost, "/door/"+*app+"/enter", map[string]string{"nonce": at.Query().Get("n")}, &in)
			}); err != nil {
				return res, b, errors.Join(errDoor, err)
			}
			to = in.URL
		case page:
			v.words["popcan who"] = g.Who
			to = v.at + strings.TrimPrefix(g.To, v.at)
		case strings.HasPrefix(asked, v.at+"/.popcan/in?") && loc != "":
			to = loc
		default:
			return res, b, nil
		}
	}
	return nil, "", fmt.Errorf("%w: it goes round and round", errDoor)
}

func (m *machine) fresh() *visit {
	m.t.Helper()
	at := m.detail().Address
	return &visit{m: m, c: client(m.t), at: at, words: map[string]string{"address": at}}
}

func request(s spec.Step) shelf.Request {
	return shelf.Request{Method: s.Method, Path: s.Path, Heads: s.Heads, Body: s.Body, Form: s.Form, Status: s.Status, Has: s.Has, Keep: s.Keep}
}

// round takes the steps of the file as the page of the app does, and asks the door over HTTP. With stop it ends with the
// answer of Popcan, before the app has it.
func (s *scene) round(v *visit, who *http.Client, stop bool) error {
	s.t.Helper()
	fill := func(text string) string { path, _, _ := shelf.Request{Path: text}.Filled(v.words); return path }
	if s.how.Round[0].Method != http.MethodGet {
		if _, _, err := v.browse(who, v.at+"/"); err != nil {
			return err
		}
	}
	for _, x := range s.how.Round {
		switch {
		case x.Popcan != "":
			to := fill(x.Popcan)
			if !strings.HasPrefix(to, v.at+"/.popcan/signin?") {
				return fmt.Errorf("the app sends people to %.80s", to)
			}
			res, b, err := v.browse(who, to)
			if err != nil {
				return err
			}
			back, err := url.Parse(res.Header.Get("Location"))
			if err != nil || back.Query().Get("code") == "" {
				return fmt.Errorf("%w: %d %s", errDoor, res.StatusCode, b)
			}
			if !strings.HasPrefix(back.String(), v.at+"/") {
				return fmt.Errorf("the app wants people back at %s, not at %s", back.Host, v.at)
			}
			maps.Copy(v.words, map[string]string{"back": back.String(), "backpath": back.RequestURI(), "query": back.RawQuery, "code": back.Query().Get("code"), "state": back.Query().Get("state")})
			if stop {
				return nil
			}
		case x.From != "":
			for name, is := range x.Keep {
				found := regexp.MustCompile(is).FindStringSubmatch(v.words[x.From])
				if len(found) < 2 {
					return fmt.Errorf("no %s after the sign-in: %.200s", name, v.words[x.From])
				}
				v.words[name] = found[1]
			}
		default:
			q := request(x)
			path, heads, body := q.Filled(v.words)
			res, b := (*http.Response)(nil), ""
			if q.Method == http.MethodGet && len(heads) == 0 {
				var err error
				if res, b, err = v.browse(who, v.at+path); err != nil {
					return err
				}
			} else {
				res, b = v.do(q.Method, v.at+path, heads, body)
			}
			if err := q.Takes(res.StatusCode, b, v.words); err != nil {
				return fmt.Errorf("%w: %.300s", err, b)
			}
			if x.Leads != "" {
				v.words[x.Leads] = res.Header.Get("Location")
			}
		}
	}
	return nil
}

// is asks the app who is signed in.
func (s *scene) is(v *visit) string {
	s.t.Helper()
	v.must("who is signed in", []shelf.Request{s.who})
	return s.whoIn(v)
}

func (v *visit) body(q shelf.Request) string {
	v.m.t.Helper()
	path, heads, body := q.Filled(v.words)
	res, b := v.do(q.Method, v.at+path, heads, body)
	if res.StatusCode != q.Status {
		v.m.t.Fatalf("%s %s: %d %.300s", q.Method, q.Path, res.StatusCode, b)
	}
	return b
}

// byPassword signs the owner in as somebody does who knows the password alone.
func (s *scene) byPassword() *visit {
	s.t.Helper()
	v := s.enter(wordsFor(s.login, s.password))
	by := s.next.Test.SignIn
	if s.in.pages {
		by = append(slices.Clone(by), s.recipe()...)
	}
	if s.in.basic {
		by = s.recipe()
		v.words["basic"] = base64.StdEncoding.EncodeToString([]byte(s.login + ":" + s.password))
	}
	v.must("sign in with the password", by)
	return v
}

func (s *scene) accounts() []inside {
	s.t.Helper()
	said := ""
	if s.in.roll != nil {
		said = s.in.roll(s)
	} else {
		said = s.byPassword().body(s.in.users)
	}
	all, err := s.in.people(said)
	if err != nil {
		s.t.Fatal(err)
	}
	return all
}

func (s *scene) things(v *visit) []string {
	s.t.Helper()
	all, err := s.in.things(s, v)
	if err != nil {
		s.t.Fatal(err)
	}
	return all
}

// known are the login and the password Popcan has for the owner.
func (m *machine) known() (login, password string) {
	m.t.Helper()
	m.signIn()
	var is serverapps.ServerAppSignIn
	m.call(http.MethodGet, "/server-apps/"+*app+"/signin", nil, &is)
	if !is.Known || is.Makes || is.Secret == "" {
		m.t.Fatalf("the owner has no account that Popcan knows: %+v", is)
	}
	var shown serverapps.ServerAppShown
	m.call(http.MethodPost, "/server-apps/"+*app+"/secrets/"+is.Secret+"/show", nil, &shown)
	return is.Login, shown.Value
}

// opensAs is an opening from the panel. The browser has the cookies of the app then and nothing else.
func (s *scene) opensAs(who *http.Client, c *http.Client) (*visit, given, error) {
	s.t.Helper()
	v := s.fresh()
	if c != nil {
		v.c = c
	}
	var o struct{ Action, Ticket string }
	if err := s.with(who, func() error { return s.ask(http.MethodPost, "/door/"+*app+"/open?once=true", nil, &o) }); err != nil {
		return nil, given{}, err
	}
	res, b := v.do(http.MethodPost, o.Action, map[string]string{"Origin": s.rp().Origin, "Content-Type": "application/x-www-form-urlencoded"}, url.Values{"ticket": {o.Ticket}}.Encode())
	g, ok := givenBy(b)
	if !ok {
		return nil, g, fmt.Errorf("the way in answered %d %.300s", res.StatusCode, b)
	}
	at, err := url.Parse(v.at)
	if err != nil {
		return nil, g, err
	}
	if x := g.Store[s.in.token]; x != "" {
		if s.in.tokenIs != "" {
			found := regexp.MustCompile(s.in.tokenIs).FindStringSubmatch(x)
			if found == nil {
				return nil, g, errors.New("the browser keeps no token")
			}
			x = found[1]
		}
		v.words["token"] = x
	}
	for _, c := range v.c.Jar.Cookies(at) {
		// At a port the door puts a tag in front of the name.
		if s.in.token != "" && strings.HasSuffix(c.Name, s.in.token) {
			v.words["token"] = c.Value
		}
	}
	return v, g, v.steps(s.in.again)
}

// opensIn is opensAs where an app that has had enough sign-ins for now is asked again.
func (s *scene) opensIn(who, c *http.Client) (*visit, given) {
	s.t.Helper()
	for left := 4; ; left-- {
		v, g, err := s.opensAs(who, c)
		if err == nil {
			return v, g
		}
		if left == 0 || !s.patient {
			s.t.Fatal(err)
		}
		time.Sleep(15 * time.Second)
	}
}

const circle = "did not take the sign-in"

// comesBy is a new browser that gets in by the page of the app. Popcan stops one session of the panel that asks again and
// again, and here one person plays many browsers, so each has a session of its own or waits.
func (s *scene) comesBy(when, name string, renew func(), who *http.Client) *visit {
	s.t.Helper()
	err := error(nil)
	for range 2 {
		renew()
		v := s.fresh()
		if err = s.round(v, who, false); err == nil {
			return v
		}
		if !strings.Contains(err.Error(), circle) {
			break
		}
		time.Sleep(time.Minute + time.Second)
	}
	s.t.Fatalf("%s: %q does not get in by the page of the app: %.900v\n%s", when, name, err, s.log())
	return nil
}

// renews gives a person a new session of the panel where a passkey works.
func (s *scene) renews(g *guest) func() {
	return func() {
		if s.at.panel == "localhost" {
			s.comes(g, "/me/sign-in", nil)
		}
	}
}

// same signs somebody in both ways and holds the accounts against the one they had.
func (s *scene) same(when string, g *guest) {
	s.t.Helper()
	was, name, who, renew := s.owner, "", s.panel, s.signIn
	if g != nil {
		was, name, who = s.theirs[g.name], g.name, g.panel
		renew = s.renews(g)
	}
	v := s.comesBy(when, name, renew, who)
	is := s.is(v)
	w, _, err := s.opensAs(who, nil)
	if err != nil {
		s.t.Fatalf("%s: %q does not get in from the panel: %v\n%s", when, name, err, s.log())
	}
	if from := s.is(w); from != is || was != "" && is != was {
		s.t.Fatalf("%s: %q is %s by the page, %s from the panel and was %q", when, name, is, from, was)
	}
	if g == nil || !s.in.hidden {
		if got := s.things(v); !holdsAll(got, s.in.wanted) {
			s.t.Errorf("%s: %q sees %v", when, name, got)
		}
	}
	if g != nil {
		s.theirs[name] = is
	} else {
		s.owner = is
	}
}

func holdsAll(got, want []string) bool {
	return !slices.ContainsFunc(want, func(x string) bool { return !slices.Contains(got, x) })
}

// everybody signs the owner and the others in and wants the accounts of before, no more and no less.
func (s *scene) everybody(when string, others ...*guest) {
	s.t.Helper()
	s.until("the way through Popcan "+when, 5*time.Minute, func() (bool, string) {
		s.signIn()
		err := s.round(s.fresh(), s.panel, false)
		return err == nil, fmt.Sprintf("%.900v", err)
	})
	before := len(s.accounts())
	s.same(when, nil)
	added := 0
	for _, g := range others {
		if s.theirs[g.name] == "" {
			added++
		}
		s.follow(g)
		s.same(when, g)
	}
	all := s.accounts()
	if len(all) != before+added {
		s.t.Errorf("%s: %d accounts, and %d were there: %+v", when, len(all), before+added, all)
	}
	for _, a := range all {
		if a.ID == s.owner && !a.Admin {
			s.t.Errorf("%s: the owner is no administrator", when)
		}
		for name, id := range s.theirs {
			if a.ID == id && (a.Admin || id == s.owner) {
				s.t.Errorf("%s: %s is %+v", when, name, a)
			}
		}
	}
	if got := s.things(s.byPassword()); !slices.Equal(got, s.in.wanted) {
		s.t.Errorf("%s: %v, wanted %v", when, got, s.in.wanted)
	}
	s.t.Log("everybody is who they were " + when)
}

// ends holds a connection open and says when it was over.
func (s *scene) ends(v *visit) <-chan error {
	s.t.Helper()
	r, err := http.NewRequestWithContext(s.t.Context(), http.MethodGet, v.at+s.in.live, nil)
	if err != nil {
		s.t.Fatal(err)
	}
	for k, x := range map[string]string{"Connection": "Upgrade", "Upgrade": "websocket", "Sec-WebSocket-Version": "13", "Sec-WebSocket-Key": "AAAAAAAAAAAAAAAAAAAAAA==", "Origin": v.at} {
		r.Header.Set(k, x)
	}
	c := *v.c
	c.Timeout = 0
	res, err := c.Do(r)
	if err != nil || res.StatusCode != http.StatusSwitchingProtocols {
		s.t.Fatalf("no open connection: %v %v", res, err)
	}
	over := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
		over <- err
	}()
	return over
}

func (s *scene) rightTaken(g *guest) {
	s.t.Helper()
	s.comes(g, "/me/sign-in", nil)
	v := s.fresh()
	if err := s.round(v, g.panel, false); err != nil {
		s.t.Fatal(err)
	}
	half := s.fresh()
	if err := s.round(half, g.panel, true); err != nil {
		s.t.Fatal(err)
	}
	var over <-chan error
	if s.in.live != "" {
		over = s.ends(v)
	}
	began := time.Now()
	s.may(g)
	if res, _ := v.do(http.MethodGet, v.at+"/", nil, ""); res.StatusCode != http.StatusForbidden {
		s.t.Errorf("the next request answered %d", res.StatusCode)
	}
	if res, b := half.do(http.MethodGet, v.at+half.words["backpath"], nil, ""); res.StatusCode != http.StatusForbidden {
		s.t.Errorf("a code from before answered %d %.200s", res.StatusCode, b)
	}
	if err := s.round(s.fresh(), g.panel, false); !errors.Is(err, errDoor) {
		s.t.Errorf("without the right: %v", err)
	}
	if over != nil {
		select {
		case <-over:
			s.t.Logf("the open connection ended after %s", time.Since(began).Round(time.Second))
		case <-time.After(45 * time.Second):
			s.t.Error("the open connection goes on")
		}
	}
	s.may(g, *app)
	s.same("with the right back", g)
}

// twoAtOneBrowser has the owner come after somebody else, from the panel and by a link.
func (s *scene) twoAtOneBrowser(g *guest) {
	s.t.Helper()
	theirs, first := s.opensIn(g.panel, nil)
	mine, second := s.opensIn(s.panel, theirs.c)
	if first.Who == "" || first.Who == second.Who || s.is(mine) != s.owner {
		s.t.Errorf("from the panel: %+v after %+v", second, first)
	}

	v := (*visit)(nil)
	if s.how.Way == spec.WayAccounts {
		v = theirs
		v.words["popcan who"] = second.Who
		if _, back := s.opensIn(g.panel, v.c); back.Who != first.Who {
			s.t.Fatalf("%+v", back)
		}
		v.words["popcan who"] = first.Who
	} else {
		v = s.comesBy("two at one browser", g.name, s.renews(g), g.panel)
	}
	was := v.words["popcan who"]
	v.forgets("popcan_door")
	if _, _, err := v.browse(s.panel, v.at+"/"); err != nil {
		s.t.Fatal(err)
	}
	if is := v.words["popcan who"]; was == "" || is == was {
		s.t.Errorf("by a link the page is not told that somebody else came: %q after %q", is, was)
	}
	delete(v.words, "token")
	delete(v.words, "who")
	if err := v.steps(append(slices.Clone(s.in.again), s.who)); err == nil && s.whoIn(v) == s.theirs[g.name] {
		s.t.Error("by a link the owner is in the account of the person before")
	}
}

// goesTo opens the panel at another address and waits until the sign-in is arranged for that one.
func (s *scene) goesTo(at place) {
	s.t.Helper()
	was := s.detail().OneSignIn.At
	s.open(at)
	s.until("the sign-in at the new address", 5*time.Minute, func() (bool, string) {
		d := s.detail()
		return d.OneSignIn != nil && d.OneSignIn.At > was && d.OneSignIn.State == serverapps.OneSignInOn, fmt.Sprintf("%+v", d.OneSignIn)
	})
	s.arranged(serverapps.OneSignInOn)
}

// webSince is when the page of the app was started, or nothing while it is not well.
func (s *scene) webSince() int64 {
	s.t.Helper()
	d := s.detail()
	for _, x := range d.Services {
		if x.Name == d.Web.Service && x.State == run.Healthy && d.State == serverapps.Running {
			return x.Since
		}
	}
	return 0
}

// forgets is a browser whose cookies with this beginning have ended.
func (v *visit) forgets(begin string) {
	v.m.t.Helper()
	at, err := url.Parse(v.at)
	if err != nil {
		v.m.t.Fatal(err)
	}
	for _, c := range v.c.Jar.Cookies(at) {
		if strings.HasPrefix(c.Name, begin) {
			v.c.Jar.SetCookies(at, []*http.Cookie{{Name: c.Name, Path: "/", MaxAge: -1}})
		}
	}
}

// foreignHost is a guest in the network who says that the app is somewhere else.
func (s *scene) foreignHost() {
	s.t.Helper()
	at, err := url.Parse(s.detail().Address)
	if err != nil || at.Port() == "" {
		s.t.Fatalf("the app has no port: %v %v", at, err)
	}
	r, err := http.NewRequestWithContext(s.t.Context(), http.MethodGet, at.String(), nil)
	if err != nil {
		s.t.Fatal(err)
	}
	const other = "192.168.77.7"
	r.Host = net.JoinHostPort(other, at.Port())
	res, err := client(s.t).Do(r)
	if err != nil {
		s.t.Fatal(err)
	}
	_ = res.Body.Close()
	s.arrange(false, serverapps.OneSignInOn)
	if s.in.signIn != nil && strings.Contains(s.in.signIn(s, s.byPassword()), other) {
		s.t.Error("a guest chose where the app sends everybody to sign in")
	}
}

// way shuts or opens the way from the app to Popcan.
func (s *scene) way(open bool) {
	s.t.Helper()
	mode := "000"
	if open {
		mode = "660"
	}
	if n := strings.TrimSpace(s.run("sh", "-c", `find /var/lib /run -type s -path "*/$1/in" -print -exec chmod "$2" {} + 2>/dev/null | sort -u | wc -l`, "sh", *app, mode)); n == "0" {
		s.t.Fatal("the way from the app to Popcan was not found")
	}
}

func (s *scene) broken(g *guest) {
	s.t.Helper()
	s.way(false)
	var told serverapps.ServerAppSignIn
	for range 2 {
		v, _, err := s.opensAs(s.panel, nil)
		if err != nil || s.is(v) != s.owner {
			s.t.Errorf("the owner does not get in with the password Popcan knows: %v", err)
		}
		s.call(http.MethodGet, "/server-apps/"+*app+"/signin", nil, &told)
		if told.Last == serverapps.SignInPassword {
			break
		}
		s.t.Log("the app still has an open connection to Popcan")
		time.Sleep(130 * time.Second)
	}
	if told.Last != serverapps.SignInPassword {
		s.t.Errorf("the owner hears nothing of the password: %+v", told)
	}
	if s.is(s.byPassword()) != s.owner {
		s.t.Error("nor with the password typed in")
	}
	b := s.fresh()
	last := error(nil)
	for range 4 {
		last = s.round(b, g.panel, false)
		if errors.Is(last, errDoor) {
			break
		}
	}
	if said := s.in.refuses; said != "" {
		if last == nil || !strings.Contains(last.Error(), said) {
			s.t.Errorf("the app does not say that it cannot ask Popcan: %.900v", last)
		}
	} else if !errors.Is(last, errDoor) || !strings.Contains(last.Error(), circle) {
		s.t.Errorf("the circle does not end with the page of the door: %.900v", last)
	}
	s.way(true)
	s.everybody("after it was broken", g)
}

// ownersOwn is about what the owner changes later in the app.
func (s *scene) ownersOwn(g *guest) {
	s.t.Helper()
	v := s.byPassword()
	s.in.label(s, v)
	s.arrange(false, serverapps.OneSignInOn)
	if got := s.in.signIn(s, s.byPassword()); slices.ContainsFunc(s.in.labelIs, func(x string) bool { return !strings.Contains(got, x) }) {
		s.t.Error("a text the owner changed is gone")
	}
	s.in.off(s, s.byPassword())
	want := s.in.signIn(s, s.byPassword())
	s.arrange(false, serverapps.OneSignInOwn)
	began := s.webSince()
	s.moves(place{*movedAt, ""})
	if s.plan.HoldsAddress() {
		s.until("the app with its new address", 5*time.Minute, func() (bool, string) { return s.webSince() > began, "it was not started again" })
	}
	s.arranged(serverapps.OneSignInOwn)
	if got := s.in.signIn(s, s.byPassword()); got != want {
		s.t.Error("Popcan changed a sign-in that the owner switched off")
	}
	s.arrange(true, serverapps.OneSignInOn)
	s.everybody("after it was set up again", g)
}

func TestITSignIn(t *testing.T) {
	s := newScene(t, spec.WayOIDC)
	if s.plan.HoldsAddress() {
		s.begin(place{"localhost", "8082"})
		s.install(s.next, nil)
	} else {
		// Known as localhost alone, Popcan has no address for its apps. What needs none is done all the same.
		s.begin(place{"localhost", ""})
		s.install(s.next, nil)
		s.arranged(serverapps.OneSignInWaits)
		s.settingsAre(serverapps.SettingDone, serverapps.CodeOneAddress)
		s.open(place{"localhost", "8082"})
	}
	s.arranged(serverapps.OneSignInOn)
	s.settingsAre(serverapps.SettingDone, "")
	s.login, s.password = s.known()
	v := s.byPassword()
	s.owner = s.is(v)
	s.everybody("at a name")

	v = s.byPassword()
	v.words["login"], v.words["password"] = s.in.hand, appWord
	s.in.admin(s, v)
	hand := ""
	for _, a := range s.accounts() {
		if a.Name == s.in.hand {
			hand = a.ID
		}
	}
	maria := s.invite("Maria")
	s.everybody("with a second person", maria)
	if hand == "" || s.theirs[maria.name] == hand {
		t.Fatalf("Maria is %q, and the account made by hand %q", s.theirs[maria.name], hand)
	}
	byHand := s.enter(map[string]string{"login": s.in.hand, "password": appWord})
	if err := byHand.steps(s.recipe()); err != nil || s.is(byHand) != hand {
		t.Logf("the account made by hand does not open with its password any more beside the one of a person with that name: %v", err)
	}
	s.twoAtOneBrowser(maria)
	if s.in.family != nil {
		s.in.family(s, s.comesBy("as the family", maria.name, s.renews(maria), maria.panel))
	}
	s.rightTaken(maria)

	for range 2 {
		s.arrange(false, serverapps.OneSignInOn)
	}
	s.everybody("after two more tries", maria)

	var j serverapps.ServerJob
	s.call(http.MethodPost, "/server-apps/"+*app+"/restart", nil, &j)
	s.job(j)
	s.everybody("after a restart of the app", maria)
	s.open(s.at)
	s.everybody("after a restart of Popcan", maria)

	s.goesTo(place{*homeAt, ""})
	s.everybody("at home", maria)
	s.foreignHost()
	s.twoAtOneBrowser(maria)

	copied := s.copy()
	s.restore(copied)
	s.arranged(serverapps.OneSignInOn)
	s.everybody("after a copy came back", maria)

	s.broken(maria)
	if s.in.off != nil {
		s.ownersOwn(maria)
	}

	s.signIn()
	s.call(http.MethodDelete, "/server-apps/"+*app+"?data=true", nil, &j)
	s.job(j)
}

// giveLogin tells Popcan of the account the owner made by hand.
func (m *machine) giveLogin(login, password string, want serverapps.OneSignInState) {
	m.t.Helper()
	m.until("the question for the login of the owner", 5*time.Minute, func() (bool, string) {
		is := m.detail().OneSignIn
		return is != nil && is.State == serverapps.OneSignInWaits && is.Code == serverapps.CodeOneAccount, fmt.Sprintf("%+v", is)
	})
	m.signIn()
	m.call(http.MethodPut, "/server-apps/"+*app+"/signin", serverapps.ServerAppSignInChange{Login: login, Password: password}, nil)
	m.arranged(want)
}

// takes waits for the sign-in, and gives Popcan the login where the owner made the account.
func (s *scene) takes(want serverapps.OneSignInState) {
	s.t.Helper()
	if s.makes() {
		s.arranged(want)
		return
	}
	s.giveLogin(s.login, s.password, want)
}

// typed gives somebody an account the owner made by hand, and Popcan its login.
func (s *scene) typed(g *guest, v *visit) {
	s.t.Helper()
	login := strings.Replace(s.in.hand, "maria", "ann", 1)
	words := v.words
	v.words = maps.Clone(words)
	v.words["login"], v.words["password"] = login, appWord
	s.in.member(s, v)
	v.words = words
	w := s.enter(map[string]string{"login": login, "password": appWord})
	w.must("the account made by hand", s.recipe())
	s.theirs[g.name] = s.is(w)
	s.signIn()
	s.call(http.MethodPut, "/people/"+g.id+"/logins/"+*app, people.PersonLogin{Login: login, Password: appWord}, nil)
}

func (s *scene) nextServer() {
	s.t.Helper()
	s.server("before", "latest")
	s.open(s.at)
	if s.is(s.byPassword()) == "" {
		s.t.Fatal("the owner is nobody on the next Popcan")
	}
}

func TestITSignInUpdate(t *testing.T) {
	s := newScene(t, spec.WayOIDC)
	v := s.installOld()
	s.owner = s.is(v)
	empty := s.copy()
	v.must("write", s.next.Test.Write)
	if s.in.had != nil {
		s.in.had(s, v)
	}
	had := s.things(v)
	ann := s.invite("Ann")
	s.typed(ann, v)
	if s.in.cutOff != nil {
		s.in.cutOff(s, v)
	}
	s.nextServer()

	s.update()
	if s.in.cutOff != nil {
		s.takes(serverapps.OneSignInFails)
		if w, _, err := s.opensAs(s.panel, nil); err != nil || s.is(w) != s.owner {
			t.Errorf("the owner does not get in while the sign-in cannot be set up: %v", err)
		}
		s.in.online(s, s.byPassword())
		s.arrange(false, serverapps.OneSignInOn)
	}
	s.takes(serverapps.OneSignInOn)
	s.settingsAre(serverapps.SettingYours, "")
	wrote := v.words
	v = s.byPassword()
	maps.Copy(wrote, v.words)
	v.words = wrote
	v.must("read after the update", s.next.Test.Read)
	if got := s.things(v); !slices.Equal(got, had) {
		t.Errorf("something was added beside what the owner had: %v", got)
	}
	s.in.wanted, had = had, s.in.wanted
	s.everybody("with somebody whose login the owner had typed", ann)
	s.in.wanted = had

	// A copy of the version before knows nothing of it. The next update begins as the first one.
	s.restore(empty)
	if s.is(s.byPassword()) != s.owner {
		t.Error("another owner after the copy came back")
	}
	s.update()
	if len(s.plan.Settings) > 1 {
		s.cut()
	}
	s.arranged(serverapps.OneSignInOn)
	s.settingsAre(serverapps.SettingDone, "")
	s.everybody("after the second update")

	delete(s.theirs, ann.name)
	jo := s.invite(s.namesOwner())
	s.everybody("with a namesake of the owner", jo)
	for _, a := range s.accounts() {
		if a.ID == s.theirs[jo.name] && strings.EqualFold(a.Name, s.login) {
			t.Error("two accounts have the login of the owner")
		}
	}
	if s.is(s.byPassword()) != s.owner {
		t.Error("the password of the owner opens another account")
	}
}

// namesOwner is a name that would get the login of the owner.
func (s *scene) namesOwner() string {
	if s.login == "owner" {
		return "Owner"
	}
	return "Jo"
}

// cut stops Popcan when the first setting is made and the last is not.
func (s *scene) cut() {
	s.t.Helper()
	for end := time.Now().Add(2 * time.Minute); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		var d serverapps.ServerAppDetail
		if err := s.ask(http.MethodGet, "/server-apps/"+*app, nil, &d); err != nil || d.OneSignIn == nil || len(d.OneSignIn.Settings) < 2 {
			continue
		}
		all := d.OneSignIn.Settings
		if all[len(all)-1].State == serverapps.SettingDone {
			s.t.Log("Popcan was too quick to be stopped between two settings")
			return
		}
		if all[0].State == serverapps.SettingBegun || all[0].State == serverapps.SettingDone {
			s.run("podman", "kill", "popcan")
			s.t.Logf("Popcan was stopped with the settings %+v", all)
			s.open(s.at)
			return
		}
	}
	s.t.Fatal("no setting was begun")
}

// overrides changes the file of the app beside the pack.
func (s *scene) overrides(with string) {
	s.t.Helper()
	s.signIn()
	s.applies(serverapps.ServerAppFiles{Compose: s.detail().Files.Compose, Override: with}, nil, nil)
}

func TestITSignInOwn(t *testing.T) {
	s := newScene(t, spec.WayOIDC)
	v := s.installOld()
	s.owner = s.is(v)
	s.in.mine(s, v)
	if s.in.override != "" {
		s.overrides(s.in.override)
		v = s.byPassword()
	} else {
		s.in.foreign(s, v)
		s.in.off(s, v)
	}
	want := s.in.signIn(s, v)
	if strings.Contains(want, oidc.Issuer) {
		t.Fatal("this sign-in is Popcan's")
	}
	s.nextServer()
	s.update()
	s.takes(serverapps.OneSignInOwn)
	s.settingsAre(serverapps.SettingYours, "")
	look := func(when string) {
		t.Helper()
		v := s.byPassword()
		if got := s.in.signIn(s, v); !bytes.Equal([]byte(got), []byte(want)) {
			t.Errorf("%s: the sign-in of the owner changed: %s", when, got)
		}
		if got := s.things(v); !slices.Contains(got, s.in.mineIs) {
			t.Errorf("%s: %v", when, got)
		}
		if w, _, err := s.opensAs(s.panel, nil); err != nil || s.is(w) != s.owner {
			t.Errorf("%s: the owner does not get in from the panel: %v", when, err)
		}
	}
	look("after the update")
	s.arrange(false, serverapps.OneSignInOwn)
	look("after another try")

	if s.in.override != "" {
		s.arrange(true, serverapps.OneSignInOwn)
		look("set up again while it was on")
		s.overrides("")
	} else {
		v = s.byPassword()
		s.in.foreign(s, v)
		want = s.in.signIn(s, v)
		s.arrange(true, serverapps.OneSignInOwn)
		look("set up again while it was on")
		if s.in.gone != nil {
			s.in.gone(s, s.byPassword())
		}
		s.in.off(s, s.byPassword())
	}
	s.arrange(true, serverapps.OneSignInOn)
	s.in.wanted = s.things(s.byPassword())
	s.everybody("after it was set up again", s.invite("Ben"))
}
