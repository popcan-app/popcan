//go:build it

package shelf_test

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func (m *machine) messages() (p appposts.ServerAppMessages) {
	m.t.Helper()
	m.call(http.MethodGet, "/server-apps/"+*app+"/messages", nil, &p)
	return p
}

func (m *machine) posts(kind appposts.Kind) []appposts.AppPost {
	m.t.Helper()
	var l appposts.AppPostList
	m.call(http.MethodGet, "/app-posts?limit=200&app="+*app+"&kind="+string(kind), nil, &l)
	return l.Items
}

// write waits until each way the pack has is proved, or waits where the app has no test.
func (m *machine) write(p spec.Plan) {
	m.t.Helper()
	wants := func(all []spec.Sending) appposts.State {
		switch {
		case len(all) == 0:
			return appposts.None
		case all[0].Try == nil:
			return appposts.Waiting
		}
		return appposts.Working
	}
	m.until("the messages and the mail", 8*time.Minute, func() (bool, string) {
		is := m.messages()
		return is.Messages.State == wants(p.Messages) && is.Mail.State == wants(p.Mail), fmt.Sprintf("%+v %+v", is.Messages, is.Mail)
	})
}

func (s *scene) postsOf(g *guest) []appposts.AppPost {
	s.t.Helper()
	var l appposts.AppPostList
	if err := s.with(g.panel, func() error { return s.ask(http.MethodGet, "/me/messages?limit=200", nil, &l) }); err != nil {
		s.t.Fatal(err)
	}
	return l.Items
}

func (s *scene) gets(g *guest, title string) (p appposts.AppPost) {
	s.t.Helper()
	s.until(g.name+" to get "+title, 7*time.Minute, func() (bool, string) {
		all := s.postsOf(g)
		for _, x := range all {
			if strings.Contains(x.Title, title) {
				p = x
				return true, ""
			}
		}
		return false, fmt.Sprintf("%+v", all)
	})
	return p
}

// alone says that nobody but its person finds the words of a mail.
func (s *scene) alone(p appposts.AppPost, other *guest, secrets ...string) {
	s.t.Helper()
	said := s.run("podman", "logs", "popcan")
	for _, at := range []string{"/app-posts?limit=200", "/app-posts?app=" + *app, "/app-posts/" + p.ID, "/inbox?filter=all", "/audit"} {
		var v any
		s.call(http.MethodGet, at, nil, &v)
		said += fmt.Sprintf("%+v", v)
	}
	if err := s.with(other.panel, func() error { return s.ask(http.MethodGet, "/me/messages/"+p.ID, nil, nil) }); err == nil || !strings.Contains(err.Error(), ": 404 ") {
		s.t.Errorf("%s asks for a mail of somebody else: %v", other.name, err)
	}
	said += fmt.Sprintf("%+v", s.postsOf(other))
	for _, x := range append(secrets, p.Title) {
		if x != "" && strings.Contains(said, x) {
			s.t.Errorf("%q of a mail for one person is read by others", x)
		}
	}
}

func lastOf(link string) string {
	return link[strings.LastIndexAny(link, "/=")+1:]
}

// own is the link of a mail, which has to lead to the app.
func (s *scene) own(p appposts.AppPost) string {
	s.t.Helper()
	if p.Link == nil || !p.Link.Own {
		s.t.Fatalf("no link into the app: %+v", p)
	}
	return p.Link.URL
}

func TestITPosts(t *testing.T) {
	next, ok := packIn(t, *now)
	if !ok {
		t.Fatalf("no pack has the app %q", *app)
	}
	p := planOf(next.App)
	if p.OneSignIn == nil {
		m := &machine{t: t}
		m.install(next, chosen(m.begins(place{"localhost", "8082"}, next.App).Include))
		with := m.plan(next.App)
		m.write(with)
		m.arrive(with)
		return
	}
	s := newScene(t, p.OneSignIn.Way)
	s.begin(place{"localhost", "8082"})
	s.install(next, nil)
	s.arranged(serverapps.OneSignInOn)
	s.write(p)
	s.arrive(p)
	if len(p.Mail) == 0 {
		return
	}
	s.login, s.password = s.known()
	ben, anna := s.invite("Ben"), s.invite("Anna")
	his, hers := s.comesAs("the first time", ben), s.comesAs("the first time", anna)
	switch *app {
	case "mealie":
		s.mealie(ben, anna, his, hers)
	case "nextcloud":
		s.nextcloud(ben, anna)
	case "immich":
		s.immich(ben, anna, his)
	}
}

