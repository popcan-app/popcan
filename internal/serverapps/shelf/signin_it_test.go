//go:build it

package shelf_test

import (
	"bytes"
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
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// insides are what a test has to know of an app to look at it from the inside. All of it is asked with the word token.
type insides struct {
	// again gives the token to a browser that has only the cookies of the app.
	again shelf.Request
	users shelf.Request
	// people reads the accounts out of the answer to users.
	people func(body string) ([]inside, error)
	things shelf.Request
	// names reads what the settings make out of the answer to things.
	names  func(body string) ([]string, error)
	wanted []string
	// admin makes an administrator with the words login and password, mine something of the owner's own.
	admin, mine shelf.Request
	mineIs      string
	// signIn is what the app keeps about its sign-ins. foreign sets one of somebody else up, label changes a text, off
	// switches that of Popcan off.
	signIn, foreign, label, off shelf.Request
	labelIs                     string
	// live is a connection that stays open.
	live string

	// The rest is for apps where Popcan makes the accounts. who keeps the word who in place of the step of the file, and token
	// is the cookie or the key of the storage that has the word token.
	who   shelf.Request
	token string
	// byHand is the name of an account made with admin, as somebody would write Maria, and remove deletes it by who.
	byHand string
	remove shelf.Request
	// stream is an answer that does not end.
	stream shelf.Request
	// changes gives the owner the password {new}. renames gives somebody the name of the owner, which an app may allow.
	changes, renames shelf.Request
	// may are requests an ordinary person can send, mayNot those they cannot.
	may, mayNot []shelf.Request
	// rests is how long an app needs that counts sign-ins until it takes the next ones.
	rests time.Duration
}

type inside struct {
	ID, Name string
	Admin    bool
}

var (
	bearer = map[string]string{"Authorization": "Bearer {token}"}

	inApps = map[string]insides{
		"audiobookshelf": {
			again: shelf.Request{Method: http.MethodPost, Path: "/auth/refresh", Status: 200, Keep: map[string]string{"token": `"accessToken":"([^"]+)"`}},
			users: shelf.Request{Method: http.MethodGet, Path: "/api/users", Heads: bearer, Status: 200},
			people: func(body string) ([]inside, error) {
				var in struct {
					Users []struct{ ID, Username, Type string }
				}
				err := json.Unmarshal([]byte(body), &in)
				out := []inside{}
				for _, u := range in.Users {
					out = append(out, inside{u.ID, u.Username, u.Type == "root" || u.Type == "admin"})
				}
				return out, err
			},
			things: shelf.Request{Method: http.MethodGet, Path: "/api/libraries", Heads: bearer, Status: 200},
			names: func(body string) ([]string, error) {
				var in struct{ Libraries []struct{ Name string } }
				err := json.Unmarshal([]byte(body), &in)
				out := []string{}
				for _, l := range in.Libraries {
					out = append(out, l.Name)
				}
				slices.Sort(out)
				return out, err
			},
			wanted: []string{"Audiobooks", "Podcasts"},
			admin:  shelf.Request{Method: http.MethodPost, Path: "/api/users", Heads: bearer, Body: `{"username":"{login}","password":"{password}","type":"admin","isActive":true}`, Status: 200},
			mine:   shelf.Request{Method: http.MethodPost, Path: "/api/libraries", Heads: bearer, Body: `{"name":"Mine","folders":[{"fullPath":"/audiobooks"}],"mediaType":"book"}`, Status: 200},
			mineIs: "Mine",
			signIn: shelf.Request{Method: http.MethodGet, Path: "/api/auth-settings", Heads: bearer, Status: 200},
			foreign: shelf.Request{Method: http.MethodPatch, Path: "/api/auth-settings", Heads: bearer, Status: 200, Body: `{"authActiveAuthMethods":["local","openid"],"authOpenIDIssuerURL":"https://id.example.com",` +
				`"authOpenIDAuthorizationURL":"https://id.example.com/authorize","authOpenIDTokenURL":"https://id.example.com/token","authOpenIDUserInfoURL":"https://id.example.com/userinfo",` +
				`"authOpenIDJwksURL":"https://id.example.com/keys","authOpenIDClientID":"mine","authOpenIDClientSecret":"of-the-test","authOpenIDTokenSigningAlgorithm":"RS256"}`},
			label:   shelf.Request{Method: http.MethodPatch, Path: "/api/auth-settings", Heads: bearer, Body: `{"authOpenIDButtonText":"The family"}`, Status: 200},
			labelIs: "The family",
			off:     shelf.Request{Method: http.MethodPatch, Path: "/api/auth-settings", Heads: bearer, Body: `{"authActiveAuthMethods":["local"]}`, Status: 200},
			live:    "/socket.io/?EIO=4&transport=websocket",
		},
	}
)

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
	in   insides
	how  spec.OneSignIn
	who  shelf.Request
	// password and login are how the owner gets into the app without Popcan.
	login, password string
	// owner is the id the app gave the owner, theirs those of the others.
	owner  string
	theirs map[string]string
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
	p := planOf(next.App)
	if p.OneSignIn == nil || p.OneSignIn.Way != way || way == spec.WayOIDC && len(p.Settings) == 0 {
		t.Fatal("the file has no sign-in with Popcan of this way, or no first settings")
	}
	who := in.who
	if way == spec.WayOIDC {
		who = request(*p.OneSignIn.Who)
	}
	return &scene{machine: &machine{t: t}, next: next, in: in, how: *p.OneSignIn, who: who, theirs: map[string]string{}}
}

