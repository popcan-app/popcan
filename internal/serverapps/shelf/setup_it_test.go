//go:build it

package shelf_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/serverapps"
)

// guide is what an agent finds out about an app of the public list from its documentation.
type guide struct {
	docs string
	// file changes the file of the list.
	file func(string) string
	// pages are read before the recipes, which are tried in turn.
	pages   []string
	recipes []string
	// proof answers 200 only to somebody who is signed in, or stands in the page that hands the session to the browser.
	proof, handed string
}

const kavitaKeep = `{"token":"\"token\":\"([^\"]+)\"","refresh":"\"refreshToken\":\"([^\"]+)\"","key":"\"apiKey\":\"([^\"]+)\""}`

var guides = map[string]guide{
	"gitea": {
		docs: "https://docs.gitea.com/administration/config-cheat-sheet",
		file: func(text string) string {
			return strings.Replace(text, `      USER_UID: "1000"`, "      USER_UID: \"1000\"\n      GITEA__security__INSTALL_LOCK: \"true\"", 1)
		},
		pages: []string{"/user/sign_up", "/user/login"},
		recipes: []string{`{"first":[{"method":"POST","path":"/user/sign_up","status":303,"form":{"user_name":"{login}","email":"owner@example.com","password":"{password}","retype":"{password}"}}],
			"steps":[{"method":"POST","path":"/user/login","status":303,"form":{"user_name":"{login}","password":"{password}"}}],
			"alive":[{"method":"GET","path":"/user/settings","status":200,"has":["{login}"]}]}`},
		proof: "/user/settings",
	},
	"grafana": {
		docs: "https://grafana.com/docs/grafana/latest/setup-grafana/configure-docker/",
		file: func(string) string {
			return `name: grafana
services:
  grafana:
    image: grafana/grafana:13.0.1-security-01
    restart: unless-stopped
    environment:
      GF_SECURITY_ADMIN_USER: owner
      GF_SECURITY_ADMIN_PASSWORD: ${ADMIN_PASSWORD}
    volumes:
      - ./data:/var/lib/grafana
x-popcan:
  version: 1
  web: {service: grafana, port: 3000}
  secrets: {ADMIN_PASSWORD: {make: password}}
  admin: {login: owner, password: stash:grafana/ADMIN_PASSWORD}
`
		},
		pages: []string{"/login"},
		recipes: []string{`{"steps":[{"method":"POST","path":"/login","status":200,"json":{"user":"{login}","password":"{password}"}}],
			"alive":[{"method":"GET","path":"/api/user","status":200,"has":["\"login\":\"{login}\""]}]}`},
		proof: "/api/user",
	},
	"kavita": {
		docs:  "https://wiki.kavitareader.com/getting-started/",
		pages: []string{"/login"},
		recipes: []string{`{"first":[{"method":"POST","path":"/api/account/register","status":200,"json":{"username":"{login}","password":"{password}","email":""}}],
			"steps":[{"method":"POST","path":"/api/account/login","status":200,"json":{"username":"{login}","password":"{password}","apiKey":""},"keep":` + kavitaKeep + `}],
			"alive":[{"method":"GET","path":"/api/account","status":200,"heads":{"Authorization":"Bearer {token}"}}],
			"store":{"kavita-user":"{\"username\":\"{login}\",\"token\":\"{token}\",\"refreshToken\":\"{refresh}\",\"apiKey\":\"{key}\",\"roles\":[\"Admin\"]}"}}`},
		handed: "kavita-user",
	},
}

// player calls the tools of a setup as an agent that read the guide would.
type player struct {
	t     *testing.T
	g     guide
	mu    sync.Mutex
	plan  string
	last  string
	calls []string
	tried serverapps.RecipeTried
	pages int
	at    int
}

func called(name string, in any) string {
	b, _ := json.Marshal(in)
	return fmt.Sprintf(`{"type":"tool_use","id":"tu_%d","name":%q,"input":%s}`, time.Now().UnixNano(), name, b)
}