// arrive sends the tests once more, as the owner does, and wants them in the list and not in the Inbox.
func (m *machine) arrive(p spec.Plan) {
	m.t.Helper()
	before := map[appposts.Kind]int{}
	for kind, all := range map[appposts.Kind][]spec.Sending{appposts.Message: p.Messages, appposts.Mail: p.Mail} {
		got := m.posts(kind)
		before[kind] = len(got)
		for _, x := range got {
			m.t.Logf("%s: %q %q, link %+v, %d times", x.Kind, x.Title, x.Text, x.Link, x.Times)
			if x.For.Who != appposts.You || x.Hidden {
				m.t.Errorf("a test of the owner is for %+v", x.For)
			}
		}
		if (len(got) > 0) != (len(all) > 0) {
			m.t.Errorf("%d of %s", len(got), kind)
		}
	}
	came := m.messages()
	time.Sleep(2 * time.Second)
	var job appposts.AppPostJob
	m.call(http.MethodPost, "/server-apps/"+*app+"/messages/try", nil, &job)
	m.job(serverapps.ServerJob{ID: job.Job, Kind: serverapps.Arrange})
	is := m.messages()
	if len(p.Messages) > 0 && is.Messages.Came <= came.Messages.Came || len(p.Mail) > 0 && is.Mail.Came <= came.Mail.Came {
		m.t.Errorf("the second test did not arrive: %+v %+v", is.Messages, is.Mail)
	}
}

func (s *scene) mealie(ben, anna *guest, his, hers *visit) {
	s.t.Helper()
	his.words["mail"] = regexp.MustCompile(`"email":"([^"]+)"`).FindStringSubmatch(his.body(shelf.Request{Method: http.MethodGet, Path: "/api/users/self", Status: 200}))[1]
	hers.words["mail"] = his.words["mail"]
	// Anna asks for a new password of Ben.
	hers.body(shelf.Request{Method: http.MethodPost, Path: "/api/users/forgot-password", Body: `{"email":"{mail}"}`, Status: 200})
	p := s.gets(ben, "Forgot")
	link := s.own(p)
	token := lastOf(link)
	s.alone(p, anna, token)
	if res, _ := his.do(http.MethodGet, link, nil, ""); res.StatusCode != http.StatusOK {
		s.t.Errorf("the link of Ben answers %d", res.StatusCode)
	}
	his.words["token"] = token
	his.body(shelf.Request{Method: http.MethodPost, Path: "/api/users/reset-password", Body: `{"token":"{token}","email":"{mail}","password":"Another-4711-pass","passwordConfirm":"Another-4711-pass"}`, Status: 200})
	his.body(shelf.Request{Method: http.MethodPost, Path: "/api/auth/token", Form: map[string]string{"username": "{mail}", "password": "Another-4711-pass"}, Status: 200})

	mine := s.comesAs("for the meals", nil)
	mine.body(shelf.Request{Method: http.MethodPost, Path: "/api/households/mealplans", Body: `{"date":"2027-01-02","entryType":"dinner","title":"Leek soup","text":""}`, Status: 201})
	s.row("Meal plan entry created for 2027-01-02")
}

// row waits for something in the Inbox of the owner.
func (s *scene) row(words string) {
	s.t.Helper()
	s.until("the row with "+words, time.Minute, func() (bool, string) {
		var v any
		err := s.ask(http.MethodGet, "/inbox?filter=all", nil, &v)
		said := fmt.Sprintf("%+v %v", v, err)
		return strings.Contains(said, words), said
	})
}

