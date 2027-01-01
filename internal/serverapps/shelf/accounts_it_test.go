//go:build it

package shelf_test

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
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

var bearer = map[string]string{"Authorization": "Bearer {token}"}

var navidrome = map[string]string{"X-ND-Authorization": "Bearer {token}"}

func init() {
	inApps["mealie"] = insides{
		who:   shelf.Request{Method: http.MethodGet, Path: "/api/users/self", Status: 200, Keep: map[string]string{"who": `"id":"([^"]+)"`}},
		again: []shelf.Request{{Method: http.MethodGet, Path: "/api/users/self", Status: 200}},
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
		things: lists(shelf.Request{Method: http.MethodGet, Path: "/api/foods?perPage=-1", Heads: bearer, Status: 200}, func(body string) ([]string, error) {
			var in struct{ Items []struct{ Name string } }
			err := json.Unmarshal([]byte(body), &in)
			out := []string{}
			for _, x := range in.Items {
				out = append(out, x.Name)
			}
			slices.Sort(out)
			return out, err
		}),
		wanted:  []string{"rice", "salt"},
		mine:    sends(shelf.Request{Method: http.MethodPost, Path: "/api/foods", Heads: bearer, Body: `{"name":"Mine"}`, Status: 201}),
		mineIs:  "Mine",
		hand:    "Maria",
		admin:   sends(shelf.Request{Method: http.MethodPost, Path: "/api/admin/users", Heads: bearer, Body: `{"username":"{login}","fullName":"By hand","email":"by-hand@example.com","password":"{password}","admin":true}`, Status: 201}),
		remove:  sends(shelf.Request{Method: http.MethodDelete, Path: "/api/admin/users/{who}", Heads: bearer, Status: 200}),
		changes: sends(shelf.Request{Method: http.MethodPut, Path: "/api/users/password", Heads: bearer, Body: `{"currentPassword":"{password}","newPassword":"{new}"}`, Status: 200}),
		renames: shelf.Request{Method: http.MethodPut, Path: "/api/users/{who}", Heads: bearer, Body: `{"username":"{owner}","fullName":"Ben","email":"ben@example.com","group":"Home","household":"Family"}`, Status: 200},
		may: []shelf.Request{
			{Method: http.MethodPost, Path: "/api/recipes", Heads: bearer, Body: `{"name":"Soup of the family"}`, Status: 201},
			{Method: http.MethodGet, Path: "/api/recipes/soup-of-the-family", Heads: bearer, Status: 200},
		},
		mayNot: []shelf.Request{{Method: http.MethodGet, Path: "/api/admin/users", Heads: bearer, Status: 403}},
	}
	inApps["memos"] = insides{
		who:   shelf.Request{Method: http.MethodGet, Path: "/api/auth/me", Heads: bearer, Status: 200, Keep: map[string]string{"who": `"username":"([^"]+)"`}},
		again: []shelf.Request{{Method: http.MethodPost, Path: "/memos.api.AuthService/RefreshToken", Heads: map[string]string{"Content-Type": "application/json"}, Body: `{}`, Status: 200, Keep: map[string]string{"token": `"accessToken":"([^"]+)"`}}},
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
		hand:    "maria",
		admin:   sends(shelf.Request{Method: http.MethodPost, Path: "/api/users", Heads: bearer, Body: `{"username":"{login}","password":"{password}","role":"ADMIN"}`, Status: 200}),
		remove:  sends(shelf.Request{Method: http.MethodDelete, Path: "/api/users/{who}", Heads: bearer, Status: 200}),
		changes: sends(shelf.Request{Method: http.MethodPatch, Path: "/api/users/{who}?updateMask=password", Heads: bearer, Body: `{"password":"{new}"}`, Status: 200}),
		stream:  shelf.Request{Method: http.MethodGet, Path: "/api/sse", Heads: bearer, Status: 200},
		may:     []shelf.Request{{Method: http.MethodPost, Path: "/api/memos", Heads: bearer, Body: `{"content":"of the family","visibility":"PRIVATE"}`, Status: 200}},
		mayNot:  []shelf.Request{{Method: http.MethodGet, Path: "/api/users", Heads: bearer, Status: 403}},
	}
	inApps["navidrome"] = insides{
		who:   shelf.Request{Method: http.MethodGet, Path: "/api/keepalive/keepalive", Heads: navidrome, Status: 200},
		again: []shelf.Request{{Method: http.MethodGet, Path: "/api/keepalive/keepalive", Heads: navidrome, Status: 200}},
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
		hand:    "Maria",
		admin:   sends(shelf.Request{Method: http.MethodPost, Path: "/api/user", Heads: navidrome, Body: `{"userName":"{login}","name":"By hand","password":"{password}","isAdmin":true}`, Status: 200}),
		remove:  sends(shelf.Request{Method: http.MethodDelete, Path: "/api/user/{who}", Heads: navidrome, Status: 200}),
		changes: sends(shelf.Request{Method: http.MethodPut, Path: "/api/user/{who}", Heads: navidrome, Body: `{"id":"{who}","userName":"{login}","name":"Owner","isAdmin":true,"currentPassword":"{password}","password":"{new}"}`, Status: 200}),
		stream:  shelf.Request{Method: http.MethodGet, Path: "/api/events", Heads: navidrome, Status: 200},
		may:     []shelf.Request{{Method: http.MethodPost, Path: "/api/playlist", Heads: navidrome, Body: `{"name":"of the family"}`, Status: 200}},
		mayNot:  []shelf.Request{{Method: http.MethodGet, Path: "/api/user", Heads: navidrome, Status: 403}},
	}
	self := shelf.Request{Method: http.MethodGet, Path: "/api/users?username=self", Status: 200}
	who := self
	who.Keep = map[string]string{"who": `"username":"([^"]+)"`}
	inApps["filebrowser"] = insides{
		who: who, again: []shelf.Request{self}, rests: time.Minute,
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
		hand: "maria",
		admin: sends(shelf.Request{
			Method: http.MethodPost, Path: "/api/users", Heads: map[string]string{"X-Password": "{password}"}, Status: 201,
			Body: `{"which":[],"data":{"username":"{login}","password":"{password}","loginMethod":"password","permissions":{"admin":true},"scopes":[{"name":"srv","scope":"/"}]}}`,
		}),
		remove: sends(shelf.Request{Method: http.MethodDelete, Path: "/api/users?username={who}", Heads: map[string]string{"X-Password": "{password}"}, Status: 200}),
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

func init() {
	inApps["jellyfin"] = inJellyfin()
	inApps["freshrss"] = inFreshRSS()
}

func inJellyfin() insides {
	heads := map[string]string{"Authorization": `MediaBrowser Client="Test", Device="Test", DeviceId="test", Version="1", Token="{token}"`}
	who := shelf.Request{Method: http.MethodGet, Path: "/Users/Me", Heads: heads, Status: 200, Keep: map[string]string{"who": `"Id":"([^"]+)"`}}
	return insides{
		who: who, again: []shelf.Request{who}, token: "jellyfin_credentials", tokenIs: `"AccessToken":"([^"]+)"`,
		users: shelf.Request{Method: http.MethodGet, Path: "/Users", Heads: heads, Status: 200},
		people: func(body string) ([]inside, error) {
			var in []struct {
				ID, Name string
				Policy   struct{ IsAdministrator bool }
			}
			err := json.Unmarshal([]byte(body), &in)
			out := []inside{}
			for _, u := range in {
				out = append(out, inside{u.ID, u.Name, u.Policy.IsAdministrator})
			}
			return out, err
		},
		things: func(s *scene, v *visit) ([]string, error) {
			s.t.Helper()
			v.must("who is signed in", []shelf.Request{who})
			var in struct{ Items []struct{ Name string } }
			err := json.Unmarshal([]byte(v.body(shelf.Request{Method: http.MethodGet, Path: "/UserViews?userId={who}", Heads: heads, Status: 200})), &in)
			out := []string{}
			for _, x := range in.Items {
				out = append(out, x.Name)
			}
			slices.Sort(out)
			return out, err
		},
		wanted: []string{"Films", "Series"},
		admin: func(s *scene, v *visit) {
			s.t.Helper()
			var made struct {
				ID     string
				Policy map[string]any
			}
			if err := json.Unmarshal([]byte(v.body(shelf.Request{Method: http.MethodPost, Path: "/Users/New", Heads: heads, Body: `{"Name":"{login}","Password":"{password}"}`, Status: 200})), &made); err != nil {
				s.t.Fatal(err)
			}
			made.Policy["IsAdministrator"] = true
			policy, err := json.Marshal(made.Policy)
			if err != nil {
				s.t.Fatal(err)
			}
			v.body(shelf.Request{Method: http.MethodPost, Path: "/Users/" + made.ID + "/Policy", Heads: heads, Body: string(policy), Status: 204})
		},
		remove:  sends(shelf.Request{Method: http.MethodDelete, Path: "/Users/{who}", Heads: heads, Status: 204}),
		changes: sends(shelf.Request{Method: http.MethodPost, Path: "/Users/Password?userId={who}", Heads: heads, Body: `{"CurrentPw":"{password}","NewPw":"{new}"}`, Status: 204}),
		mayNot:  []shelf.Request{{Method: http.MethodGet, Path: "/Library/VirtualFolders", Heads: heads, Status: 403}},
	}
}

func inFreshRSS() insides {
	// A page goes on with what it read before for up to two seconds.
	program := func(s *scene, input string, args ...string) {
		s.t.Helper()
		s.insideWith(input, "web", "www-data", args...)
		time.Sleep(3 * time.Second)
	}
	who := shelf.Request{Method: http.MethodGet, Path: "/i/?c=user&a=profile", Status: 200, Keep: map[string]string{"who": `id="current_user"[^>]* value="([^"]+)"`}}
	return insides{
		who: who, again: []shelf.Request{who},
		pages: true,
		roll: func(s *scene) string {
			s.t.Helper()
			_, out, _ := strings.Cut(s.inside("web", "www-data", "./cli/user-info.php", "--json", "--no-db-size", "--no-db-counts"), "[")
			return "[" + out
		},
		people: func(body string) ([]inside, error) {
			var in []struct {
				User           string
				Default, Admin bool
			}
			err := json.Unmarshal([]byte(body), &in)
			out := []inside{}
			for _, u := range in {
				out = append(out, inside{u.User, u.User, u.Default || u.Admin})
			}
			return out, err
		},
		admin: func(s *scene, v *visit) {
			s.t.Helper()
			program(s, v.words["password"], "./cli/create-user.php", "--user", v.words["login"], "--password-file", "-")
		},
		remove: func(s *scene, v *visit) {
			s.t.Helper()
			program(s, "", "./cli/delete-user.php", "--user", v.words["who"])
		},
		changes: func(s *scene, v *visit) {
			s.t.Helper()
			program(s, v.words["new"], "./cli/update-user.php", "--user", v.words["who"], "--password-file", "-", "--api-password", v.words["new"])
		},
		private:   shelf.Request{Method: http.MethodGet, Path: "/i/?c=subscription", Status: 200},
		privateIs: "Popcan shelf",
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
	for range 8 {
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
	mine := s.comesAs(when, nil)
	is := s.is(mine)
	if s.in.privateIs != "" && !strings.Contains(mine.body(s.in.private), s.in.privateIs) {
		s.t.Errorf("%s: the owner does not see what they wrote", when)
	}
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
		if s.in.privateIs != "" && strings.Contains(v.body(s.in.private), s.in.privateIs) {
			s.t.Errorf("%s: %q sees what the owner keeps", when, g.name)
		}
		if s.in.things != nil && !holdsAll(s.things(v), s.in.wanted) {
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
	v.words["login"] = s.in.hand
	s.in.admin(s, v)
	hand := func() string {
		v := s.enter(wordsFor(s.in.hand, s.password))
		v.must("the account made by hand", append(slices.Clone(s.recipe()), s.who))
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
	s.shown(maria, people.AccountTaken)
	if again := hand(); again != id || len(s.accounts()) != before {
		s.t.Errorf("the account made by hand is %q and was %q, %+v", again, id, s.accounts())
	}
	v = s.byPassword()
	v.words["who"] = id
	s.in.remove(s, v)
	s.family("once the name is free", maria)
	if is := s.detail().OneSignIn; is == nil || len(is.NotJoined) != 0 {
		s.t.Errorf("she has an account now: %+v", is)
	}
	return maria
}

// shown is what the page with the people says about the account of somebody.
func (s *scene) shown(g *guest, want people.AccountState) {
	s.t.Helper()
	s.signIn()
	var all []people.Person
	s.call(http.MethodGet, "/people", nil, &all)
	i := slices.IndexFunc(all, func(p people.Person) bool { return p.ID == g.id })
	if i < 0 || len(all[i].Accounts) != 1 || all[i].Accounts[0].State != want {
		s.t.Errorf("%s is shown as %+v, not %s", g.name, all, want)
	}
}

// byTheirs is somebody who types the password Popcan made for them into the page of the app, and then a wrong one.
func (s *scene) byTheirs(g *guest) {
	s.t.Helper()
	var l people.PersonLogin
	if err := s.with(g.panel, func() error { return s.ask(http.MethodPost, "/me/apps/"+*app+"/login", nil, &l) }); err != nil {
		s.t.Fatalf("%s does not see their password: %v", g.name, err)
	}
	types := func(password string) (string, error) {
		v := s.fresh()
		if _, _, err := v.browse(g.panel, v.at+"/"); err != nil {
			s.t.Fatal(err)
		}
		maps.Copy(v.words, wordsFor(l.Login, password))
		if err := v.steps(append(slices.Clone(s.recipe()), s.who)); err != nil {
			return "", err
		}
		return s.whoIn(v), nil
	}
	if is, err := types(l.Password); err != nil || is != s.theirs[g.name] {
		s.t.Errorf("with the password %s is %q and was %q: %v", g.name, is, s.theirs[g.name], err)
	}
	if is, err := types(l.Password + "x"); err == nil {
		s.t.Errorf("a wrong password opens the account of %s as %q", g.name, is)
	}
}

// deleted has the owner delete an account that Popcan made. Its person gets a new one.
func (s *scene) deleted(g *guest, others ...*guest) {
	s.t.Helper()
	v := s.byPassword()
	v.words["who"] = s.theirs[g.name]
	s.in.remove(s, v)
	delete(s.theirs, g.name)
	s.family("after the owner deleted an account", append(others, g)...)
}

// shutOut is a Popcan that has another password of the owner than the app.
func (s *scene) shutOut(old *guest) {
	s.t.Helper()
	if s.in.changes == nil {
		s.t.Log("this app takes the password of the owner from Popcan at each start")
		return
	}
	v := s.byPassword()
	v.words["who"], v.words["new"] = s.is(v), newWord
	s.in.changes(s, v)
	eva := s.invite("Eva")
	if _, _, err := s.opensAs(eva.panel, nil); err == nil {
		s.t.Error("an account was made without the owner")
	}
	s.shown(eva, people.AccountItself)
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
	s.settingsAre(serverapps.SettingDone, "")
	s.login, s.password = s.known()
	all := s.accounts()
	if n := len(slices.DeleteFunc(slices.Clone(all), func(a inside) bool { return !a.Admin })); n != 1 {
		t.Errorf("%d administrators: %+v", n, all)
	}
	if s.in.privateIs != "" {
		s.byPassword().must("write", s.next.Test.Write)
	}
	s.family("at a name")
	alone := s.copy()
	set := []string{}
	if s.in.things != nil {
		set = s.things(s.byPassword())
	}

	ben := s.invite("Ben")
	s.family("with a second person", ben)
	s.byTheirs(ben)
	maria := s.namesake()
	s.twoAtOneBrowser(ben)
	s.thrownOut(ben)
	time.Sleep(s.in.rests)
	for range 2 {
		s.arrange(false, serverapps.OneSignInOn)
	}
	s.family("after two more tries", ben, maria)
	if s.in.things != nil && !slices.Equal(s.things(s.byPassword()), set) {
		t.Error("a setting was made twice")
	}

	var j serverapps.ServerJob
	s.call(http.MethodPost, "/server-apps/"+*app+"/restart", nil, &j)
	s.job(j)
	s.family("after a restart of the app", ben, maria)
	s.open(s.at)
	s.family("after a restart of Popcan", ben, maria)
	s.deleted(ben, maria)
	s.goes(place{*homeAt, ""}, s.next.App)
	s.family("at home", ben, maria)
	s.twoAtOneBrowser(maria)
	s.goes(place{*movedAt, ""}, s.next.App)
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

	s.goes(place{"localhost", "8082"}, s.next.App)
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
	v := s.installOld()
	s.owner = s.is(v)
	empty := s.copy()
	v.must("write", s.next.Test.Write)
	if s.in.mine != nil {
		s.in.mine(s, v)
	}
	had := []string{}
	if s.in.things != nil {
		had = s.things(v)
	}
	v.words["login"] = "anna"
	s.in.admin(s, v)
	anna := s.enter(wordsFor("anna", s.password))
	anna.must("anna", append(slices.Clone(s.recipe()), s.who))
	hers := s.whoIn(anna)
	s.nextServer()

	s.update()
	s.takes(serverapps.OneSignInOn)
	before := serverapps.SettingYours
	if s.set {
		before = serverapps.SettingDone
	}
	s.settingsAre(before, "")
	if s.in.things != nil {
		if got := s.things(s.byPassword()); !slices.Equal(got, had) {
			t.Errorf("something was added beside what the owner had: %v, not %v", got, had)
		}
	}
	s.byPassword().must("read after the update", s.next.Test.Read)
	wanted := s.in.wanted
	s.in.wanted = nil
	guest := s.invite("Anna Smith")
	s.call(http.MethodPut, "/people/"+guest.id+"/logins/"+*app, people.PersonLogin{Login: "anna", Password: s.password}, nil)
	n := len(s.accounts())
	if is := s.is(s.comesAs("with a login the owner typed", guest)); is != hers || len(s.accounts()) != n {
		t.Errorf("anna is %q and was %q, %d accounts after %d", is, hers, len(s.accounts()), n)
	}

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
	s.in.wanted = wanted
	if s.in.privateIs != "" {
		s.byPassword().must("write again", s.next.Test.Write)
	}
	jo := s.invite(s.namesOwner())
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