// turn answers what the chat said last. name is the tool that said it, nothing for a message.
func (p *player) turn(name, said string) string {
	switch name {
	case "":
		if strings.HasPrefix(said, "The owner allowed it") {
			return called("server_app_apply", map[string]string{"plan": p.plan})
		}
		return called("server_app_look", map[string]bool{"file": true})
	case "server_app_look":
		var look serverapps.ServerAppLook
		if err := json.NewDecoder(strings.NewReader(said)).Decode(&look); err != nil {
			return "The look cannot be read: " + err.Error()
		}
		switch {
		case !look.Installed && p.g.docs != "":
			p.last = said
			return called("http_fetch", map[string]any{"url": p.g.docs, "maxBytes": 4096})
		case look.Installed && look.Job != nil && look.Job.Status == serverapps.JobFailed:
			return called("server_app_log", map[string]int{"lines": 50})
		case look.Installed && !look.Recipe:
			return called("server_app_signin", map[string]string{})
		}
		return called("server_app_backup", map[string]bool{})
	case "http_fetch":
		in := map[string]any{}
		if p.g.file != nil {
			_, after, _ := strings.Cut(p.last, "Its files.")
			from, to := strings.Index(after, `{"compose"`), strings.LastIndex(after, "}")
			var f serverapps.ServerAppFiles
			if from < 0 || json.Unmarshal([]byte(after[from:to+1]), &f) != nil {
				return "The file cannot be read."
			}
			in["compose"] = p.g.file(f.Compose)
		}
		return called("server_app_draft", in)
	case "server_app_draft":
		var c struct{ Plan *serverapps.ServerAppPlan }
		if err := json.NewDecoder(strings.NewReader(said)).Decode(&c); err != nil || c.Plan == nil {
			return "There is no plan."
		}
		p.plan = c.Plan.Hash
		return called("server_app_apply", map[string]string{"plan": p.plan})
	case "server_app_signin":
		if strings.HasPrefix(said, `{"code"`) {
			if err := json.Unmarshal([]byte(said), &p.tried); err != nil || p.tried.Code == serverapps.TriedWorked {
				return called("server_app_backup", map[string]bool{"try": true})
			}
		}
		if p.pages < len(p.g.pages) {
			p.pages++
			return called("server_app_signin", map[string]string{"page": p.g.pages[p.pages-1]})
		}
		if p.at < len(p.g.recipes) {
			p.at++
			return called("server_app_signin", map[string]json.RawMessage{"recipe": json.RawMessage(p.g.recipes[p.at-1])})
		}
		return called("server_app_backup", map[string]bool{"try": true})
	case "server_app_backup":
		var c serverapps.ServerAppCopyLook
		if json.Unmarshal([]byte(said), &c) == nil && c.Job != nil {
			return "I wait for the copy."
		}
		return called("server_app_report", map[string]any{"works": []string{"The app runs."}, "fails": []string{}, "left": []string{"I did not set up mail."}, "guide": "One container."})
	}
	return "Done."
}

func (p *player) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var in struct {
		Messages []struct {
			Content []struct {
				Type, Text, Name string
				Content          json.RawMessage
			}
		}
	}
	_ = json.Unmarshal(b, &in)
	name := ""
	var all strings.Builder
	if n := len(in.Messages); n > 0 {
		for _, x := range in.Messages[n-1].Content {
			all.WriteString(x.Text)
			var parts []struct{ Text string }
			var plain string
			if json.Unmarshal(x.Content, &parts) == nil {
				for _, y := range parts {
					all.WriteString(y.Text)
				}
			} else if json.Unmarshal(x.Content, &plain) == nil {
				all.WriteString(plain)
			}
			if x.Type == "tool_result" && n > 1 {
				before := in.Messages[n-2].Content
				name = before[len(before)-1].Name
			}
		}
	}
	said := all.String()
	p.mu.Lock()
	p.calls = append(p.calls, fmt.Sprintf("%s said: %.1500s", name, said))
	turn := p.turn(name, said)
	p.calls = append(p.calls, fmt.Sprintf("the agent: %.900s", turn))
	p.mu.Unlock()
	stop := "end_turn"
	if strings.HasPrefix(turn, `{"type":"tool_use"`) {
		stop = "tool_use"
	} else {
		text, _ := json.Marshal(turn)
		turn = `{"type":"text","text":` + string(text) + `}`
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = fmt.Fprintf(w, `{"id":"msg_1","type":"message","role":"assistant","model":"m","stop_reason":%q,"content":[%s],"usage":{"input_tokens":10,"output_tokens":5}}`, stop, turn)
}

