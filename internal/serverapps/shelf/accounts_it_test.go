//go:build it

package shelf_test

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/people"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// An app where Popcan makes the accounts, tried as a family uses it.

const newWord = "Another-word-0123456789"

var navidrome = map[string]string{"X-ND-Authorization": "Bearer {token}"}

func init() {
	inApps["mealie"] = insides{
		who:   shelf.Request{Method: http.MethodGet, Path: "/api/users/self", Status: 200, Keep: map[string]string{"who": `"id":"([^"]+)"`}},
		again: shelf.Request{Method: http.MethodGet, Path: "/api/users/self", Status: 200},
		token: "mealie.access_token",
		users: shelf.Request{Method: http.MethodGet, Path: "/api/admin/users?perPage=-1", Heads: bearer, Status: 200},
		people: func(body string) ([]inside, error) {
			var in struct {
				Items []struct {
					ID, Username string
					Admin        bool
				}
			}
			err := json.Unmarshal([]byte(body), &in)
			out := []inside{}
			for _, u := range in.Items {
				out = append(out, inside{u.ID, u.Username, u.Admin})
			}
			return out, err
		},
		things: shelf.Request{Method: http.MethodGet, Path: "/api/foods?perPage=-1", Heads: bearer, Status: 200},
		names: func(body string) ([]string, error) {
			var in struct{ Items []struct{ Name string } }
			err := json.Unmarshal([]byte(body), &in)
			out := []string{}
			for _, x := range in.Items {
				out = append(out, x.Name)
			}
			slices.Sort(out)
			return out, err
		},
		wanted:  []string{"rice", "salt"},
		mine:    shelf.Request{Method: http.MethodPost, Path: "/api/foods", Heads: bearer, Body: `{"name":"Mine"}`, Status: 201},
		mineIs:  "Mine",
		byHand:  "Maria",
		admin:   shelf.Request{Method: http.MethodPost, Path: "/api/admin/users", Heads: bearer, Body: `{"username":"{login}","fullName":"By hand","email":"by-hand@example.com","password":"{password}","admin":true}`, Status: 201},
		remove:  shelf.Request{Method: http.MethodDelete, Path: "/api/admin/users/{who}", Heads: bearer, Status: 200},
		changes: shelf.Request{Method: http.MethodPut, Path: "/api/users/password", Heads: bearer, Body: `{"currentPassword":"{password}","newPassword":"{new}"}`, Status: 200},
		renames: shelf.Request{Method: http.MethodPut, Path: "/api/users/{who}", Heads: bearer, Body: `{"username":"{owner}","fullName":"Ben","email":"ben@example.com","group":"Home","household":"Family"}`, Status: 200},
		may: []shelf.Request{
			{Method: http.MethodPost, Path: "/api/recipes", Heads: bearer, Body: `{"name":"Soup of the family"}`, Status: 201},
			{Method: http.MethodGet, Path: "/api/recipes/soup-of-the-family", Heads: bearer, Status: 200},
		},
		mayNot: []shelf.Request{{Method: http.MethodGet, Path: "/api/admin/users", Heads: bearer, Status: 403}},
	}
	inApps["memos"] = insides{
		who:   shelf.Request{Method: http.MethodGet, Path: "/api/auth/me", Heads: bearer, Status: 200, Keep: map[string]string{"who": `"username":"([^"]+)"`}},
		again: shelf.Request{Method: http.MethodPost, Path: "/memos.api.AuthService/RefreshToken", Heads: map[string]string{"Content-Type": "application/json"}, Body: `{}`, Status: 200, Keep: map[string]string{"token": `"accessToken":"([^"]+)"`}},
		users: shelf.Request{Method: http.MethodGet, Path: "/api/users", Heads: bearer, Status: 200},
		people: func(body string) ([]inside, error) {
			var in struct {
				Users []struct{ Username, Role string }
			}
			err := json.Unmarshal([]byte(body), &in)
			out := []inside{}
			for _, u := range in.Users {
				out = append(out, inside{u.Username, u.Username, u.Role == "ADMIN"})
			}
			return out, err
		},
		byHand:  "maria",
		admin:   shelf.Request{Method: http.MethodPost, Path: "/api/users", Heads: bearer, Body: `{"username":"{login}","password":"{password}","role":"ADMIN"}`, Status: 200},
		remove:  shelf.Request{Method: http.MethodDelete, Path: "/api/users/{who}", Heads: bearer, Status: 200},
		changes: shelf.Request{Method: http.MethodPatch, Path: "/api/users/{who}?updateMask=password", Heads: bearer, Body: `{"password":"{new}"}`, Status: 200},
		stream:  shelf.Request{Method: http.MethodGet, Path: "/api/sse", Heads: bearer, Status: 200},
		may:     []shelf.Request{{Method: http.MethodPost, Path: "/api/memos", Heads: bearer, Body: `{"content":"of the family","visibility":"PRIVATE"}`, Status: 200}},
		mayNot:  []shelf.Request{{Method: http.MethodGet, Path: "/api/users", Heads: bearer, Status: 403}},
	}
	inApps["navidrome"] = insides{
		who:   shelf.Request{Method: http.MethodGet, Path: "/api/keepalive/keepalive", Heads: navidrome, Status: 200},
		again: shelf.Request{Method: http.MethodGet, Path: "/api/keepalive/keepalive", Heads: navidrome, Status: 200},
		token: "token",
		users: shelf.Request{Method: http.MethodGet, Path: "/api/user", Heads: navidrome, Status: 200},
		people: func(body string) ([]inside, error) {
			var in []struct {
				ID, UserName string
				IsAdmin      bool
			}
			err := json.Unmarshal([]byte(body), &in)
			out := []inside{}
			for _, u := range in {
				out = append(out, inside{u.ID, u.UserName, u.IsAdmin})
			}
			return out, err
		},
		byHand:  "Maria",
		admin:   shelf.Request{Method: http.MethodPost, Path: "/api/user", Heads: navidrome, Body: `{"userName":"{login}","name":"By hand","password":"{password}","isAdmin":true}`, Status: 200},
		remove:  shelf.Request{Method: http.MethodDelete, Path: "/api/user/{who}", Heads: navidrome, Status: 200},
		changes: shelf.Request{Method: http.MethodPut, Path: "/api/user/{who}", Heads: navidrome, Body: `{"id":"{who}","userName":"{login}","name":"Owner","isAdmin":true,"currentPassword":"{password}","password":"{new}"}`, Status: 200},
		stream:  shelf.Request{Method: http.MethodGet, Path: "/api/events", Heads: navidrome, Status: 200},
		may:     []shelf.Request{{Method: http.MethodPost, Path: "/api/playlist", Heads: navidrome, Body: `{"name":"of the family"}`, Status: 200}},
		mayNot:  []shelf.Request{{Method: http.MethodGet, Path: "/api/user", Heads: navidrome, Status: 403}},
	}
	self := shelf.Request{Method: http.MethodGet, Path: "/api/users?username=self", Status: 200}
	who := self
	who.Keep = map[string]string{"who": `"username":"([^"]+)"`}
	inApps["filebrowser"] = insides{
		who: who, again: self, rests: time.Minute,
		users: shelf.Request{Method: http.MethodGet, Path: "/api/users", Status: 200},
		people: func(body string) ([]inside, error) {
			var in []struct {
				Username    string
				Permissions struct{ Admin bool }
			}
			err := json.Unmarshal([]byte(body), &in)
			out := []inside{}
			for _, u := range in {
				out = append(out, inside{u.Username, u.Username, u.Permissions.Admin})
			}
			return out, err
		},
		byHand: "maria",
		admin: shelf.Request{
			Method: http.MethodPost, Path: "/api/users", Heads: map[string]string{"X-Password": "{password}"}, Status: 201,
			Body: `{"which":[],"data":{"username":"{login}","password":"{password}","loginMethod":"password","permissions":{"admin":true},"scopes":[{"name":"srv","scope":"/"}]}}`,
		},
		remove: shelf.Request{Method: http.MethodDelete, Path: "/api/users?username={who}", Heads: map[string]string{"X-Password": "{password}"}, Status: 200},
		may: []shelf.Request{
			{Method: http.MethodPost, Path: "/api/resources?path=/Media/{now}.txt&source=srv", Body: "of the family", Status: 200},
			{Method: http.MethodGet, Path: "/api/resources?path=/Media/&source=srv", Status: 200, Has: []string{".txt"}},
		},
		mayNot: []shelf.Request{
			{Method: http.MethodDelete, Path: "/api/resources?path=/Media/{now}.txt&source=srv", Status: 403},
			{Method: http.MethodPost, Path: "/api/resources?path=/Media/{now}.txt&source=srv&override=true", Body: "something else", Status: 403},
			{Method: http.MethodGet, Path: "/api/settings", Status: 403},
		},
	}
}

