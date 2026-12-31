package door_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const right = "right"

// ownLock is an app with a sign-in of its own that everybody reaches.
func ownLock(t *testing.T) *house {
	t.Helper()
	h := build(t)
	h.addApp("feeds", &spec.Web{Service: "Web_1", Port: 80, Path: "/", SignIn: spec.SignInApp, Outside: true})
	h.app = func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_, basic, _ := r.BasicAuth()
		switch {
		case r.URL.Path == "/web" && basic != right:
			http.Redirect(w, r, "/login", http.StatusSeeOther)
		case r.URL.Path == "/api/login" && string(b) != right, r.Header.Get("Authorization") != "" && basic != right:
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/login" && string(b) != right:
			http.Redirect(w, r, "/login?failed=1", http.StatusSeeOther)
		case r.URL.Path == "/form/login" && r.Method == http.MethodPost && string(b) != right:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		case r.URL.Path == "/expired":
			w.WriteHeader(http.StatusUnauthorized)
		}
	}
	return h
}

const feeds = "feeds.apps.example"

func (h *house) post(path, body string, heads ...string) answer {
	h.t.Helper()
	r, err := http.NewRequestWithContext(h.t.Context(), http.MethodPost, "http://"+h.at+path, strings.NewReader(body))
	h.must(err)
	r.Host = feeds
	for _, v := range heads {
		name, value, _ := strings.Cut(v, ": ")
		r.Header.Set(name, value)
	}
	res, err := plain.Do(r)
	h.must(err)
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	h.must(err)
	return answer{res, string(b)}
}

// opened is the cookie of a browser that opened the app from the panel.
func (h *house) opened(v door.Visitor) string {
	h.t.Helper()
	a := h.sends(feeds, h.opens(v, "feeds").Ticket, "Origin: "+h.panel)
	c := a.cookie(theDoor)
	if c.Value == "" {
		h.t.Fatal(a.StatusCode, a.body)
	}
	return "Cookie: " + theDoor + "=" + c.Value
}

func basic(password string) string {
	return "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("ann:"+password))
}

func TestWrongSignInsOfAnAppStopTheVisitor(t *testing.T) {
	t.Parallel()
	for name, wrong := range map[string]func(h *house, i int) answer{
		"answered with 401":           func(h *house, i int) answer { return h.post("/api/login", strconv.Itoa(i)) },
		"sent back to sign in":        func(h *house, i int) answer { return h.post("/login", strconv.Itoa(i)) },
		"with the form again":         func(h *house, i int) answer { return h.post("/form/login", strconv.Itoa(i)) },
		"with Basic":                  func(h *house, i int) answer { return h.ask(http.MethodGet, feeds, "/", basic(strconv.Itoa(i))) },
		"with Basic, sent to sign in": func(h *house, i int) answer { return h.ask(http.MethodGet, feeds, "/web", basic(strconv.Itoa(i))) },
		"with a password in the address": func(h *house, i int) answer {
			return h.ask(http.MethodGet, feeds, "/expired?user%5Bpassword%5D="+strconv.Itoa(i))
		},
		"for a page of another address": func(h *house, i int) answer {
			return h.ask(http.MethodGet, feeds, "/expired?password="+strconv.Itoa(i), "Sec-Fetch-Site: cross-site")
		},
		"with a forged address": func(h *house, i int) answer {
			return h.post("/api/login", strconv.Itoa(i), fmt.Sprintf("X-Forwarded-For: 10.0.0.%d, 198.51.100.7", i), fmt.Sprintf("X-Real-Ip: 10.0.0.%d", i), "Forwarded: for=10.0.0."+strconv.Itoa(i))
		},
		"beside a token": func(h *house, i int) answer {
			return h.post("/api/login", strconv.Itoa(i), "Authorization: Bearer x")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := ownLock(t)
			for i := range door.MaxWrong {
				if a := wrong(h, i); a.StatusCode == http.StatusTooManyRequests {
					t.Fatal("stopped after", i)
				}
			}
			before := h.reached()
			a := wrong(h, 99)
			if a.StatusCode != http.StatusTooManyRequests || a.Header.Get("Retry-After") == "" || h.reached() != before {
				t.Fatal(a.StatusCode, a.Header, h.reached()-before)
			}
			h.later.Store(int64(11 * time.Minute))
			if a := wrong(h, 100); a.StatusCode == http.StatusTooManyRequests {
				t.Error("stopped for ever")
			}
		})
	}
}

