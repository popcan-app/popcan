package door

import (
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"io"
	"maps"
	"math"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/attempts"
	"github.com/popcan-app/popcan/internal/auth"
)

const (
	tryWindow = 10 * time.Minute
	// MaxWrong is how many different wrong sign-ins to one app, or wrong keys, one visitor has in ten minutes.
	MaxWrong = 20
	// MaxTries is the same for sign-ins of any end, since some apps do not say that one was wrong.
	MaxTries = 60
	maxKept  = 4096
	// maxTryBody is how long a body is that can be compared with the one before.
	maxTryBody = 16 << 10
)

// tries is what visitors tried in each app, and apart from it what pages of other addresses made their browsers try. It has only
// apps that exist.
type tries struct {
	mu   sync.Mutex
	apps map[string]*appTries
}

type appTries struct{ wrong, all, keys *attempts.List }

func (t *tries) of(app string, foreign bool) *appTries {
	if foreign {
		app += " from elsewhere"
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.apps == nil {
		t.apps = map[string]*appTries{}
	}
	a, ok := t.apps[app]
	if !ok {
		list := func(own int) *attempts.List {
			return attempts.New(attempts.Limits{Window: tryWindow, Own: own, Near: 3 * own, Keep: maxKept})
		}
		a = &appTries{wrong: list(MaxWrong), all: list(MaxTries), keys: list(MaxWrong)}
		t.apps[app] = a
	}
	return a
}

type tryKind int

const (
	noTry tryKind = iota
	formTry
	queryTry
	basicTry
)

// try is one sign-in to an app that is its own lock.
type try struct {
	kind       tryKind
	in         *appTries
	wrong, all *attempts.Attempt
	body       *readBody
	head       string
}

var (
	signInParts = []string{"login", "logon", "signin", "authenticat", "twofactor"}
	signInWords = []string{"auth", "session", "sessions", "token", "challenge", "totp", "otp", "mfa", "2fa"}
	secretParts = []string{"password", "passwd", "pwd"}
)

func plainWord(s string) string {
	return strings.Map(func(c rune) rune {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			return c
		}
		return -1
	}, strings.ToLower(s))
}

func hasPart(s string) bool {
	return slices.ContainsFunc(signInParts, func(p string) bool { return strings.Contains(plainWord(s), p) })
}

// signInPlace says whether an address looks like the place where an app signs people in.
func signInPlace(u *url.URL) bool {
	parts := strings.FieldsFunc(path.Clean("/"+u.Path), func(c rune) bool { return c == '/' })
	if n := len(parts); n > 0 {
		last, _, _ := strings.Cut(parts[n-1], ";")
		if hasPart(last) || slices.Contains(signInWords, plainWord(strings.TrimSuffix(last, path.Ext(last)))) || n > 1 && hasPart(parts[n-2]) {
			return true
		}
	}
	query, _ := url.ParseQuery(u.RawQuery)
	for _, values := range query {
		if slices.ContainsFunc(values, func(v string) bool { return len(v) <= 32 && !strings.Contains(v, "/") && hasPart(v) }) {
			return true
		}
	}
	return false
}

func tryOf(r *http.Request) tryKind {
	safe := r.ContentLength == 0 && (r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions)
	if !safe && signInPlace(r.URL) {
		return formTry
	}
	query, _ := url.ParseQuery(r.URL.RawQuery)
	for name := range query {
		word := plainWord(name)
		if strings.HasSuffix(word, "pass") || slices.ContainsFunc(secretParts, func(p string) bool { return strings.Contains(word, p) }) {
			return queryTry
		}
	}
	for _, v := range r.Header.Values("Authorization") {
		if part := strings.Fields(v); len(part) > 0 && strings.EqualFold(part[0], "Basic") {
			return basicTry
		}
	}
	return noTry
}

// mayTry counts a sign-in to the app before the app sees it, so that many at once do not get past the limit. Only these are
// counted and only these are stopped: whoever is signed in goes on, and so does the rest of a household. The owner is not
// counted in a browser that the panel let in, and a member for themselves, whatever others at the same address do.
func (d *Door) mayTry(w http.ResponseWriter, r *http.Request, g *gate) bool {
	kind := tryOf(r)
	if kind == noTry {
		return true
	}
	who := api.VisitorOf(r)
	if v, err := d.visitor(r, *g); err == nil && d.o.Rights.May(r.Context(), v, g.page.App) == nil {
		if v.Person == "" {
			return true
		}
		who = "person " + v.Person
	}
	t, now, same := &try{kind: kind, in: d.tries.of(g.page.App, ofAnotherPage(r.Header))}, d.o.Now(), ""
	if kind == basicTry {
		same = auth.HashToken(strings.Join(r.Header.Values("Authorization"), "\n"))
	}
	var wait time.Duration
	if t.wrong, wait = t.in.wrong.Add(who, same, now); wait == 0 && kind != basicTry {
		if t.all, wait = t.in.all.Add(who, "", now); wait > 0 {
			t.in.wrong.Forget(t.wrong)
		}
	}
	if wait > 0 {
		tooMany(w, r, wait)
		return false
	}
	if kind != basicTry {
		t.head = headSum(r)
		if r.ContentLength > 0 && r.ContentLength <= maxTryBody {
			t.body = &readBody{ReadCloser: r.Body, want: r.ContentLength, sum: sha256.New()}
			r.Body = t.body
		}
	}
	g.try = t
	return true
}