func planOf(a shelf.App) spec.Plan {
	p, _ := compose.Read(compose.Files{Compose: []byte(a.Compose)}, compose.Vars{PUID: "1000", PGID: "1000", TZ: "UTC"})
	return p
}

func (s *scene) begin(at place) {
	s.t.Helper()
	s.open(at)
	s.call(http.MethodPost, "/packs/notice", map[string]int{"version": packs.NoticeVersion}, nil)
	s.until("the engine", time.Minute, func() (bool, string) {
		out, err := exec.CommandContext(s.t.Context(), "podman", "--url", appsEngine, "info").CombinedOutput()
		return err == nil, string(out)
	})
}

// installOld is the version before on the server of before, with an account the owner made themselves.
func (s *scene) installOld(login string) *visit {
	s.t.Helper()
	was, ok := packIn(s.t, *before)
	if !ok {
		s.t.Fatal("this needs the version before")
	}
	s.server("latest", "before")
	s.begin(place{"localhost", "8082"})
	s.install(was, nil)
	s.login, s.password = login, appWord
	known := planOf(was.App).Admin != nil
	if known {
		words, _, _ := s.wordsOf(was)
		s.login, s.password = words["login"], words["password"]
	} else if e := s.next.Test.Enter; e != nil && e.Login != "" {
		s.login = e.Login
	}
	v := s.enter(map[string]string{"login": s.login, "password": s.password})
	if !known {
		v.must("first", s.next.Test.First)
	}
	v.must("sign in", s.next.Test.SignIn)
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
	if d.OneSignIn == nil || len(d.OneSignIn.Settings) != len(s.in.wanted) || d.OneSignIn.Code != code {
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
	s.call(http.MethodPost, "/server-apps/"+*app+"/arrange", serverapps.ServerAppArrange{Anew: anew}, &j)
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
	v := s.enter(map[string]string{"login": s.login, "password": s.password})
	v.must("sign in with the password", s.next.Test.SignIn)
	return v
}

func (s *scene) accounts() []inside {
	s.t.Helper()
	all, err := s.in.people(s.byPassword().body(s.in.users))
	if err != nil {
		s.t.Fatal(err)
	}
	return all
}

func (s *scene) things(v *visit) []string {
	s.t.Helper()
	all, err := s.in.names(v.body(s.in.things))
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
		v.words["token"] = x
	}
	for _, c := range v.c.Jar.Cookies(at) {
		// At a port the door puts a tag in front of the name.
		if s.in.token != "" && strings.HasSuffix(c.Name, s.in.token) {
			v.words["token"] = c.Value
		}
	}
	if s.in.again.Path == "" {
		return v, g, nil
	}
	return v, g, v.steps([]shelf.Request{s.in.again})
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
	if got := s.things(v); !holdsAll(got, s.in.wanted) {
		s.t.Errorf("%s: %q sees %v", when, name, got)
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
	over := s.ends(v)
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
	select {
	case <-over:
		s.t.Logf("the open connection ended after %s", time.Since(began).Round(time.Second))
	case <-time.After(45 * time.Second):
		s.t.Error("the open connection goes on")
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
	if s.in.again.Path == "" {
		return
	}
	if err := v.steps([]shelf.Request{s.in.again}); err == nil && s.is(v) == s.theirs[g.name] {
		s.t.Error("by a link the owner is in the account of the person before")
	}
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
	if strings.Contains(s.byPassword().body(s.in.signIn), other) {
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
	if !errors.Is(last, errDoor) || !strings.Contains(last.Error(), circle) {
		s.t.Errorf("the circle does not end with the page of the door: %.900v", last)
	}
	s.way(true)
	s.everybody("after it was broken", g)
}

// ownersOwn is about what the owner changes later in the app.
func (s *scene) ownersOwn(g *guest) {
	s.t.Helper()
	v := s.byPassword()
	v.body(s.in.label)
	s.arrange(false, serverapps.OneSignInOn)
	if got := s.byPassword().body(s.in.signIn); !strings.Contains(got, s.in.labelIs) {
		s.t.Error("a text the owner changed is gone")
	}
	s.byPassword().body(s.in.off)
	want := s.byPassword().body(s.in.signIn)
	s.arrange(false, serverapps.OneSignInOwn)
	s.moves(place{*movedAt, ""})
	s.arranged(serverapps.OneSignInOwn)
	if got := s.byPassword().body(s.in.signIn); got != want {
		s.t.Error("Popcan changed a sign-in that the owner switched off")
	}
	s.arrange(true, serverapps.OneSignInOn)
	s.everybody("after it was set up again", g)
}

func TestITSignIn(t *testing.T) {
	s := newScene(t, spec.WayOIDC)
	s.begin(place{"localhost", ""})
	s.install(s.next, nil)

	// Known as localhost alone, Popcan has no address for its apps. What needs none is done all the same.
	s.arranged(serverapps.OneSignInWaits)
	s.settingsAre(serverapps.SettingDone, serverapps.CodeOneAddress)
	s.open(place{"localhost", "8082"})
	s.arranged(serverapps.OneSignInOn)
	s.settingsAre(serverapps.SettingDone, "")
	s.login, s.password = s.known()
	v := s.byPassword()
	s.owner = s.is(v)
	s.everybody("at a name")

	v = s.byPassword()
	v.words["login"] = "maria"
	v.must("an administrator made by hand", []shelf.Request{s.in.admin})
	hand := ""
	for _, a := range s.accounts() {
		if a.Name == "maria" {
			hand = a.ID
		}
	}
	maria := s.invite("Maria")
	s.everybody("with a second person", maria)
	if hand == "" || s.theirs[maria.name] == hand {
		t.Fatalf("Maria is %q, and the account made by hand %q", s.theirs[maria.name], hand)
	}
	byHand := s.enter(map[string]string{"login": "maria", "password": s.password})
	if err := byHand.steps(s.next.Test.SignIn); err != nil || s.is(byHand) != hand {
		t.Logf("the account made by hand does not open with its password any more beside the one of a person with that name: %v", err)
	}
	s.twoAtOneBrowser(maria)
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

	s.open(place{*homeAt, ""})
	s.everybody("at home", maria)
	s.foreignHost()
	s.twoAtOneBrowser(maria)

	copied := s.copy()
	s.restore(copied)
	s.arranged(serverapps.OneSignInOn)
	s.everybody("after a copy came back", maria)

	s.broken(maria)
	s.ownersOwn(maria)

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
	v := s.installOld("jo")
	s.owner = s.is(v)
	empty := s.copy()
	v.must("write", s.next.Test.Write)
	s.nextServer()

	s.update()
	s.giveLogin(s.login, s.password, serverapps.OneSignInOn)
	s.settingsAre(serverapps.SettingYours, "")
	v = s.byPassword()
	v.must("read after the update", s.next.Test.Read)
	if got := s.things(v); len(got) != 1 {
		t.Errorf("something was added beside what the owner had: %v", got)
	}

	// A copy of the version before knows nothing of it. The next update begins as the first one.
	s.restore(empty)
	if s.is(s.byPassword()) != s.owner {
		t.Error("another owner after the copy came back")
	}
	s.update()
	s.cut()
	s.arranged(serverapps.OneSignInOn)
	s.settingsAre(serverapps.SettingDone, "")
	s.everybody("after the second update")

	jo := s.invite("Jo")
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

func TestITSignInOwn(t *testing.T) {
	s := newScene(t, spec.WayOIDC)
	v := s.installOld("jo")
	s.owner = s.is(v)
	v.must("something of the owner's own", []shelf.Request{s.in.mine, s.in.foreign, s.in.off})
	want := v.body(s.in.signIn)
	if strings.Contains(want, oidc.Issuer) {
		t.Fatal("this sign-in is Popcan's")
	}
	s.nextServer()
	s.update()
	s.giveLogin(s.login, s.password, serverapps.OneSignInOwn)
	s.settingsAre(serverapps.SettingYours, "")
	look := func(when string) {
		t.Helper()
		v := s.byPassword()
		if got := v.body(s.in.signIn); !bytes.Equal([]byte(got), []byte(want)) {
			t.Errorf("%s: the sign-in of the owner changed: %s", when, got)
		}
		if got := s.things(v); !slices.Equal(got, []string{s.in.mineIs}) {
			t.Errorf("%s: %v", when, got)
		}
		if w, _, err := s.opensAs(s.panel, nil); err != nil || s.is(w) != s.owner {
			t.Errorf("%s: the owner does not get in from the panel: %v", when, err)
		}
	}
	look("after the update")
	s.arrange(false, serverapps.OneSignInOwn)
	look("after another try")

	v = s.byPassword()
	v.must("the owner's sign-in switched on", []shelf.Request{s.in.foreign})
	want = v.body(s.in.signIn)
	s.arrange(true, serverapps.OneSignInOwn)
	look("set up again while it was on")
	s.byPassword().body(s.in.off)
	s.arrange(true, serverapps.OneSignInOn)
	s.in.wanted = []string{s.in.mineIs}
	s.everybody("after it was set up again", s.invite("Ben"))
}
