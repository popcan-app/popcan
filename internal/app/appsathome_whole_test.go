package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/door/doortest"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/store"
)

const homeFile = `name: %s
services:
  web:
    image: example.org/notes:1
    environment: {BASE_URL: $PopcanAddress}
x-popcan:
  version: 1
  web: {service: web, port: 80}
x-casaos:
  tips:
    before_install: {en_us: "The first name is admin."}
`

// addressed keeps the address each app was last made with.
type addressed struct {
	*runtest.Fake
	mu sync.Mutex
	at map[string]string
}

func (r *addressed) Prepare(ctx context.Context, s run.Slot) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, v := range s.Plan.Services[0].Env {
		r.at[s.Plan.App] = s.Fill(v.Value)
	}
	return r.Fake.Prepare(ctx, s)
}

func (r *addressed) address(app string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.at[app]
}

// anApp signs people in with a cookie of its own and says who is in.
func anApp(t *testing.T, name string) string {
	t.Helper()
	const session = "session"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" && r.Method == http.MethodPost {
			http.SetCookie(w, &http.Cookie{Name: session, Value: "in-" + name, Path: "/", HttpOnly: true})
			return
		}
		c, err := r.Cookie(session)
		if err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, name+" has "+c.Value)
	}))
	t.Cleanup(s.Close)
	return strings.TrimPrefix(s.URL, "http://")
}

// homeNetwork is one computer beside a server that may start again.
type homeNetwork struct{ a *App }

func (h *homeNetwork) RoundTrip(r *http.Request) (*http.Response, error) {
	in := r.Clone(r.Context())
	in.RequestURI, in.Host, in.RemoteAddr = r.URL.RequestURI(), r.URL.Host, "192.168.1.7:50000"
	if in.Body == nil {
		in.Body = http.NoBody
	}
	w := httptest.NewRecorder()
	port, _ := strconv.Atoi(r.URL.Port())
	if port == 8080 {
		h.a.Handler().ServeHTTP(w, in)
	} else {
		h.a.theDoor().AtPort(port).ServeHTTP(w, in)
	}
	return w.Result(), nil
}

// TestTwoCopiesOfAnAppAtHome goes from the file to a session that outlives a restart of the server. Only the engine and
// the registry are made up, and the browser keeps its cookies by the host alone.
func TestTwoCopiesOfAnAppAtHome(t *testing.T) {
	t.Parallel()
	dir, runs := t.TempDir(), &addressed{Fake: runtest.NewFake(time.Now), at: map[string]string{}}
	written := filepath.Join(t.TempDir(), "address")
	if err := os.WriteFile(written, []byte("192.168.1.20:8080\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	names := []string{"notes", "notes2"}
	dialer := doortest.Dialer{}
	for _, n := range names {
		dialer[n+"/web:80"] = anApp(t, n)
	}
	start := func() *App {
		a, err := Build(t.Context(), config.Config{DataDir: dir, Listen: ":8080"}, filepath.Join(dir, "popcan.db"), store.NopLogger(), func(a *App) {
			a.own, a.here.file = withAppPorts(ports("0.0.0.0:8080", "0.0.0.0:8081")), written
			a.serverSide.ground = &serverAppGround{runtimes: serverappstest.Runtimes{"": runs}, digests: &serverappstest.Digests{}, dialer: dialer}
		})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	home := &homeNetwork{a: start()}
	defer func() { _ = home.a.Close() }()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	browser := &http.Client{Jar: jar, Transport: home, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ask := func(method, address, body string) (int, http.Header, string) {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), method, address, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Accept", "text/html")
		if method != http.MethodGet {
			r.Header.Set("Origin", r.URL.Scheme+"://"+r.URL.Host)
		}
		if r.URL.Port() == "8080" {
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set(api.CSRFHeader, "1")
		}
		res, err := browser.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, res.Header, string(b)
	}
	call := func(method, path, body string, into any) {
		t.Helper()
		code, _, b := ask(method, homePanel+"/api/v1"+path, body)
		if code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, code, b)
		}
		if err := json.Unmarshal([]byte(b), into); err != nil {
			t.Fatal(err)
		}
	}

	tok, err := home.a.Auth.NewSetupToken(t.Context(), auth.PurposeSetup, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	var session map[string]any
	call(http.MethodPost, "/session/setup", `{"token":"`+tok+`","name":"Me","password":"`+hostsPassword+`"}`, &session)
	if err := home.a.Settings.Set(t.Context(), serverapps.Setting, "true"); err != nil {
		t.Fatal(err)
	}

	at := map[string]string{}
	for i, name := range names {
		file, err := json.Marshal(serverapps.ServerAppFiles{Compose: fmt.Sprintf(homeFile, name)})
		if err != nil {
			t.Fatal(err)
		}
		var c serverapps.ServerAppCheck
		call(http.MethodPut, "/server-apps/"+name+"/draft", string(file), &c)
		if c.Plan == nil {
			t.Fatalf("%+v", c)
		}
		var done serverapps.ServerAppApplied
		call(http.MethodPost, "/server-apps/"+name+"/apply", `{"plan":"`+c.Plan.Hash+`","yes":true}`, &done)
		for end := time.Now().Add(30 * time.Second); done.Job.Status == serverapps.JobRunning && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			call(http.MethodGet, "/server-jobs/"+done.Job.ID, "", done.Job)
		}
		var is serverapps.ServerAppDetail
		call(http.MethodGet, "/server-apps/"+name, "", &is)
		at[name] = "http://192.168.1.20:" + strconv.Itoa(config.FirstAppPort+i)
		if is.State != serverapps.Running || is.Address != at[name] || is.Opens != at[name]+"/" || is.Card == nil || is.Card.Says != "The first name is admin." {
			t.Fatalf("%+v %+v", is, is.Card)
		}
		if got := runs.address(name); got != at[name] {
			t.Errorf("%s was told that it is at %q", name, got)
		}
	}

	hashes := map[string]string{}
	for _, name := range names {
		code, head, body := ask(http.MethodGet, at[name]+"/", "")
		hash, ok := strings.CutPrefix(head.Get("Location"), homePanel+"/open/"+name+"?n=")
		if !ok {
			t.Fatal(code, head, body)
		}
		hashes[name] = hash
	}
	for _, name := range names {
		var to struct{ URL string }
		call(http.MethodPost, "/door/"+name+"/enter", `{"nonce":"`+hashes[name]+`"}`, &to)
		if code, head, body := ask(http.MethodGet, to.URL, ""); code != http.StatusOK || leads(t, strings.NewReader(body)) != at[name]+"/" {
			t.Fatal(code, head, body)
		}
		if code, _, body := ask(http.MethodGet, at[name]+"/", ""); code != http.StatusUnauthorized {
			t.Errorf("%s before the sign-in: %d %q", name, code, body)
		}
		if code, _, body := ask(http.MethodPost, at[name]+"/login", "x"); code != http.StatusOK {
			t.Fatal(code, body)
		}
	}
	still := func(when string) {
		t.Helper()
		for _, name := range names {
			if code, _, body := ask(http.MethodGet, at[name]+"/", ""); code != http.StatusOK || body != name+" has in-"+name {
				t.Errorf("%s: %s: %d %q", when, name, code, body)
			}
		}
	}
	still("side by side")
	if err := home.a.Close(); err != nil {
		t.Fatal(err)
	}
	home.a = start()
	still("after a restart")
}