func TestAStoppedVisitorStopsNobodyElse(t *testing.T) {
	t.Parallel()
	h := ownLock(t)
	owner := h.opened(door.Visitor{Session: h.owner})
	anna := h.anna()
	h.must(h.store.Q.PersonAppPut(t.Context(), personApp("anna", "feeds")))
	hers := h.opened(anna)
	for i := range door.MaxWrong {
		h.post("/api/login", strconv.Itoa(i))
	}
	if a := h.post("/api/login", right, "Accept: text/html"); a.StatusCode != http.StatusTooManyRequests || !strings.Contains(a.body, "10 minutes") {
		t.Fatal(a.StatusCode, a.body)
	}
	for what, a := range map[string]answer{
		"somebody who is signed in to the app":  h.ask(http.MethodGet, feeds, "/", "Cookie: session=x"),
		"a phone whose token ran out":           h.ask(http.MethodGet, feeds, "/expired"),
		"the form":                              h.ask(http.MethodGet, feeds, "/login", page),
		"another visitor":                       h.post("/api/login", right, "X-Forwarded-For: 198.51.100.9"),
		"the owner, in through the panel":       h.post("/api/login", right, owner, "Origin: https://"+feeds),
		"a person of the house, for themselves": h.post("/api/login", right, hers, "Origin: https://"+feeds),
	} {
		if a.StatusCode == http.StatusTooManyRequests {
			t.Error(what, "is stopped")
		}
	}
	for i := range door.MaxWrong {
		h.post("/api/login", fmt.Sprint("w", i), hers)
	}
	if a := h.post("/api/login", "w", hers); a.StatusCode != http.StatusTooManyRequests {
		t.Error("a member guesses on", a.StatusCode)
	}
	if a := h.ask(http.MethodPost, notes, "/api/login"); a.StatusCode == http.StatusTooManyRequests {
		t.Error("another app is closed too")
	}
}

func TestAPageOfAnotherAddressSpendsNoTriesOfItsReader(t *testing.T) {
	t.Parallel()
	h := ownLock(t)
	for i := range 2 * door.MaxTries {
		h.ask(http.MethodGet, feeds, "/expired?password="+strconv.Itoa(i), "Sec-Fetch-Site: "+[]string{"cross-site", "same-site"}[i%2], "Sec-Fetch-Mode: no-cors")
	}
	if a := h.post("/api/login", right); a.StatusCode != http.StatusOK {
		t.Error(a.StatusCode)
	}
}

func TestTheSameWrongSignInCountsOnce(t *testing.T) {
	t.Parallel()
	h := ownLock(t)
	for i := range 3 * door.MaxTries {
		ray := fmt.Sprintf("Cf-Ray: %d", i)
		if a := h.post("/api/login", "old password", ray); a.StatusCode != http.StatusUnauthorized {
			t.Fatal(i, a.StatusCode)
		}
		if a := h.ask(http.MethodGet, feeds, "/dav", basic("old")); a.StatusCode != http.StatusUnauthorized {
			t.Fatal(i, a.StatusCode)
		}
	}
	for i := range 3 * door.MaxTries {
		if a := h.ask(http.MethodGet, feeds, "/expired", "Authorization: Bearer t"+strconv.Itoa(i)); a.StatusCode != http.StatusUnauthorized {
			t.Fatal("a token that ran out counts", a.StatusCode)
		}
	}
	for range 3 * door.MaxTries {
		if a := h.ask(http.MethodGet, feeds, "/dav", basic(right)); a.StatusCode != http.StatusOK {
			t.Fatal("a right password counts", a.StatusCode)
		}
	}
}