// TestITSetup has an agent of a script set an app of the public list up, with nothing made up but the model. The owner
// presses twice: to begin, and to agree.
func TestITSetup(t *testing.T) {
	g, ok := guides[*app]
	if !ok {
		t.Fatal("no guide for this app")
	}
	p := &player{t: t, g: g}
	l, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	s := &http.Server{Handler: p, ReadHeaderTimeout: time.Minute}
	go func() { _ = s.Serve(l) }()
	defer s.Close()
	m := &machine{t: t}
	m.open(place{*first, ""})
	defer func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, x := range p.calls {
			t.Log(x)
		}
	}()
	for k, v := range map[string]string{"agent.enabled": "true", "agent.consent": "true"} {
		m.call(http.MethodPut, "/settings/"+k, map[string]string{"value": v}, nil)
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	m.call(http.MethodPost, "/agent/connections", map[string]string{"name": "Script", "provider": agent.ProviderAnthropic, "model": "m", "baseUrl": "http://" + net.JoinHostPort(*first, port), "apiKey": "of-a-script"}, nil)
	m.began = held{}
	var is serverapps.ServerAppSetup
	m.call(http.MethodPost, "/server-apps/"+*app+"/setup", map[string]string{"wish": "For my home"}, &is)
	chat, asked := is.Chat, 0
	m.until("the setup", 20*time.Minute, func() (bool, string) {
		if err := m.ask(http.MethodGet, "/server-apps/"+*app+"/setup", nil, &is); err != nil {
			return false, err.Error()
		}
		if is.State == serverapps.SetupWaits {
			asked += m.agrees(is)
		}
		return is.State == serverapps.SetupDone || is.State == serverapps.SetupStopped, string(is.State) + " " + string(is.Why)
	})
	for _, f := range is.Facts {
		t.Logf("%s: %s %s", f.Code, f.State, f.Why)
	}
	if is.State != serverapps.SetupDone || is.Chat != chat || asked != 1 {
		t.Fatalf("%+v, asked %d times", is, asked)
	}
	m.signedIn(g)
	m.signIn()
	var j serverapps.ServerJob
	m.call(http.MethodDelete, "/server-apps/"+*app+"?data=true", nil, &j)
	m.job(j)
}

func (m *machine) agrees(is serverapps.ServerAppSetup) int {
	m.t.Helper()
	if is.Plan != "" {
		m.call(http.MethodPost, "/server-apps/"+*app+"/apply", serverapps.ServerAppApply{Plan: is.Plan, Yes: true}, nil)
		return 1
	}
	var box struct{ Items []inbox.InboxItem }
	m.call(http.MethodGet, "/inbox?filter=needs", nil, &box)
	for _, it := range box.Items {
		if it.Chat == is.Chat && it.Status == inbox.StatusPending {
			m.t.Log("the owner is asked: " + it.Title)
			m.call(http.MethodPost, "/inbox/"+it.ID+"/decision", map[string]string{"decision": string(inbox.AllowOnce), "nonce": it.Nonce}, nil)
			return 1
		}
	}
	return 0
}

// signedIn opens the app as the owner does and looks whether it knows them.
func (m *machine) signedIn(g guide) {
	m.t.Helper()
	d := m.detail()
	v := &visit{m: m, c: client(m.t), at: d.Address, words: map[string]string{}}
	res, _ := v.do(http.MethodGet, d.Opens, nil, "")
	to, err := url.Parse(res.Header.Get("Location"))
	if err != nil || to.Query().Get("n") == "" {
		m.t.Fatalf("the door answered %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	var in struct{ URL string }
	m.call(http.MethodPost, "/door/"+*app+"/enter", map[string]string{"nonce": to.Query().Get("n")}, &in)
	res, b := v.do(http.MethodGet, in.URL, nil, "")
	m.t.Logf("the way in answered %d, %d bytes", res.StatusCode, len(b))
	if g.handed != "" && !strings.Contains(b, g.handed) {
		m.t.Errorf("the page that lets the owner in does not hand the session over: %.600s", b)
	}
	if g.proof == "" {
		return
	}
	if res, b := v.do(http.MethodGet, v.at+g.proof, nil, ""); res.StatusCode != http.StatusOK {
		m.t.Errorf("the owner is not signed in: %d %.300s", res.StatusCode, b)
	}
}