func (s *scene) nextcloud(ben, anna *guest) {
	s.t.Helper()
	asks := func(v *visit, who string) {
		_, b := v.do(http.MethodGet, v.at+"/index.php/login?direct=1", nil, "")
		found := regexp.MustCompile(`data-requesttoken="([^"]+)"`).FindStringSubmatch(b)
		if found == nil {
			s.t.Fatalf("no page to ask for a new password: %.300s", b)
		}
		res, b := v.do(http.MethodPost, v.at+"/index.php/lostpassword/email", map[string]string{"requesttoken": found[1], "Content-Type": "application/x-www-form-urlencoded"}, url.Values{"user": {who}}.Encode())
		if res.StatusCode != http.StatusOK {
			s.t.Fatalf("a new password for %s: %d %.300s", who, res.StatusCode, b)
		}
	}
	accounts := s.accounts()
	uid := ""
	for _, a := range accounts {
		if a.ID != s.login && strings.Contains(occ(s, "user:info", a.ID), "display_name: Ben") {
			uid = a.ID
		}
	}
	if uid == "" {
		s.t.Fatalf("no account of Ben: %+v", accounts)
	}
	out := s.fresh()
	goes := func(v *visit, who *http.Client) {
		if _, _, err := v.browse(who, v.at+"/index.php/login?direct=1"); err != nil {
			s.t.Fatal(err)
		}
	}
	goes(out, anna.panel)
	asks(out, uid)
	p := s.gets(ben, "password reset")
	s.alone(p, anna, lastOf(strings.TrimSuffix(s.own(p), "/")), regexp.MustCompile(`/form/([^/]+)/`).FindStringSubmatch(s.own(p))[1])

	asks(out, s.login)
	link := ""
	s.until("the mail of the owner", time.Minute, func() (bool, string) {
		for _, x := range s.posts(appposts.Mail) {
			if x.For.Who == appposts.You && strings.Contains(x.Title, "password reset") {
				link = s.own(x)
			}
		}
		return link != "", ""
	})
	token := regexp.MustCompile(`/form/([^/]+)/`).FindStringSubmatch(link)[1]
	for _, g := range []*guest{ben, anna} {
		if said := fmt.Sprintf("%+v", s.postsOf(g)); strings.Contains(said, token) {
			s.t.Errorf("%s reads the link of the owner", g.name)
		}
	}
	v := s.fresh()
	s.signIn()
	goes(v, s.panel)
	_, b := v.do(http.MethodGet, link, nil, "")
	found := regexp.MustCompile(`data-requesttoken="([^"]+)"`).FindStringSubmatch(b)
	if found == nil {
		s.t.Fatalf("the link opens no page: %.300s", b)
	}
	res, b := v.do(http.MethodPost, strings.Replace(link, "/reset/form/", "/set/", 1), map[string]string{"requesttoken": found[1], "Content-Type": "application/x-www-form-urlencoded"}, url.Values{"password": {"Another-4711-pass"}, "proceed": {"false"}}.Encode())
	if res.StatusCode != http.StatusOK || !strings.Contains(b, `"success"`) {
		s.t.Errorf("the link sets no password: %d %.300s", res.StatusCode, b)
	}
}

func (s *scene) immich(ben, anna *guest, his *visit) {
	s.t.Helper()
	id := regexp.MustCompile(`"id":"([^"]+)"`).FindStringSubmatch(his.body(shelf.Request{Method: http.MethodGet, Path: "/api/users/me", Status: 200}))[1]
	mine := s.comesAs("for the album", nil)
	mine.body(shelf.Request{Method: http.MethodPost, Path: "/api/albums", Body: `{"albumName":"Secret kitchen","albumUsers":[{"userId":"` + id + `","role":"editor"}]}`, Status: 201})
	p := s.gets(ben, "Secret kitchen")
	s.alone(p, anna, lastOf(s.own(p)))
}