// ofAnotherPage says that a browser asks for a page of another address. Any page can make it do so.
func ofAnotherPage(h http.Header) bool {
	from := h.Get("Sec-Fetch-Site")
	return from == "cross-site" || from == "same-site"
}

// headSum is the same for the same request made again. All heads the app gets are in it, since it may take a password in any of
// them. Those of a proxy, such as the number Cloudflare gives each request, are not.
func headSum(r *http.Request) string {
	h := sha256.New()
	put := func(s string) { _, _ = io.WriteString(h, strconv.Itoa(len(s))+":"+s) }
	put(r.Method)
	put(r.URL.RequestURI())
	for _, name := range slices.Sorted(maps.Keys(r.Header)) {
		if foreignHead(name) {
			continue
		}
		for _, v := range r.Header[name] {
			put(name)
			put(v)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// readBody sums up a body while it passes. Nothing is held back.
type readBody struct {
	io.ReadCloser

	mu        sync.Mutex
	sum       hash.Hash
	got, want int64
}

func (b *readBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sum.Write(p[:n])
	b.got += int64(n)
	return n, err
}

// whole is empty until the body has passed.
func (b *readBody) whole() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.got != b.want {
		return ""
	}
	return hex.EncodeToString(b.sum.Sum(nil))
}

func (t *try) same(r *http.Request) string {
	switch {
	case t.body != nil:
		if whole := t.body.whole(); whole != "" {
			return t.head + whole
		}
	case r.ContentLength == 0:
		return t.head
	}
	return ""
}

// tried keeps a sign-in that the app refused, and one of an unknown end for the wider limit. The same one made again counts
// once: a phone with an old password or a key that ran out sends it all day.
func (d *Door) tried(g gate, res *http.Response) {
	t := g.try
	if t == nil {
		return
	}
	if t.kind == basicTry {
		if res.StatusCode != http.StatusUnauthorized && res.StatusCode != http.StatusForbidden && !toSignIn(res) {
			t.in.wrong.Forget(t.wrong)
		}
		return
	}
	same := t.same(res.Request)
	t.in.all.Name(t.all, same)
	if !t.refused(res) {
		t.in.wrong.Forget(t.wrong)
		return
	}
	t.in.wrong.Name(t.wrong, same)
}

func (t *try) refused(res *http.Response) bool {
	switch code := res.StatusCode; {
	case code == http.StatusBadRequest, code == http.StatusUnauthorized, code == http.StatusForbidden, code == http.StatusNotFound,
		code == http.StatusUnprocessableEntity, code == http.StatusLocked, code == http.StatusTooManyRequests:
		return true
	case t.kind != formTry:
		return false
	case code == http.StatusOK:
		return strings.HasPrefix(strings.ToLower(res.Header.Get("Content-Type")), "text/html")
	}
	return toSignIn(res)
}

func toSignIn(res *http.Response) bool {
	if res.StatusCode < 300 || res.StatusCode >= 400 {
		return false
	}
	to, err := url.Parse(res.Header.Get("Location"))
	return err == nil && signInPlace(to)
}

// untried takes back a sign-in the app never answered.
func (d *Door) untried(g gate) {
	if t := g.try; t != nil {
		t.in.wrong.Forget(t.wrong)
		if t.all != nil {
			t.in.all.Forget(t.all)
		}
	}
}

func tooMany(w http.ResponseWriter, r *http.Request, wait time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
	w.Header().Set("Cache-Control", "no-store")
	if !strings.Contains(r.Header.Get("Accept"), "text/html") {
		http.Error(w, "too many wrong sign-ins, try again later", http.StatusTooManyRequests)
		return
	}
	minutes := "a minute"
	if n := int(math.Ceil(wait.Minutes())); n > 1 {
		minutes = strconv.Itoa(n) + " minutes"
	}
	say(w, http.StatusTooManyRequests, "Too many tries", "Wait "+minutes+" and sign in again. The owner of this server can open the app from the panel meanwhile.", "Try again")
}
