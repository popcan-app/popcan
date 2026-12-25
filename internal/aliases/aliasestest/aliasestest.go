// Package aliasestest is SimpleLogin and addy.io as their public documentation describes them.
package aliasestest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const (
	SimpleLoginKey = "simplelogin-key-for-the-tests"
	AddyKey        = "addy_io_key|for-the-tests"
)

type Alias struct {
	Address string
	Note    string
	Off     bool
	// Used is the host a SimpleLogin alias was used on.
	Used string
}

// Cloud answers for both services by the host of the request.
type Cloud struct {
	mu      sync.Mutex
	aliases []Alias
	calls   []string
	full    bool
	plain   bool
	status  int
	front   *httptest.Server
}

func New(t *testing.T) *Cloud {
	c := &Cloud{}
	c.front = httptest.NewServer(c)
	t.Cleanup(c.front.Close)
	return c
}

func (c *Cloud) RoundTrip(r *http.Request) (*http.Response, error) {
	to, err := url.Parse(c.front.URL)
	if err != nil {
		return nil, err
	}
	r = r.Clone(r.Context())
	r.Host = r.URL.Scheme + "." + r.URL.Host
	r.URL.Scheme, r.URL.Host = to.Scheme, to.Host
	return http.DefaultTransport.RoundTrip(r)
}