// idIn reads who a token is for, in an app that has no address for that.
func idIn(token string) string {
	var in struct{ UID string }
	if parts := strings.Split(token, "."); len(parts) == 3 {
		b, _ := base64.RawURLEncoding.DecodeString(parts[1])
		_ = json.Unmarshal(b, &in)
	}
	return in.UID
}

// comesAs opens the app from the panel. A few people play many here, and apps count sign-ins, so a busy one is asked again.
func (s *scene) comesAs(when string, g *guest) *visit {
	s.t.Helper()
	name, who, renew := "", s.panel, s.signIn
	if g != nil {
		name, who, renew = g.name, g.panel, s.renews(g)
	}
	err := error(nil)
	for range 4 {
		renew()
		v := (*visit)(nil)
		if v, _, err = s.opensAs(who, nil); err == nil {
			return v
		}
		s.t.Logf("%s: %q waits: %.200v", when, name, err)
		time.Sleep(15 * time.Second)
	}
	s.t.Fatalf("%s: %q does not get in from the panel: %v\n%s", when, name, err, s.log())
	return nil
}

// family opens the app as the owner and the others and wants the accounts of before, no more and no less.
func (s *scene) family(when string, others ...*guest) {
	s.t.Helper()
	before := len(s.accounts())
	is := s.is(s.comesAs(when, nil))
	if s.owner == "" {
		s.owner = is
	}
	if is != s.owner {
		s.t.Fatalf("%s: the owner is %q and was %q", when, is, s.owner)
	}
	added := 0
	for _, g := range others {
		s.follow(g)
		v := s.comesAs(when, g)
		is, was := s.is(v), s.theirs[g.name]
		v.words["now"] = strconv.FormatInt(time.Now().UnixNano(), 10)
		if was == "" {
			added++
		}
		v.must(when+": "+g.name+" uses it", s.in.may)
		if was != "" && is != was || is == s.owner {
			s.t.Fatalf("%s: %q is %q and was %q, the owner %q", when, g.name, is, was, s.owner)
		}
		v.must(when+": "+g.name+" is an ordinary person", s.in.mayNot)
		if s.in.names != nil && !holdsAll(s.things(v), s.in.wanted) {
			s.t.Errorf("%s: %q does not see what was set up", when, g.name)
		}
		s.theirs[g.name] = is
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
			if a.ID == id && a.Admin {
				s.t.Errorf("%s: %s is %+v", when, name, a)
			}
		}
	}
	s.t.Log("everybody is who they were " + when)
}

