package serverapps_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
)

// place is an app that keeps its accounts and lets each test say how its pages look.
type place struct {
	mu     sync.Mutex
	users  map[string]string
	pages  map[string]string
	login  func(p *place, w http.ResponseWriter, r *http.Request)
	seen   []string
	cookie bool
}

func (p *place) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.seen = append(p.seen, r.Method+" "+r.URL.Path)
	if r.Method == http.MethodPost {
		p.login(p, w, r)
		return
	}
	c, _ := r.Cookie("sid")
	if c != nil && r.URL.Path == "/" {
		_, _ = io.WriteString(w, `<html><a href="/out">Sign out</a></html>`)
		return
	}
	page, ok := p.pages[r.URL.Path]
	if to, is := strings.CutPrefix(page, "to "); is {
		http.Redirect(w, r, to, http.StatusFound)
		return
	}
	if !ok {
		if page, ok = p.pages["*"]; !ok {
			http.NotFound(w, r)
			return
		}
	}
	_, _ = io.WriteString(w, page)
}

func said(r *http.Request) map[string]string {
	out := map[string]string{}
	_ = json.NewDecoder(r.Body).Decode(&out)
	return out
}

func (r *rig) guesses() serverapps.RecipeTried {
	r.t.Helper()
	return did[serverapps.RecipeTried](r.t)(r.m.SetupSignIn(r.t.Context(), app, nil, agent))
}

func (p *place) has(user, password string) bool { return user != "" && p.users[user] == password }

func TestALoginBehindALinkIsFoundWithItsSignUp(t *testing.T) {
	t.Parallel()
	p := &place{users: map[string]string{}, pages: map[string]string{
		"/":              `<html><a href="/explore">Explore</a><a href="/account/enter">Sign In</a></html>`,
		"/account/enter": `<html><form method=post action="/account/enter"><input name=user_name><input type=password name=password></form><a href="/account/new">Register now.</a></html>`,
		"/account/new":   `<html><form method=post action="/account/register"><input name=user_name><input type=email name=email><input type=password name=password><input type=password name=retype></form></html>`,
	}, login: func(p *place, w http.ResponseWriter, r *http.Request) {
		user, password := r.FormValue("user_name"), r.FormValue("password")
		switch {
		case r.URL.Path == "/account/register" && r.FormValue("retype") == password && strings.Contains(r.FormValue("email"), "@"):
			p.users[user] = password
		case r.URL.Path != "/account/enter" || !p.has(user, password):
			_, _ = io.WriteString(w, "<html>no</html>")
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: user})
		http.Redirect(w, r, "/", http.StatusSeeOther)
	}}
	r := atPageOf(t, p, version("1"))
	if x := r.guesses(); x.Code != serverapps.TriedWorked || !x.Guessed || !x.Owned || len(p.users) != 1 {
		t.Fatalf("%+v %v", x, p.users)
	}
	if e, err := r.opens(); err != nil || len(e.Cookies) != 1 {
		t.Fatalf("%+v %v", e, err)
	}
}

const drawn = `<!doctype html><html><head><base href="/"><script src="main.js"></script><script src="https://cdn.example/x.js"></script></head></html>`

func TestALoginThatAScriptDrawsIsFoundByItsAddress(t *testing.T) {
	t.Parallel()
	p := &place{users: map[string]string{"admin": "first words of all"}, pages: map[string]string{
		"/": "to /login", "/login": drawn, "/main.js": `x={path:"/login"},y={path:"/signup"}`,
	}, login: func(p *place, w http.ResponseWriter, r *http.Request) {
		in := said(r)
		if r.URL.Path != "/login" || !p.has(in["user"], in["password"]) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"message":"Invalid username or password"}`)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "1"})
		_, _ = io.WriteString(w, `{"message":"Logged in"}`)
	}}
	r := atPageOf(t, p, version("1"))
	did[serverapps.ServerAppSignIn](t)(r.m.ChangeSignIn(t.Context(), app, "a", serverapps.ServerAppSignInChange{Login: "admin", Password: "first words of all"}))
	if x := r.guesses(); x.Code != serverapps.TriedWorked || !x.Guessed {
		t.Fatalf("%+v %v", x, p.seen)
	}
	if e, err := r.opens(); err != nil || len(e.Cookies) != 1 {
		t.Fatalf("%+v %v", e, err)
	}
}

func accounts(p *place, w http.ResponseWriter, r *http.Request) {
	in := said(r)
	_, whole := in["apiKey"]
	switch {
	case r.URL.Path == "/api/account/register" && in["username"] != "" && len(p.users) == 0:
		p.users[in["username"]] = in["password"]
	case r.URL.Path != "/api/account/login":
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	case in["username"] == "" || p.has(in["username"], in["password"]) && !whole:
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"title":"One or more validation errors occurred.","errors":{"ApiKey":["The field is required."]}}`)
		return
	case !p.has(in["username"], in["password"]):
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if p.cookie {
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "1"})
	}
	_, _ = fmt.Fprintf(w, `{"username":%q,"token":"t-1","refreshToken":"r-1"}`, in["username"])
}

func TestAnAccountAndATokenAreFoundInAScript(t *testing.T) {
	t.Parallel()
	const calls = `class a{static{this.userKey="my-user"}static{this.lastKey="my-last"}login(e){return this.http.post(this.baseUrl+"account/login",e)}register(e){return this.http.post(this.baseUrl+"account/register",e)}`
	for name, c := range map[string]struct {
		script string
		cookie bool
		store  string
		code   serverapps.RecipeCode
	}{
		"whole":     {calls + `set(e){localStorage.setItem(a.userKey,JSON.stringify(this.of(e))),localStorage.setItem(a.lastKey,e.username)}`, false, `{"username":"owner","token":"t-1","refreshToken":"r-1"}`, serverapps.TriedWorked},
		"short":     {calls + `set(e){localStorage.setItem(a.userKey,JSON.stringify(e))}go(){let n="auth-url";localStorage.setItem(n,e)}`, false, `{"username":"owner","token":"t-1","refreshToken":"r-1"}`, serverapps.TriedWorked},
		"token":     {calls + `set(e){localStorage.setItem("my-user",e.token)}`, false, "t-1", serverapps.TriedWorked},
		"cookie":    {calls, true, "", serverapps.TriedWorked},
		"no-hint":   {calls, false, "", serverapps.TriedUnknown},
		"two-hints": {calls + `localStorage.setItem("token",e.a);localStorage.setItem("user",e.b)`, false, "", serverapps.TriedUnknown},
		"nothing":   {`draw()`, false, "", serverapps.TriedUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := &place{users: map[string]string{}, cookie: c.cookie, login: accounts, pages: map[string]string{"*": drawn, "/main.js": `import{a}from"./part.js";import"./gone.js";`, "/part.js": `export{b}from"./main.js";` + c.script}}
			r := atPageOf(t, p, version("1"))
			x := r.guesses()
			if x.Code != c.code || !x.Guessed {
				t.Fatalf("%+v %v", x, p.seen)
			}
			if c.code != serverapps.TriedWorked {
				return
			}
			if e, err := r.opens(); err != nil || e.Store["my-user"] != c.store || (len(e.Cookies) == 1) != c.cookie {
				t.Fatalf("%+v %v", e, err)
			}
		})
	}
}