func (c *Cloud) Client() *http.Client {
	return &http.Client{Transport: c, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (c *Cloud) Add(a ...Alias) { c.locked(func() { c.aliases = append(c.aliases, a...) }) }

// Fill says whether the account has reached its limit.
func (c *Cloud) Fill(full bool) { c.locked(func() { c.full = full }) }

// Plain leaves the owner's domain without random endings, as SimpleLogin does unless they are turned on.
func (c *Cloud) Plain() { c.locked(func() { c.plain = true }) }

// Break makes every answer this status; 0 ends it.
func (c *Cloud) Break(status int) { c.locked(func() { c.status = status }) }

func (c *Cloud) TurnOff(address string) {
	c.locked(func() {
		for i := range c.aliases {
			c.aliases[i].Off = c.aliases[i].Off || c.aliases[i].Address == address
		}
	})
}

func (c *Cloud) Aliases() []Alias {
	var out []Alias
	c.locked(func() { out = append(out, c.aliases...) })
	return out
}

// Calls are the requests since the last time.
func (c *Cloud) Calls() []string {
	var out []string
	c.locked(func() { out, c.calls = c.calls, nil })
	return out
}

func (c *Cloud) locked(f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f()
}

func say(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (c *Cloud) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, r.Method+" "+r.URL.Path)
	if c.status != 0 {
		w.Header().Set("Location", "https://elsewhere.example/")
		say(w, c.status, map[string]string{"error": "words with " + r.Header.Get("Authentication") + r.Header.Get("Authorization")})
		return
	}
	switch r.Host {
	case "https.app.simplelogin.io":
		c.simpleLogin(w, r)
	case "https.app.addy.io":
		c.addy(w, r)
	default:
		say(w, http.StatusTeapot, nil)
	}
}

func (c *Cloud) simpleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authentication") != SimpleLoginKey {
		say(w, http.StatusUnauthorized, map[string]string{"error": "Wrong api key"})
		return
	}
	host := r.URL.Query().Get("hostname")
	add := func(address, note string) {
		if c.full {
			say(w, http.StatusBadRequest, map[string]string{"error": "You have reached the limitation of a free account"})
			return
		}
		if slices.ContainsFunc(c.aliases, func(a Alias) bool { return a.Address == address }) {
			say(w, http.StatusConflict, map[string]string{"error": "alias " + address + " already exists"})
			return
		}
		c.aliases = append(c.aliases, Alias{Address: address, Note: note, Used: host})
		say(w, http.StatusCreated, map[string]any{"id": len(c.aliases), "email": address, "note": note, "name": nil, "enabled": true})
	}
	n := strconv.Itoa(len(c.aliases))
	switch r.Method + " " + r.URL.Path {
	case "GET /api/v2/setting/domains":
		say(w, http.StatusOK, []map[string]any{{"domain": "sl.example", "is_custom": false}, {"domain": "own.example", "is_custom": true}, {"domain": "bad domain", "is_custom": true}})
	case "POST /api/v2/aliases":
		var in struct {
			Query string `json:"query"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		fits := []map[string]any{}
		for i, a := range c.aliases {
			if !a.Off && (strings.Contains(a.Address, in.Query) || strings.Contains(a.Note, in.Query)) {
				fits = append(fits, map[string]any{"id": i, "email": a.Address, "name": nil, "note": a.Note, "enabled": true})
			}
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page_id"))
		from := min(page*20, len(fits))
		say(w, http.StatusOK, map[string]any{"aliases": fits[from:min(from+20, len(fits))]})
	case "GET /api/v5/alias/options":
		suffixes := []map[string]any{
			{"suffix": ".cat@sl.example", "signed_suffix": ".cat@sl.example.signed", "is_custom": false, "is_premium": false},
			{"suffix": "@own.example", "signed_suffix": "@own.example.signed", "is_custom": true, "is_premium": false},
			{"suffix": ".dog@own.example", "signed_suffix": ".dog@own.example.signed", "is_custom": true, "is_premium": false},
		}
		if c.plain {
			suffixes = suffixes[:2]
		}
		out := map[string]any{"can_create": !c.full, "prefix_suggestion": "x", "suffixes": suffixes}
		for _, a := range c.aliases {
			if a.Used != "" && a.Used == host {
				out["recommendation"] = map[string]string{"alias": a.Address, "hostname": host}
			}
		}
		say(w, http.StatusOK, out)
	case "GET /api/v2/mailboxes":
		say(w, http.StatusOK, map[string]any{"mailboxes": []map[string]any{
			{"id": 1, "email": "other@example.com", "default": false, "verified": true}, {"id": 2, "email": "me@example.com", "default": true, "verified": true},
		}})
	case "POST /api/alias/random/new":
		var in struct {
			Note string `json:"note"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		add("random.word"+n+"@sl.example", in.Note)
	case "POST /api/v3/alias/custom/new":
		var in struct {
			Prefix    string  `json:"alias_prefix"`
			Signed    string  `json:"signed_suffix"`
			Mailboxes []int64 `json:"mailbox_ids"`
			Note      string  `json:"note"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		suffix, ok := strings.CutSuffix(in.Signed, ".signed")
		if !ok || len(in.Mailboxes) != 1 || in.Mailboxes[0] != 2 {
			say(w, http.StatusBadRequest, map[string]string{"error": "At least one mailbox must be selected"})
			return
		}
		add(in.Prefix+suffix, in.Note)
	default:
		say(w, http.StatusNotFound, map[string]string{"error": "No such endpoint"})
	}
}

func (c *Cloud) addy(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+AddyKey || r.Header.Get("X-Requested-With") != "XMLHttpRequest" {
		say(w, http.StatusUnauthorized, map[string]string{"message": "Unauthenticated."})
		return
	}
	show := func(a Alias) map[string]any {
		return map[string]any{"id": a.Address, "email": a.Address, "active": !a.Off, "description": a.Note, "deleted_at": nil}
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /api/v1/domain-options":
		say(w, http.StatusOK, map[string]any{
			"data": []string{"addy.example", "me.addy.example", "own.example"}, "sharedDomains": []string{"addy.example"},
			"defaultAliasDomain": "addy.example", "defaultAliasFormat": "random_words",
		})
	case "GET /api/v1/aliases":
		search := r.URL.Query().Get("filter[search]")
		list := []map[string]any{}
		for _, a := range c.aliases {
			if !a.Off && (strings.Contains(a.Address, search) || strings.Contains(a.Note, search)) {
				list = append(list, show(a))
			}
		}
		say(w, http.StatusOK, map[string]any{"data": list, "links": map[string]any{"next": nil}, "meta": map[string]any{"total": len(list)}})
	case "POST /api/v1/aliases":
		var in struct {
			Domain      string `json:"domain"`
			Format      string `json:"format"`
			Description string `json:"description"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		switch {
		case c.full:
			say(w, http.StatusTooManyRequests, map[string]string{"message": "You have reached your hourly limit for creating new aliases."})
		case in.Domain == "" || in.Format != "random_words":
			say(w, http.StatusUnprocessableEntity, map[string]string{"message": "The given data was invalid."})
		default:
			a := Alias{Address: "circus.waltz" + strconv.Itoa(len(c.aliases)) + "@" + in.Domain, Note: in.Description}
			c.aliases = append(c.aliases, a)
			say(w, http.StatusCreated, map[string]any{"data": show(a)})
		}
	default:
		say(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
	}
}