func TestSignInsWithoutAKnownEndHaveAWiderLimit(t *testing.T) {
	t.Parallel()
	h := ownLock(t)
	h.app = func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"ok":false}`) }
	for i := range door.MaxTries {
		if a := h.post("/api/login", strconv.Itoa(i)); a.StatusCode != http.StatusOK {
			t.Fatal(i, a.StatusCode)
		}
	}
	if a := h.post("/api/login", "x"); a.StatusCode != http.StatusTooManyRequests {
		t.Error(a.StatusCode)
	}
}

func TestManySignInsAtOnceDoNotPassTheLimit(t *testing.T) {
	t.Parallel()
	h := ownLock(t)
	go1, inside := make(chan struct{}), make(chan struct{}, 200)
	h.app = func(w http.ResponseWriter, _ *http.Request) {
		inside <- struct{}{}
		<-go1
		w.WriteHeader(http.StatusUnauthorized)
	}
	var all sync.WaitGroup
	stopped := make(chan struct{}, 200)
	for i := range 3 * door.MaxWrong {
		all.Go(func() {
			if h.post("/api/login", strconv.Itoa(i)).StatusCode == http.StatusTooManyRequests {
				stopped <- struct{}{}
			}
		})
	}
	late := time.After(5 * time.Second)
	for range 2 * door.MaxWrong {
		select {
		case <-stopped:
		case <-late:
			t.Error("too few were stopped")
		}
		if t.Failed() {
			break
		}
	}
	close(go1)
	all.Wait()
	if n := len(inside); n != door.MaxWrong {
		t.Error(n, "reached the app")
	}
}

func TestAProxyNobodyTrustsNamesNobody(t *testing.T) {
	t.Parallel()
	h := ownLock(t)
	h.at = h.serve(func(ctx context.Context, ln netListener, _ http.Handler) error {
		return door.Serve(ctx, ln, api.Forwarded(func(context.Context, netip.Addr) bool { return false }, func(context.Context) string { return "" }, h.door))
	})
	for i := range door.MaxWrong {
		h.post("/api/login", strconv.Itoa(i), fmt.Sprintf("X-Forwarded-For: 198.51.100.%d", i))
	}
	if got := h.last().Header.Get("X-Forwarded-For"); got != "127.0.0.1" {
		t.Error("the app hears", got)
	}
	if a := h.post("/api/login", "x", "X-Forwarded-For: 198.51.100.200"); a.StatusCode != http.StatusTooManyRequests {
		t.Error("a forged address helps", a.StatusCode)
	}
}

func TestALongUploadToASignInPlaceIsNotHeldBack(t *testing.T) {
	t.Parallel()
	h := ownLock(t)
	first, more := make(chan struct{}), make(chan struct{})
	h.app = func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadFull(r.Body, make([]byte, 5))
		close(first)
		n, _ := io.Copy(io.Discard, r.Body)
		_, _ = fmt.Fprint(w, n)
	}
	in, out := io.Pipe()
	go func() {
		_, _ = out.Write([]byte("begun"))
		<-more
		_, _ = io.CopyN(out, zeros{}, 1<<20)
		_ = out.Close()
	}()
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPut, "http://"+h.at+"/login/film", in)
	r.Host = feeds
	go func() { <-first; close(more) }()
	res, err := plain.Do(r)
	h.must(err)
	defer res.Body.Close()
	if b, _ := io.ReadAll(res.Body); string(b) != "1048576" {
		t.Error(res.StatusCode, string(b))
	}
}

func TestPlacesWhereAppsSignIn(t *testing.T) {
	t.Parallel()
	for address, want := range map[string]bool{
		"/login": true, "/api/auth/login": true, "/user/login/": true, "//login": true, "/x/../login": true, "/%6cogin": true, "/login;v=1": true, "/index.php/login": true,
		"/wp-login.php": true, "/identity/connect/token": true, "/Users/AuthenticateByName": true, "/api/session": true, "/auth": true, "/auth/login_flow/0123": true,
		"/i/?c=auth&a=login": true, "/login/challenge/totp": true, "/accounts/ClientLogin": true, "/api/token/": true,
		"/": false, "/api/assets": false, "/login/v2/poll": false, "/api/auth/validateToken": false, "/api/session/7/sync": false, "/files/token.txt/x": false, "/i/?next=/login": false,
	} {
		u, err := url.ParseRequestURI(address)
		if err != nil {
			t.Fatal(err)
		}
		if got := door.SignInPlace(u); got != want {
			t.Errorf("%s: %v", address, got)
		}
	}
}

func FuzzAPlaceOfASignIn(f *testing.F) {
	for _, s := range []string{"/login", "/i/?a=login", "//%2f;", "/..;/x?%zz"} {
		f.Add(s)
	}
	f.Fuzz(func(_ *testing.T, s string) {
		if u, err := url.Parse(s); err == nil {
			door.SignInPlace(u)
		}
	})
}