// streams holds an answer open that has no end and says when it was over.
func (s *scene) streams(v *visit) <-chan error {
	s.t.Helper()
	path, heads, _ := s.in.stream.Filled(v.words)
	r, err := http.NewRequestWithContext(s.t.Context(), http.MethodGet, v.at+path, nil)
	if err != nil {
		s.t.Fatal(err)
	}
	for k, x := range heads {
		r.Header.Set(k, x)
	}
	c := *v.c
	c.Timeout = 0
	res, err := c.Do(r)
	if err != nil || res.StatusCode != http.StatusOK {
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

func (s *scene) thrownOut(g *guest) {
	s.t.Helper()
	v := s.comesAs("before the right goes", g)
	over := (<-chan error)(nil)
	if s.in.stream.Path != "" {
		over = s.streams(v)
	}
	s.may(g)
	if res, _ := v.do(http.MethodGet, v.at+"/", nil, ""); res.StatusCode != http.StatusForbidden {
		s.t.Errorf("the next request answered %d", res.StatusCode)
	}
	if err := v.steps([]shelf.Request{s.who}); err == nil {
		s.t.Error("the session of the app goes on")
	}
	if _, _, err := s.opensAs(g.panel, nil); err == nil {
		s.t.Error("in without the right")
	}
	if over != nil {
		select {
		case <-over:
		case <-time.After(45 * time.Second):
			s.t.Error("the open connection goes on")
		}
	}
	s.may(g, *app)
	s.family("with the right back", g)
}

// namesake is somebody whose name another person has in the app already, who keeps their account and their password.
func (s *scene) namesake() *guest {
	s.t.Helper()
	v := s.byPassword()
	v.words["login"] = s.in.byHand
	v.must("an account made by hand", []shelf.Request{s.in.admin})
	hand := func() string {
		v := s.enter(map[string]string{"login": s.in.byHand, "password": s.password})
		v.must("the account made by hand", append(slices.Clone(s.byHandSteps()), s.who))
		return s.whoIn(v)
	}
	id, before := hand(), len(s.accounts())
	maria := s.invite("Maria")
	for range 7 {
		if _, _, err := s.opensAs(maria.panel, nil); err == nil {
			s.t.Fatal("she is in the account of somebody else, or in a second one of that name")
		}
	}
	if is := s.detail().OneSignIn; is == nil || !slices.Equal(is.NotJoined, []string{"Maria"}) || is.State != serverapps.OneSignInOn {
		s.t.Errorf("the owner does not hear of it: %+v", is)
	}
	if again := hand(); again != id || len(s.accounts()) != before {
		s.t.Errorf("the account made by hand is %q and was %q, %+v", again, id, s.accounts())
	}
	v = s.byPassword()
	v.words["who"] = id
	v.must("the account made by hand goes", []shelf.Request{s.in.remove})
	s.family("once the name is free", maria)
	if is := s.detail().OneSignIn; is == nil || len(is.NotJoined) != 0 {
		s.t.Errorf("she has an account now: %+v", is)
	}
	return maria
}

// byHandSteps are those of the sign-in for a login the test chose: some apps have the one of the owner in theirs.
func (s *scene) byHandSteps() []shelf.Request {
	if s.next.Test.Enter != nil && len(s.next.Test.Enter.Steps) > 0 {
		return s.next.Test.Enter.Steps
	}
	return s.next.Test.SignIn
}

// shutOut is a Popcan that has another password of the owner than the app.
func (s *scene) shutOut(old *guest) {
	s.t.Helper()
	if s.in.changes.Path == "" {
		s.t.Log("this app takes the password of the owner from Popcan at each start")
		return
	}
	v := s.byPassword()
	v.words["who"], v.words["new"] = s.is(v), newWord
	v.must("another password of the owner", []shelf.Request{s.in.changes})
	eva := s.invite("Eva")
	if _, _, err := s.opensAs(eva.panel, nil); err == nil {
		s.t.Error("an account was made without the owner")
	}
	s.arranged(serverapps.OneSignInWaits)
	if is := s.is(s.comesAs("while Popcan has the wrong password", old)); is != s.theirs[old.name] {
		s.t.Errorf("%s is %q", old.name, is)
	}
	if _, _, err := s.opensAs(s.panel, nil); err == nil {
		s.t.Error("the owner is in with a password that is wrong")
	}
	s.password = newWord
	if is := s.is(s.byPassword()); is != s.owner {
		s.t.Errorf("by hand the owner is %q", is)
	}
	s.giveLogin(s.login, s.password, serverapps.OneSignInOn)
	s.family("once Popcan has the password", old, eva)
}

func (s *scene) renamed(g *guest) {
	s.t.Helper()
	if s.in.renames.Path == "" {
		return
	}
	v := s.comesAs("before another name", g)
	v.words["who"], v.words["owner"] = s.is(v), s.login
	v.must("the name of the owner", []shelf.Request{s.in.renames})
	if w, _, err := s.opensAs(s.panel, nil); err == nil && s.is(w) != s.owner {
		s.t.Error("the owner writes into the account of somebody else")
	}
	if w, _, err := s.opensAs(g.panel, nil); err == nil && s.is(w) == s.owner {
		s.t.Error("somebody is in the account of the owner")
	}
}

func TestITAccounts(t *testing.T) {
	s := newScene(t, spec.WayAccounts)
	s.patient = true
	s.begin(place{"localhost", "8082"})
	s.install(s.next, nil)
	s.arranged(serverapps.OneSignInOn)
	if d := s.detail(); len(d.OneSignIn.Settings) > 0 {
		for _, x := range d.OneSignIn.Settings {
			if x.State != serverapps.SettingDone {
				t.Errorf("%s: %s", x.Name, x.State)
			}
		}
	}
	s.login, s.password = s.known()
	all := s.accounts()
	if n := len(slices.DeleteFunc(slices.Clone(all), func(a inside) bool { return !a.Admin })); n != 1 {
		t.Errorf("%d administrators: %+v", n, all)
	}
	s.family("at a name")
	alone := s.copy()
	set := []string{}
	if s.in.names != nil {
		set = s.things(s.byPassword())
	}

	ben := s.invite("Ben")
	s.family("with a second person", ben)
	wrong := s.enter(map[string]string{"login": "ben", "password": "not-the-word-of-ben"})
	if err := wrong.steps(append(slices.Clone(s.byHandSteps()), s.who)); err == nil {
		t.Error("a wrong password opens the account of somebody")
	}
	maria := s.namesake()
	s.twoAtOneBrowser(ben)
	s.thrownOut(ben)
	time.Sleep(s.in.rests)
	for range 2 {
		s.arrange(false, serverapps.OneSignInOn)
	}
	s.family("after two more tries", ben, maria)
	if s.in.names != nil && !slices.Equal(s.things(s.byPassword()), set) {
		t.Error("a setting was made twice")
	}

	var j serverapps.ServerJob
	s.call(http.MethodPost, "/server-apps/"+*app+"/restart", nil, &j)
	s.job(j)
	s.family("after a restart of the app", ben, maria)
	s.open(s.at)
	s.family("after a restart of Popcan", ben, maria)
	s.open(place{*homeAt, ""})
	s.family("at home", ben, maria)
	s.twoAtOneBrowser(maria)
	s.moves(place{*movedAt, ""})
	s.family("at another address", ben, maria)

	full := s.copy()
	s.restore(alone)
	s.arranged(serverapps.OneSignInOn)
	kept := s.theirs
	s.theirs = map[string]string{}
	s.family("after a copy of before they came", ben, maria)
	s.restore(full)
	s.arranged(serverapps.OneSignInOn)
	s.theirs = kept
	s.family("after the last copy", ben, maria)

	s.open(place{"localhost", "8082"})
	s.follow(ben)
	s.shutOut(ben)
	s.renamed(ben)

	s.signIn()
	s.call(http.MethodDelete, "/server-apps/"+*app+"?data=true", nil, &j)
	s.job(j)
}

func TestITAccountsUpdate(t *testing.T) {
	s := newScene(t, spec.WayAccounts)
	s.patient = true
	v := s.installOld("jo")
	s.owner = s.is(v)
	empty := s.copy()
	v.must("write", s.next.Test.Write)
	if s.in.mine.Path != "" {
		v.must("something of the owner's own", []shelf.Request{s.in.mine})
	}
	v.words["login"] = "anna"
	v.must("an account made by hand", []shelf.Request{s.in.admin})
	anna := s.enter(map[string]string{"login": "anna", "password": s.password})
	anna.must("anna", append(slices.Clone(s.byHandSteps()), s.who))
	hers := s.whoIn(anna)
	s.nextServer()

	s.update()
	if planOf(s.next.App).Admin == nil {
		s.giveLogin(s.login, s.password, serverapps.OneSignInOn)
	}
	s.arranged(serverapps.OneSignInOn)
	if s.in.mine.Path != "" {
		s.settingsInAre(serverapps.SettingYours)
		if got := s.things(s.byPassword()); !slices.Equal(got, []string{s.in.mineIs}) {
			t.Errorf("something was added beside what the owner had: %v", got)
		}
	}
	s.byPassword().must("read after the update", s.next.Test.Read)
	wanted := s.in.wanted
	s.in.wanted = nil
	guest := s.invite("Anna Smith")
	s.call(http.MethodPut, "/people/"+guest.id+"/logins/"+*app, people.PersonLogin{Login: "anna", Password: s.password}, nil)
	before := len(s.accounts())
	if is := s.is(s.comesAs("with a login the owner typed", guest)); is != hers || len(s.accounts()) != before {
		t.Errorf("anna is %q and was %q, %d accounts after %d", is, hers, len(s.accounts()), before)
	}

	s.restore(empty)
	if s.is(s.byPassword()) != s.owner {
		t.Error("another owner after the copy came back")
	}
	s.update()
	s.arranged(serverapps.OneSignInOn)
	if len(s.detail().OneSignIn.Settings) > 0 {
		s.settingsInAre(serverapps.SettingDone)
	}
	s.in.wanted = wanted
	jo := s.invite("Jo")
	s.family("with a namesake of the owner", jo)
	for _, a := range s.accounts() {
		if a.ID == s.theirs[jo.name] && strings.EqualFold(a.Name, s.login) {
			t.Error("two accounts have the login of the owner")
		}
	}
	if s.is(s.byPassword()) != s.owner {
		t.Error("the password of the owner opens another account")
	}
}

func (s *scene) settingsInAre(want serverapps.ServerAppSettingState) {
	s.t.Helper()
	for _, x := range s.detail().OneSignIn.Settings {
		if x.State != want {
			s.t.Errorf("%s: %s, not %s", x.Name, x.State, want)
		}
	}
}

var errNobody = errors.New("the app does not say who is signed in")

func (s *scene) whoIn(v *visit) string {
	s.t.Helper()
	is := v.words["who"]
	if s.who.Keep == nil {
		is = idIn(v.words["token"])
	}
	if is == "" {
		s.t.Fatal(fmt.Errorf("%w: %v", errNobody, s.who.Path))
	}
	return is
}
