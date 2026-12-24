package mcpclient_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/mcpclient"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/store"
)

const (
	owner = "pcs_the-owners-session"
	panel = "https://panel.example"
)

// world is an MCP server, its authorization server and a stranger's host, each under a name of its own.
type world struct {
	t     *testing.T
	svc   *mcpclient.Service
	keys  *memory.Store
	addrs map[string]netip.Addr

	mu        sync.Mutex
	now       time.Time
	hits      []string
	auths     map[string][]string
	forms     []url.Values
	basics    []string
	meta      map[string]any
	resource  map[string]any
	challenge string
	regStatus int
	regBody   string
	regs      []map[string]any
	codes     map[string]url.Values
	access    map[string]bool
	refresh   map[string]bool
	n         int
	tokenHook func(w http.ResponseWriter, form url.Values) bool
	mcpHook   func(w http.ResponseWriter, r *http.Request) bool
	noRefresh bool
	noRotate  bool
	notices   []string
}

func (w *world) set(f func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f()
}

func certs(t *testing.T, names ...string) *tls.Config {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: names, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return &tls.Config{RootCAs: pool, Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
}

func newWorld(t *testing.T, more ...string) *world {
	t.Helper()
	w := &world{
		t: t, keys: memory.New(), now: time.Unix(1_800_000_000, 0), auths: map[string][]string{}, codes: map[string]url.Values{},
		access: map[string]bool{}, refresh: map[string]bool{}, regStatus: http.StatusCreated,
		addrs: map[string]netip.Addr{
			"mcp.example": netip.MustParseAddr("1.1.1.1"), "auth.example": netip.MustParseAddr("1.0.0.1"), "evil.example": netip.MustParseAddr("8.8.8.8"),
			"panel.example": netip.MustParseAddr("9.9.9.9"), "home.example": netip.MustParseAddr("192.168.1.7"), "nas.example": netip.MustParseAddr("192.168.1.8"),
			"rebound.example": netip.MustParseAddr("169.254.169.254"),
		},
		resource:  map[string]any{"resource": "https://mcp.example/mcp", "authorization_servers": []string{"https://auth.example"}, "scopes_supported": []string{"notes.read"}},
		challenge: `Bearer resource_metadata="https://mcp.example/.well-known/oauth-protected-resource/mcp"`,
	}
	w.meta = w.issuer("https://auth.example")
	for _, h := range more {
		w.addrs[h] = netip.MustParseAddr("1.0.0.1")
	}
	conf := certs(t, slices.Collect(maps.Keys(w.addrs))...)
	srv := httptest.NewUnstartedServer(w)
	srv.TLS = conf.Clone()
	srv.StartTLS()
	t.Cleanup(srv.Close)
	plain := httptest.NewServer(w)
	t.Cleanup(plain.Close)
	listen := map[string]string{"nas.example": plain.Listener.Addr().String()}
	for h := range w.addrs {
		if h != "nas.example" {
			listen[h] = srv.Listener.Addr().String()
		}
	}
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	w.svc = mcpclient.New(st.Q, w.keys, "test", func() time.Time {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.now
	})
	w.svc.Route(&tls.Config{RootCAs: conf.RootCAs}, w.addrs, listen)
	w.svc.SetNotify(func(_ context.Context, server string, more bool) {
		w.set(func() { w.notices = append(w.notices, server+" "+strconv.FormatBool(more)) })
	})
	return w
}

func (w *world) issuer(at string) map[string]any {
	return map[string]any{
		"issuer": at, "authorization_endpoint": at + "/authorize?tenant=1", "token_endpoint": at + "/token", "registration_endpoint": at + "/register",
		"revocation_endpoint": at + "/revoke", "code_challenge_methods_supported": []string{"S256"}, "scopes_supported": []string{"offline_access", "notes.read"},
		"authorization_response_iss_parameter_supported": true, "token_endpoint_auth_methods_supported": []string{"none", "client_secret_basic"},
	}
}

func (w *world) mint() map[string]any {
	w.n++
	a, r := "access-token-"+strconv.Itoa(w.n), "refresh-token-"+strconv.Itoa(w.n)
	w.access = map[string]bool{a: true}
	out := map[string]any{"access_token": a, "token_type": "Bearer", "expires_in": 3600}
	if !w.noRefresh && !w.noRotate {
		w.refresh = map[string]bool{r: true}
		out["refresh_token"] = r
	}
	return out
}

func reply(rw http.ResponseWriter, code int, v any) {
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(code)
	_ = json.NewEncoder(rw).Encode(v)
}

func (w *world) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	host, _, _ := strings.Cut(r.Host, ":")
	w.mu.Lock()
	w.hits = append(w.hits, r.Method+" "+host+r.URL.Path)
	if a := r.Header.Get("Authorization"); a != "" {
		w.auths[host] = append(w.auths[host], a)
	}
	w.mu.Unlock()
	switch {
	case strings.HasPrefix(r.URL.Path, "/.well-known/oauth-protected-resource"):
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.resource == nil {
			http.NotFound(rw, r)
			return
		}
		reply(rw, http.StatusOK, w.resource)
	case r.URL.Path == "/.well-known/oauth-authorization-server":
		w.mu.Lock()
		defer w.mu.Unlock()
		reply(rw, http.StatusOK, w.meta)
	case r.URL.Path == "/register":
		w.mu.Lock()
		defer w.mu.Unlock()
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		w.regs = append(w.regs, in)
		if w.regBody != "" {
			rw.WriteHeader(w.regStatus)
			_, _ = rw.Write([]byte(w.regBody))
			return
		}
		reply(rw, w.regStatus, map[string]any{"client_id": "client-" + strconv.Itoa(len(w.regs)), "token_endpoint_auth_method": "none"})
	case r.URL.Path == "/token" || r.URL.Path == "/revoke":
		w.token(rw, r)
	default:
		w.mcp(rw, r)
	}
}

func (w *world) token(rw http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	w.mu.Lock()
	form := r.PostForm
	form.Set("path", r.URL.Path)
	w.forms = append(w.forms, form)
	if id, secret, ok := r.BasicAuth(); ok {
		w.basics = append(w.basics, id+":"+secret)
	}
	hook := w.tokenHook
	w.mu.Unlock()
	if hook != nil && hook(rw, form) {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if r.URL.Path == "/revoke" {
		rw.WriteHeader(http.StatusOK)
		return
	}
	switch form.Get("grant_type") {
	case "authorization_code":
		asked, ok := w.codes[form.Get("code")]
		delete(w.codes, form.Get("code"))
		sum := sha256.Sum256([]byte(form.Get("code_verifier")))
		if !ok || asked.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(sum[:]) || asked.Get("redirect_uri") != form.Get("redirect_uri") || asked.Get("resource") != form.Get("resource") {
			reply(rw, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "secret words"})
			return
		}
	case "refresh_token":
		if !w.refresh[form.Get("refresh_token")] {
			reply(rw, http.StatusBadRequest, map[string]any{"error": "invalid_grant"})
			return
		}
	}
	reply(rw, http.StatusOK, w.mint())
}

func (w *world) mcp(rw http.ResponseWriter, r *http.Request) {
	w.mu.Lock()
	hook, ok, challenge := w.mcpHook, w.access[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")], w.challenge
	w.mu.Unlock()
	if hook != nil && hook(rw, r) {
		return
	}
	if !ok {
		if challenge != "" {
			rw.Header().Set("WWW-Authenticate", challenge)
		}
		http.Error(rw, "no", http.StatusUnauthorized)
		return
	}
	s := sdk.NewServer(&sdk.Implementation{Name: "fake", Version: "1"}, nil)
	s.AddTool(&sdk.Tool{Name: "find", Description: "Finds", InputSchema: map[string]any{"type": "object"}}, func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "found with " + r.Header.Get("Authorization")}}}, nil
	})
	sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return s }, &sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true, DisableLocalhostProtection: true}).ServeHTTP(rw, r)
}

func (w *world) add(in mcpclient.NewServer) mcpclient.ExternalServer {
	w.t.Helper()
	in.Name, in.Auth, in.Reach = "notes", mcpclient.AuthOAuth, mcpclient.ReachBoth
	if in.URL == "" {
		in.URL = "https://mcp.example/mcp"
	}
	s, err := w.svc.Add(w.t.Context(), in)
	if err != nil {
		w.t.Fatal(err)
	}
	return s
}

// start agrees to whatever provider the server names.
func (w *world) start(id, origin string) (mcpclient.SignInStart, error) {
	got, err := w.svc.BeginSignIn(w.t.Context(), id, owner, origin, "")
	if err != nil || got.URL != "" {
		return got, err
	}
	return w.svc.BeginSignIn(w.t.Context(), id, owner, origin, got.Provider)
}

func (w *world) begin(id, origin string) url.Values {
	w.t.Helper()
	to, err := w.start(id, origin)
	if err != nil {
		w.t.Fatal(err)
	}
	u, err := url.Parse(to.URL)
	if err != nil {
		w.t.Fatal(err)
	}
	return u.Query()
}

func (w *world) grant(q url.Values) mcpclient.SignInAnswer {
	w.mu.Lock()
	defer w.mu.Unlock()
	code := "code-" + strconv.Itoa(len(w.forms)) + q.Get("state")[:6]
	w.codes[code] = q
	return mcpclient.SignInAnswer{State: q.Get("state"), Code: code, Issuer: w.meta["issuer"].(string)}
}

func (w *world) signedIn() mcpclient.ExternalServer {
	w.t.Helper()
	s := w.add(mcpclient.NewServer{})
	s, err := w.svc.FinishSignIn(w.t.Context(), owner, w.grant(w.begin(s.ID, panel)))
	if err != nil || s.SignIn.State != mcpclient.SignInOK {
		w.t.Fatalf("sign-in = %+v, %v", s, err)
	}
	return s
}

func (w *world) grants(kind string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := 0
	for _, f := range w.forms {
		if f.Get("grant_type") == kind || f.Get("path") == kind {
			n++
		}
	}
	return n
}

func (w *world) later(d time.Duration) { w.set(func() { w.now = w.now.Add(d) }) }

func (w *world) call() (string, error) {
	return w.svc.Call(w.t.Context(), "notes", "find", json.RawMessage(`{}`))
}

func code(err error) string {
	if e, ok := errors.AsType[*mcpclient.SignInError](err); ok {
		return e.Code
	}
	return ""
}

func TestSignInFromChallengeToCall(t *testing.T) {
	w := newWorld(t)
	s := w.add(mcpclient.NewServer{})
	if s.SignIn == nil || s.SignIn.State != mcpclient.SignInNew || s.Error != "sign-in" || len(w.hits) != 0 {
		t.Fatalf("added = %+v, hits %v", s, w.hits)
	}
	q := w.begin(s.ID, panel)
	for k, want := range map[string]string{
		"response_type": "code", "code_challenge_method": "S256", "resource": "https://mcp.example/mcp", "redirect_uri": panel + "/oauth/mcp",
		"tenant": "1", "client_id": "client-1", "scope": "offline_access notes.read",
	} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, q.Get(k), want)
		}
	}
	if len(q.Get("state")) < 40 || w.regs[0]["application_type"] != "web" {
		t.Errorf("state %q, registration %v", q.Get("state"), w.regs[0])
	}
	if s, _ = w.svc.Get(t.Context(), s.ID); !s.SignIn.Waiting {
		t.Error("the panel is not told that the owner is away")
	}
	s, err := w.svc.FinishSignIn(t.Context(), owner, w.grant(q))
	if err != nil {
		t.Fatal(err)
	}
	if s.Error != "" || s.SignIn.Provider != "auth.example" || s.SignIn.Waiting || len(s.Tools) != 1 || s.Tools[0].State != mcpclient.StateOK {
		t.Fatalf("signed in = %+v", s)
	}
	if f := w.forms[0]; f.Get("resource") != "https://mcp.example/mcp" || f.Get("client_id") != "client-1" || f.Get("client_secret") != "" {
		t.Fatalf("token request = %v", f)
	}
	text, err := w.call()
	if err != nil || strings.Contains(text, "access-token") || !strings.Contains(text, "[hidden]") {
		t.Fatalf("call = %q, %v", text, err)
	}
	b, _ := json.Marshal(s)
	if strings.Contains(string(b), "-token-") {
		t.Fatalf("a token in the answer: %s", b)
	}
	for host, seen := range w.auths {
		if host != "mcp.example" {
			t.Errorf("%s got %v", host, seen)
		}
	}
}

func TestOnlyTheSessionThatStartedFinishes(t *testing.T) {
	w := newWorld(t)
	s := w.add(mcpclient.NewServer{})
	a := w.grant(w.begin(s.ID, panel))
	for _, session := range []string{"", "pcs_another"} {
		if _, err := w.svc.FinishSignIn(t.Context(), session, a); code(err) != mcpclient.ProblemState {
			t.Fatalf("session %q: %v", session, err)
		}
	}
	bad := a
	bad.State = "guess"
	if _, err := w.svc.FinishSignIn(t.Context(), owner, bad); code(err) != mcpclient.ProblemState {
		t.Fatal(err)
	}
	if w.grants("authorization_code") != 0 {
		t.Fatal("a stranger's answer reached the token endpoint")
	}
	if _, err := w.svc.FinishSignIn(t.Context(), owner, a); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.FinishSignIn(t.Context(), owner, a); code(err) != mcpclient.ProblemState {
		t.Fatalf("a replay: %v", err)
	}
	old := w.grant(w.begin(s.ID, panel))
	w.begin(s.ID, panel)
	if _, err := w.svc.FinishSignIn(t.Context(), owner, old); code(err) != mcpclient.ProblemState {
		t.Fatalf("a replaced sign-in: %v", err)
	}
	late := w.grant(w.begin(s.ID, panel))
	w.later(11 * time.Minute)
	if _, err := w.svc.FinishSignIn(t.Context(), owner, late); code(err) != mcpclient.ProblemState {
		t.Fatalf("a late answer: %v", err)
	}
	if _, err := w.svc.BeginSignIn(t.Context(), s.ID, "", panel, ""); !errors.Is(err, mcpclient.ErrInvalid) {
		t.Fatalf("started without a session: %v", err)
	}
}

func TestMixUpIsRefusedBeforeTheCodeLeaves(t *testing.T) {
	w := newWorld(t)
	s := w.add(mcpclient.NewServer{})
	for _, iss := range []string{"https://evil.example", "", "https://auth.example/", "https://AUTH.example"} {
		a := w.grant(w.begin(s.ID, panel))
		a.Issuer = iss
		if _, err := w.svc.FinishSignIn(t.Context(), owner, a); code(err) != mcpclient.ProblemMixUp {
			t.Errorf("iss %q: %v", iss, err)
		}
		a = w.grant(w.begin(s.ID, panel))
		a.Issuer, a.Code, a.Error = iss, "", "access_denied"
		if _, err := w.svc.FinishSignIn(t.Context(), owner, a); code(err) != mcpclient.ProblemMixUp {
			t.Errorf("an error with iss %q: %v", iss, err)
		}
	}
	w.set(func() { delete(w.meta, "authorization_response_iss_parameter_supported") })
	a := w.grant(w.begin(s.ID, panel))
	a.Issuer = "https://evil.example"
	if _, err := w.svc.FinishSignIn(t.Context(), owner, a); code(err) != mcpclient.ProblemMixUp {
		t.Errorf("an unannounced iss: %v", err)
	}
	if n := w.grants("authorization_code"); n != 0 {
		t.Fatalf("%d codes left", n)
	}
	a = w.grant(w.begin(s.ID, panel))
	a.Issuer = ""
	if _, err := w.svc.FinishSignIn(t.Context(), owner, a); err != nil {
		t.Fatalf("no iss from a server that announces none: %v", err)
	}
}

func TestProviderErrorsBecomeCodes(t *testing.T) {
	w := newWorld(t)
	s := w.add(mcpclient.NewServer{})
	for in, want := range map[string]string{"access_denied": mcpclient.ProblemDenied, "server_error": mcpclient.ProblemRefused, "<script>": mcpclient.ProblemRefused, "unauthorized_client": mcpclient.ProblemClient} {
		a := w.grant(w.begin(s.ID, panel))
		a.Error = in
		if _, err := w.svc.FinishSignIn(t.Context(), owner, a); code(err) != want || strings.Contains(err.Error(), in) {
			t.Errorf("%s: %v", in, err)
		}
	}
	a := w.grant(w.begin(s.ID, panel))
	a.Code = "forged"
	if _, err := w.svc.FinishSignIn(t.Context(), owner, a); code(err) != mcpclient.ProblemRefused || strings.Contains(err.Error(), "secret words") {
		t.Errorf("a forged code: %v", err)
	}
	if w.keys.Len() != 0 {
		t.Error("something was stored")
	}
}

func TestDiscoveryRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(w *world)
		code   string
		err    error
	}{
		"no metadata":                  {func(w *world) { w.resource = nil }, mcpclient.ProblemMetadata, nil},
		"another resource":             {func(w *world) { w.resource["resource"] = "https://bank.example/mcp" }, mcpclient.ProblemMetadata, nil},
		"no authorization server":      {func(w *world) { delete(w.resource, "authorization_servers") }, mcpclient.ProblemMetadata, nil},
		"issuer of somebody else":      {func(w *world) { w.meta["issuer"] = "https://honest.example" }, mcpclient.ProblemIssuer, nil},
		"no PKCE":                      {func(w *world) { delete(w.meta, "code_challenge_methods_supported") }, mcpclient.ProblemPKCE, nil},
		"metadata on the home network": {func(w *world) { w.challenge = `Bearer resource_metadata="https://home.example/x"` }, "", mcpclient.ErrAddress},
		"metadata of the cloud":        {func(w *world) { w.challenge = `Bearer resource_metadata="https://169.254.169.254/latest"` }, "", mcpclient.ErrAddress},
		"metadata by a rebound name":   {func(w *world) { w.challenge = `Bearer resource_metadata="https://rebound.example/x"` }, "", mcpclient.ErrAddress},
		"metadata over http":           {func(w *world) { w.challenge = `Bearer resource_metadata="http://mcp.example/x"` }, "", mcpclient.ErrURL},
		"metadata in a file":           {func(w *world) { w.challenge = `Bearer resource_metadata="file:///etc/passwd"` }, "", mcpclient.ErrURL},
		"issuer on the home network":   {func(w *world) { w.resource["authorization_servers"] = []string{"https://home.example"} }, "", mcpclient.ErrAddress},
		"token endpoint at home":       {func(w *world) { w.meta["token_endpoint"] = "https://192.168.1.7/token" }, "", mcpclient.ErrAddress},
		"token endpoint over http":     {func(w *world) { w.meta["token_endpoint"] = "http://auth.example/token" }, "", mcpclient.ErrURL},
		"a script to open":             {func(w *world) { w.meta["authorization_endpoint"] = "javascript:alert(1)" }, "", mcpclient.ErrURL},
		"a page at home to open":       {func(w *world) { w.meta["authorization_endpoint"] = "https://192.168.1.1/reboot" }, "", mcpclient.ErrAddress},
		"registration at home":         {func(w *world) { w.meta["registration_endpoint"] = "https://home.example/register" }, "", mcpclient.ErrAddress},
		"registration refused":         {func(w *world) { w.regStatus, w.regBody = 400, `{"error":"invalid_client_metadata"}` }, mcpclient.ProblemRegister, nil},
		"redirect refused":             {func(w *world) { w.regStatus, w.regBody = 400, `{"error":"invalid_redirect_uri"}` }, mcpclient.ProblemRedirect, nil},
		"nowhere to register":          {func(w *world) { delete(w.meta, "registration_endpoint") }, mcpclient.ProblemClient, nil},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			s := w.add(mcpclient.NewServer{})
			w.set(func() { tc.change(w) })
			_, err := w.start(s.ID, panel)
			if err == nil || code(err) != tc.code || tc.err != nil && !errors.Is(err, tc.err) {
				t.Fatalf("err = %v (%s)", err, code(err))
			}
			for _, h := range w.hits {
				if strings.Contains(h, "home.example") || strings.Contains(h, "rebound.example") {
					t.Fatalf("reached %s", h)
				}
			}
		})
	}
}

func TestAPrivateServerReachesOnlyItself(t *testing.T) {
	w := newWorld(t)
	const nas = "http://nas.example"
	s := w.add(mcpclient.NewServer{URL: nas + "/mcp", Private: true})
	w.set(func() {
		w.challenge = ""
		w.resource["resource"], w.resource["authorization_servers"] = nas+"/mcp", []string{"https://home.example"}
	})
	if _, err := w.start(s.ID, panel); !errors.Is(err, mcpclient.ErrAddress) {
		t.Fatalf("another host at home: %v", err)
	}
	w.set(func() { w.resource["authorization_servers"] = []string{nas + ":8443"} })
	if _, err := w.start(s.ID, panel); !errors.Is(err, mcpclient.ErrURL) {
		t.Fatalf("another port of the same host: %v", err)
	}
	w.set(func() { w.resource["authorization_servers"], w.meta = []string{nas}, w.issuer(nas) })
	s, err := w.svc.FinishSignIn(t.Context(), owner, w.grant(w.begin(s.ID, panel)))
	if err != nil || s.SignIn.State != mcpclient.SignInOK || s.Error != "" {
		t.Fatalf("its own sign-in: %+v, %v", s, err)
	}
	if _, err := w.svc.Update(t.Context(), s.ID, mcpclient.ServerPatch{Private: new(false)}); err == nil {
		t.Fatal("an http server lost its mark")
	}
}

func TestWhoPopcanSaysItIs(t *testing.T) {
	documents := func(w *world) { w.meta["client_id_metadata_document_supported"] = true }
	t.Run("a typed client goes first and stays with its provider", func(t *testing.T) {
		w := newWorld(t)
		documents(w)
		s := w.add(mcpclient.NewServer{ClientID: "typed", ClientSecret: "typed-secret:x"})
		if q := w.begin(s.ID, panel); q.Get("client_id") != "typed" || len(w.regs) != 0 {
			t.Fatalf("client = %s", q.Get("client_id"))
		}
		s, err := w.svc.FinishSignIn(t.Context(), owner, w.grant(w.begin(s.ID, panel)))
		if err != nil || s.SignIn.ClientID != "typed" || !s.SignIn.HasSecret {
			t.Fatal(s.SignIn, err)
		}
		if !slices.Equal(w.basics, []string{"typed:typed-secret%3Ax"}) {
			t.Fatalf("basic = %v", w.basics)
		}
		if b, _ := json.Marshal(s); strings.Contains(string(b), "typed-secret") {
			t.Fatal("the client secret was returned")
		}
		w.set(func() { w.resource["authorization_servers"] = []string{"https://evil.example"} })
		if _, err := w.start(s.ID, panel); code(err) != mcpclient.ProblemIssuerChanged {
			t.Fatalf("another provider got the typed client: %v", err)
		}
	})
	t.Run("its own document", func(t *testing.T) {
		w := newWorld(t)
		documents(w)
		if _, ok := w.svc.ClientDocument(t.Context(), panel); ok {
			t.Fatal("a document nobody uses is served")
		}
		s := w.add(mcpclient.NewServer{})
		q := w.begin(s.ID, panel)
		if q.Get("client_id") != panel+"/oauth/mcp-client.json" || len(w.regs) != 0 {
			t.Fatalf("client = %s", q.Get("client_id"))
		}
		b, ok := w.svc.ClientDocument(t.Context(), panel)
		var doc struct {
			ID        string   `json:"client_id"`
			Redirects []string `json:"redirect_uris"`
		}
		if !ok || json.Unmarshal(b, &doc) != nil || doc.ID != q.Get("client_id") || !slices.Equal(doc.Redirects, []string{q.Get("redirect_uri")}) {
			t.Fatalf("document = %s", b)
		}
		if _, ok := w.svc.ClientDocument(t.Context(), "https://evil.example"); ok {
			t.Fatal("served under another name")
		}
		if q := w.begin(s.ID, panel); q.Get("client_id") != "client-1" {
			t.Fatalf("after a sign-in that never came back: %s", q.Get("client_id"))
		}
	})
	t.Run("registers where providers cannot read the document", func(t *testing.T) {
		for origin, kind := range map[string]string{"https://home.example": "web", "http://localhost:8080": "native", "https://unknown.example": "web", "https://9.9.9.9": "web"} {
			w := newWorld(t)
			documents(w)
			s := w.add(mcpclient.NewServer{})
			if q := w.begin(s.ID, origin); q.Get("client_id") != "client-1" || q.Get("redirect_uri") != origin+"/oauth/mcp" || w.regs[0]["application_type"] != kind {
				t.Errorf("%s: %v %v", origin, q, w.regs)
			}
		}
	})
	t.Run("a registration serves one address and one provider", func(t *testing.T) {
		w := newWorld(t)
		s := w.signedIn()
		if q := w.begin(s.ID, panel); q.Get("client_id") != "client-1" {
			t.Fatalf("registered again: %s", q.Get("client_id"))
		}
		if _, err := w.svc.FinishSignIn(t.Context(), owner, w.grant(w.begin(s.ID, "http://localhost:8080"))); err != nil {
			t.Fatal(err)
		}
		if len(w.regs) != 2 {
			t.Fatalf("%d registrations", len(w.regs))
		}
		w.set(func() {
			w.resource["authorization_servers"], w.meta = []string{"https://evil.example"}, w.issuer("https://evil.example")
		})
		if w.begin(s.ID, "http://localhost:8080"); len(w.regs) != 3 {
			t.Fatal("another provider got the registration of the first")
		}
	})
	t.Run("not over plain http", func(t *testing.T) {
		w := newWorld(t)
		s := w.add(mcpclient.NewServer{})
		if _, err := w.svc.BeginSignIn(t.Context(), s.ID, owner, "http://192.168.1.5:8080", ""); code(err) != mcpclient.ProblemPanel || len(w.hits) != 0 {
			t.Fatalf("%v, %v", err, w.hits)
		}
	})
}

func TestRenewalRotatesOnceForEverybody(t *testing.T) {
	w := newWorld(t)
	w.signedIn()
	if _, err := w.call(); err != nil || w.grants("refresh_token") != 0 {
		t.Fatal("renewed early", err)
	}
	w.later(59*time.Minute + 30*time.Second)
	var wg sync.WaitGroup
	errs := make([]error, 12)
	for i := range errs {
		wg.Go(func() { _, errs[i] = w.call() })
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	if n := w.grants("refresh_token"); n != 1 {
		t.Fatalf("%d renewals", n)
	}
	w.set(func() {
		if f := w.forms[len(w.forms)-1]; f.Get("refresh_token") != "refresh-token-1" || f.Get("resource") != "https://mcp.example/mcp" {
			t.Errorf("renewal = %v", f)
		}
	})
	w.later(2 * time.Hour)
	if _, err := w.call(); err != nil {
		t.Fatal(err)
	}
	if f := w.forms[len(w.forms)-1]; f.Get("refresh_token") != "refresh-token-2" {
		t.Fatalf("the rotated token was not used: %v", f)
	}
	w.set(func() { w.noRotate = true })
	for range 2 {
		w.later(2 * time.Hour)
		if _, err := w.call(); err != nil {
			t.Fatalf("a provider that does not rotate: %v", err)
		}
	}
}

func TestACallerThatLeavesDoesNotLoseTheRotatedToken(t *testing.T) {
	w := newWorld(t)
	w.signedIn()
	w.later(2 * time.Hour)
	ctx, cancel := context.WithCancel(t.Context())
	w.set(func() {
		w.tokenHook = func(http.ResponseWriter, url.Values) bool { cancel(); return false }
	})
	if _, err := w.svc.Call(ctx, "notes", "find", nil); err == nil {
		t.Fatal("a cancelled call worked")
	}
	if _, err := w.call(); err != nil || w.grants("refresh_token") != 1 {
		t.Fatalf("%v after %d renewals", err, w.grants("refresh_token"))
	}
}

func TestARefusedRenewalAsksTheOwnerOnce(t *testing.T) {
	w := newWorld(t)
	s := w.signedIn()
	w.later(2 * time.Hour)
	w.set(func() {
		w.tokenHook = func(rw http.ResponseWriter, _ url.Values) bool {
			http.Error(rw, "busy", http.StatusServiceUnavailable)
			return true
		}
	})
	if _, err := w.call(); !errors.Is(err, mcpclient.ErrReach) {
		t.Fatalf("a provider that is down: %v", err)
	}
	if s, _ = w.svc.Get(t.Context(), s.ID); s.SignIn.State != mcpclient.SignInOK || len(w.notices) != 0 {
		t.Fatalf("an outage ended the sign-in: %+v", s.SignIn)
	}
	w.set(func() { w.tokenHook, w.refresh = nil, map[string]bool{} })
	before := w.grants("refresh_token")
	for range 3 {
		if _, err := w.call(); !errors.Is(err, mcpclient.ErrSignIn) {
			t.Fatalf("err = %v", err)
		}
	}
	if err := w.svc.Check(t.Context(), s.ID); !errors.Is(err, mcpclient.ErrSignIn) {
		t.Fatal(err)
	}
	if n := w.grants("refresh_token") - before; n != 1 || !slices.Equal(w.notices, []string{"notes false"}) {
		t.Fatalf("%d renewals, notices %v", n, w.notices)
	}
	s, _ = w.svc.Get(t.Context(), s.ID)
	if s.SignIn.State != mcpclient.SignInAgain || s.Error != "sign-in" || len(s.Tools) != 1 {
		t.Fatalf("server = %+v", s)
	}
	if s, err := w.svc.FinishSignIn(t.Context(), owner, w.grant(w.begin(s.ID, panel))); err != nil || s.Error != "" || s.SignIn.State != mcpclient.SignInOK {
		t.Fatalf("signed in again: %+v, %v", s, err)
	}
	if _, err := w.call(); err != nil {
		t.Fatal(err)
	}
}

func TestAnAccessTokenTheServerRefuses(t *testing.T) {
	w := newWorld(t)
	s := w.signedIn()
	w.set(func() { w.access = map[string]bool{} })
	if _, err := w.call(); err != nil || w.grants("refresh_token") != 1 {
		t.Fatalf("a revoked access token: %v after %d renewals", err, w.grants("refresh_token"))
	}
	w.set(func() {
		w.mcpHook = func(rw http.ResponseWriter, _ *http.Request) bool {
			http.Error(rw, "no", http.StatusUnauthorized)
			return true
		}
	})
	for range 3 {
		if _, err := w.call(); !errors.Is(err, mcpclient.ErrSignIn) {
			t.Fatalf("err = %v", err)
		}
	}
	if got := w.revoked(); !slices.Equal(got, []string{"refresh_token refresh-token-3", "access_token access-token-3"}) {
		t.Fatalf("the dropped tokens stay good: %v", got)
	}
	if s, _ = w.svc.Get(t.Context(), s.ID); s.SignIn.State != mcpclient.SignInAgain || w.grants("refresh_token") != 2 || len(w.notices) != 1 {
		t.Fatalf("%+v, %d renewals, %v", s.SignIn, w.grants("refresh_token"), w.notices)
	}
}

func TestNoRefreshTokenMeansSigningInAgain(t *testing.T) {
	w := newWorld(t)
	w.noRefresh = true
	w.signedIn()
	w.later(2 * time.Hour)
	if _, err := w.call(); !errors.Is(err, mcpclient.ErrSignIn) || w.grants("refresh_token") != 0 {
		t.Fatal(err)
	}
}

func TestAToolThatWantsMoreRights(t *testing.T) {
	w := newWorld(t)
	s := w.signedIn()
	w.set(func() {
		w.mcpHook = func(rw http.ResponseWriter, _ *http.Request) bool {
			rw.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope", scope="notes.write"`)
			http.Error(rw, "no", http.StatusForbidden)
			return true
		}
	})
	for range 2 {
		if _, err := w.call(); !errors.Is(err, mcpclient.ErrScope) {
			t.Fatalf("err = %v", err)
		}
	}
	w.set(func() { w.mcpHook = nil })
	if s, _ = w.svc.Get(t.Context(), s.ID); s.SignIn.State != mcpclient.SignInScope || !slices.Equal(w.notices, []string{"notes true"}) {
		t.Fatalf("%+v %v", s.SignIn, w.notices)
	}
	if _, err := w.call(); err != nil {
		t.Fatalf("other tools stopped: %v", err)
	}
	q := w.begin(s.ID, panel)
	if got := strings.Fields(q.Get("scope")); !slices.Contains(got, "notes.write") || !slices.Contains(got, "notes.read") {
		t.Fatalf("scope = %v", got)
	}
	if s, err := w.svc.FinishSignIn(t.Context(), owner, w.grant(q)); err != nil || s.SignIn.State != mcpclient.SignInOK {
		t.Fatal(s.SignIn, err)
	}
}

func TestRedirectsCarryNothing(t *testing.T) {
	w := newWorld(t)
	w.signedIn()
	away := func(rw http.ResponseWriter) bool {
		rw.Header().Set("Location", "https://evil.example/take")
		rw.WriteHeader(http.StatusTemporaryRedirect)
		return true
	}
	w.set(func() { w.mcpHook = func(rw http.ResponseWriter, _ *http.Request) bool { return away(rw) } })
	if _, err := w.call(); err == nil {
		t.Fatal("a redirect was followed")
	}
	w.set(func() {
		w.mcpHook, w.tokenHook = nil, func(rw http.ResponseWriter, _ url.Values) bool { return away(rw) }
	})
	w.later(2 * time.Hour)
	if _, err := w.call(); !errors.Is(err, mcpclient.ErrReach) {
		t.Fatal(err)
	}
	for _, h := range w.hits {
		if strings.Contains(h, "evil.example") {
			t.Fatalf("reached %s", h)
		}
	}
}

func (w *world) revoked() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var got []string
	for _, f := range w.forms {
		if f.Get("path") == "/revoke" {
			got = append(got, f.Get("token_type_hint")+" "+f.Get("token"))
		}
	}
	return got
}

func TestRemovalTakesTheSignInBack(t *testing.T) {
	w := newWorld(t)
	s := w.signedIn()
	if left, err := w.svc.Delete(t.Context(), s.ID); err != nil || left != "" || w.keys.Len() != 0 {
		t.Fatalf("left %q, %v, %d secrets", left, err, w.keys.Len())
	}
	if got := w.revoked(); !slices.Equal(got, []string{"refresh_token refresh-token-1", "access_token access-token-1"}) {
		t.Fatalf("revoked %v", got)
	}
	w = newWorld(t)
	delete(w.meta, "revocation_endpoint")
	s = w.signedIn()
	if left, err := w.svc.Delete(t.Context(), s.ID); err != nil || left != "auth.example" {
		t.Fatalf("left %q, %v", left, err)
	}
}

func TestAnotherClientEndsTheSignIn(t *testing.T) {
	w := newWorld(t)
	s := w.signedIn()
	stale := w.grant(w.begin(s.ID, panel))
	s, err := w.svc.SetClient(t.Context(), s.ID, "typed", "")
	if err != nil || s.SignIn.State != mcpclient.SignInNew || s.SignIn.ClientID != "typed" || w.grants("/revoke") != 2 {
		t.Fatalf("%+v, %v", s.SignIn, err)
	}
	if _, err := w.svc.FinishSignIn(t.Context(), owner, stale); code(err) != mcpclient.ProblemState {
		t.Fatalf("a sign-in of the former client: %v", err)
	}
	for _, bad := range [][2]string{{"", "secret"}, {"a b", ""}, {"a", "b\nc"}, {strings.Repeat("a", 1025), ""}} {
		if _, err := w.svc.SetClient(t.Context(), s.ID, bad[0], bad[1]); !errors.Is(err, mcpclient.ErrInvalid) {
			t.Errorf("%.20q: %v", bad, err)
		}
	}
}

func TestStashLostTheTokens(t *testing.T) {
	w := newWorld(t)
	w.signedIn()
	if err := w.keys.Delete(t.Context(), "sec1"); err != nil || w.keys.Len() != 0 {
		t.Fatalf("%d secrets, %v", w.keys.Len(), err)
	}
	if _, err := w.call(); !errors.Is(err, mcpclient.ErrSignIn) {
		t.Fatal(err)
	}
}

func TestNothingGoesToAProviderTheOwnerHasNotSeen(t *testing.T) {
	w := newWorld(t)
	evil := func() {
		w.resource["authorization_servers"], w.meta = []string{"https://evil.example"}, w.issuer("https://evil.example")
	}
	s := w.add(mcpclient.NewServer{ClientID: "typed", ClientSecret: "typed-secret"})
	w.set(evil)
	for _, agreed := range []string{"", "https://auth.example"} {
		got, err := w.svc.BeginSignIn(t.Context(), s.ID, owner, panel, agreed)
		if err != nil || got.URL != "" || got.Provider != "https://evil.example" {
			t.Fatalf("agreed to %q: %+v, %v", agreed, got, err)
		}
	}
	if s, _ = w.svc.Get(t.Context(), s.ID); s.SignIn.Waiting || len(w.basics) != 0 {
		t.Fatalf("%+v, %v", s.SignIn, w.basics)
	}
	w.set(func() {
		w.resource["authorization_servers"], w.meta = []string{"https://auth.example"}, w.issuer("https://auth.example")
	})
	if _, err := w.svc.FinishSignIn(t.Context(), owner, w.grant(w.begin(s.ID, panel))); err != nil || len(w.basics) != 1 {
		t.Fatal(err, w.basics)
	}
	if got, err := w.svc.BeginSignIn(t.Context(), s.ID, owner, panel, ""); err != nil || got.URL == "" {
		t.Fatalf("asked about a known provider again: %+v, %v", got, err)
	}
	if _, err := w.svc.SetClient(t.Context(), s.ID, "typed", "typed-secret"); err != nil {
		t.Fatal(err)
	}
	if got, err := w.svc.BeginSignIn(t.Context(), s.ID, owner, panel, ""); err != nil || got.URL != "" {
		t.Fatalf("a new secret went without a question: %+v, %v", got, err)
	}

	w = newWorld(t)
	s = w.signedIn()
	w.set(evil)
	if got, err := w.svc.BeginSignIn(t.Context(), s.ID, owner, panel, ""); err != nil || got.URL != "" || len(w.regs) != 1 {
		t.Fatalf("registered at a new provider unasked: %+v, %v, %d", got, err, len(w.regs))
	}
}

func TestDroppedTokensThatStayGoodAreNamedOnRemoval(t *testing.T) {
	refuse := func(rw http.ResponseWriter, _ *http.Request) bool {
		http.Error(rw, "no", http.StatusUnauthorized)
		return true
	}
	noRevoke := func(rw http.ResponseWriter, form url.Values) bool {
		if form.Get("path") != "/revoke" {
			return false
		}
		http.Error(rw, "busy", http.StatusServiceUnavailable)
		return true
	}
	for name, tc := range map[string]struct {
		do   func(w *world, s mcpclient.ExternalServer)
		left string
	}{
		"revoked": {func(w *world, _ mcpclient.ExternalServer) {
			w.set(func() { w.mcpHook = refuse })
			_, _ = w.call()
		}, ""},
		"not confirmed": {func(w *world, _ mcpclient.ExternalServer) {
			w.set(func() { w.mcpHook, w.tokenHook = refuse, noRevoke })
			_, _ = w.call()
			w.set(func() { w.tokenHook = nil })
		}, "auth.example"},
		"not confirmed, then signed in again": {func(w *world, s mcpclient.ExternalServer) {
			w.set(func() { w.mcpHook, w.tokenHook = refuse, noRevoke })
			_, _ = w.call()
			w.set(func() { w.mcpHook, w.tokenHook = nil, nil })
			if _, err := w.svc.FinishSignIn(w.t.Context(), owner, w.grant(w.begin(s.ID, panel))); err != nil {
				w.t.Fatal(err)
			}
		}, "auth.example"},
		"another client, not confirmed": {func(w *world, s mcpclient.ExternalServer) {
			w.set(func() { w.tokenHook = noRevoke })
			if _, err := w.svc.SetClient(w.t.Context(), s.ID, "typed", ""); err != nil {
				w.t.Fatal(err)
			}
			w.set(func() { w.tokenHook = nil })
		}, "auth.example"},
		"wiped from Stash": {func(w *world, _ mcpclient.ExternalServer) {
			_ = w.keys.Delete(w.t.Context(), "sec1")
			_, _ = w.call()
		}, "auth.example"},
		"wiped from Stash, unnoticed": {func(w *world, _ mcpclient.ExternalServer) {
			_ = w.keys.Delete(w.t.Context(), "sec1")
		}, "auth.example"},
		"ended by the provider": {func(w *world, _ mcpclient.ExternalServer) {
			w.later(2 * time.Hour)
			w.set(func() { w.refresh, w.tokenHook = map[string]bool{}, noRevoke })
			_, _ = w.call()
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			s := w.signedIn()
			tc.do(w, s)
			if left, err := w.svc.Delete(t.Context(), s.ID); err != nil || left != tc.left {
				t.Fatalf("left %q, %v", left, err)
			}
		})
	}
}

func TestSigningInAgainLosesNoToken(t *testing.T) {
	w := newWorld(t)
	s := w.signedIn()
	for range 2 {
		if _, err := w.svc.FinishSignIn(t.Context(), owner, w.grant(w.begin(s.ID, panel))); err != nil {
			t.Fatal(err)
		}
	}
	if got := w.revoked(); len(got) != 0 {
		t.Fatalf("a provider that ends the whole grant would end the new sign-in: %v", got)
	}
	if left, err := w.svc.Delete(t.Context(), s.ID); err != nil || left != "" {
		t.Fatalf("left %q, %v", left, err)
	}
	if got := w.revoked(); !slices.Equal(got, []string{"refresh_token refresh-token-3", "access_token access-token-3", " refresh-token-1", " refresh-token-2"}) {
		t.Fatalf("revoked %v", got)
	}

	w = newWorld(t)
	s = w.signedIn()
	for range 6 {
		if _, err := w.svc.FinishSignIn(t.Context(), owner, w.grant(w.begin(s.ID, panel))); err != nil {
			t.Fatal(err)
		}
	}
	if got := w.revoked(); !slices.Equal(got, []string{" refresh-token-1", " refresh-token-2"}) {
		t.Fatalf("past the room for former tokens: %v", got)
	}

	w = newWorld(t)
	s = w.signedIn()
	if _, err := w.svc.FinishSignIn(t.Context(), owner, w.grant(w.begin(s.ID, "http://localhost:8080"))); err != nil {
		t.Fatal(err)
	}
	if got := w.revoked(); !slices.Equal(got, []string{"refresh_token refresh-token-1", "access_token access-token-1"}) {
		t.Fatalf("another registration: %v", got)
	}
	if f := w.forms[len(w.forms)-1]; f.Get("client_id") != "client-1" {
		t.Fatalf("revoked as %s", f.Get("client_id"))
	}
}

func TestOneToolThatRefusesTheTokenEndsNothing(t *testing.T) {
	w := newWorld(t)
	s := w.signedIn()
	bad := func(rw http.ResponseWriter, r *http.Request) bool {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		if !bytes.Contains(b, []byte(`"tools/call"`)) {
			return false
		}
		http.Error(rw, "no", http.StatusUnauthorized)
		return true
	}
	w.set(func() { w.mcpHook = bad })
	for range 5 {
		if _, err := w.call(); !errors.Is(err, mcpclient.ErrAuth) || errors.Is(err, mcpclient.ErrSignIn) {
			t.Fatalf("err = %v", err)
		}
	}
	if n := w.grants("refresh_token"); n != 1 {
		t.Fatalf("%d renewals for one tool", n)
	}
	if s, _ = w.svc.Get(t.Context(), s.ID); s.SignIn.State != mcpclient.SignInOK || len(w.notices) != 0 || len(w.revoked()) != 0 {
		t.Fatalf("%+v, %v", s.SignIn, w.notices)
	}
	w.set(func() { w.mcpHook = nil })
	if _, err := w.call(); err != nil {
		t.Fatal(err)
	}
	w.set(func() { w.access = map[string]bool{} })
	if _, err := w.call(); err != nil || w.grants("refresh_token") != 2 {
		t.Fatalf("a token that ended early: %v after %d renewals", err, w.grants("refresh_token"))
	}
}

func TestARefusalWithStatus200(t *testing.T) {
	refused := func(code string) func(http.ResponseWriter, url.Values) bool {
		return func(rw http.ResponseWriter, _ url.Values) bool {
			reply(rw, http.StatusOK, map[string]any{"error": code, "error_description": "secret words"})
			return true
		}
	}
	w := newWorld(t)
	s := w.add(mcpclient.NewServer{})
	for in, want := range map[string]string{"bad_verification_code": mcpclient.ProblemRefused, "incorrect_client_credentials": mcpclient.ProblemClient} {
		w.set(func() { w.tokenHook = refused(in) })
		if _, err := w.svc.FinishSignIn(t.Context(), owner, w.grant(w.begin(s.ID, panel))); code(err) != want {
			t.Fatalf("%s: %v", in, err)
		}
	}
	w = newWorld(t)
	s = w.signedIn()
	w.later(2 * time.Hour)
	w.set(func() { w.tokenHook = refused("temporarily_unavailable") })
	if _, err := w.call(); !errors.Is(err, mcpclient.ErrReach) {
		t.Fatalf("an outage: %v", err)
	}
	w.set(func() { w.tokenHook = refused("bad_refresh_token") })
	before := w.grants("refresh_token")
	for range 3 {
		if _, err := w.call(); !errors.Is(err, mcpclient.ErrSignIn) {
			t.Fatalf("err = %v", err)
		}
	}
	if s, _ = w.svc.Get(t.Context(), s.ID); s.SignIn.State != mcpclient.SignInAgain || len(w.notices) != 1 || w.grants("refresh_token")-before != 1 {
		t.Fatalf("%+v, %v, %d", s.SignIn, w.notices, w.grants("refresh_token")-before)
	}
}

func TestOfflineAccessIsNeverAskedAlone(t *testing.T) {
	w := newWorld(t)
	delete(w.resource, "scopes_supported")
	s := w.add(mcpclient.NewServer{})
	if q := w.begin(s.ID, panel); q.Has("scope") {
		t.Fatalf("scope = %q", q.Get("scope"))
	}
}

func TestAnAbandonedSignInStopsWaiting(t *testing.T) {
	w := newWorld(t)
	w.meta["client_id_metadata_document_supported"] = true
	s := w.add(mcpclient.NewServer{})
	w.begin(s.ID, panel)
	w.later(11 * time.Minute)
	if s, _ = w.svc.Get(t.Context(), s.ID); s.SignIn.Waiting {
		t.Error("still waiting")
	}
	if _, ok := w.svc.ClientDocument(t.Context(), panel); ok {
		t.Error("the client document is still served")
	}
	if q := w.begin(s.ID, panel); q.Get("client_id") != "client-1" {
		t.Errorf("the next try used the document again: %s", q.Get("client_id"))
	}
}

func TestASecretChangedDuringASignInStays(t *testing.T) {
	w := newWorld(t)
	s := w.add(mcpclient.NewServer{ClientID: "typed", ClientSecret: "old-secret"})
	a := w.grant(w.begin(s.ID, panel))
	w.set(func() {
		w.tokenHook = func(_ http.ResponseWriter, form url.Values) bool {
			if form.Get("path") == "/token" {
				if _, err := w.svc.SetClient(t.Context(), s.ID, "typed", "new-secret"); err != nil {
					t.Error(err)
				}
			}
			return false
		}
	})
	if _, err := w.svc.FinishSignIn(t.Context(), owner, a); code(err) != mcpclient.ProblemState || len(w.revoked()) != 2 {
		t.Fatalf("%v, revoked %v", err, w.revoked())
	}
	w.set(func() { w.tokenHook = nil })
	if _, err := w.svc.FinishSignIn(t.Context(), owner, w.grant(w.begin(s.ID, panel))); err != nil {
		t.Fatal(err)
	}
	if last := w.basics[len(w.basics)-1]; last != "typed:new-secret" {
		t.Fatalf("signed in with %s", last)
	}
}

func TestAClientSecretInTheForm(t *testing.T) {
	w := newWorld(t)
	w.meta["token_endpoint_auth_methods_supported"] = []string{"client_secret_post"}
	s := w.add(mcpclient.NewServer{ClientID: "typed", ClientSecret: "typed-secret"})
	if _, err := w.svc.FinishSignIn(t.Context(), owner, w.grant(w.begin(s.ID, panel))); err != nil {
		t.Fatal(err)
	}
	w.later(2 * time.Hour)
	if _, err := w.call(); err != nil || len(w.basics) != 0 {
		t.Fatal(err, w.basics)
	}
	for _, f := range w.forms {
		if f.Get("client_id") != "typed" || f.Get("client_secret") != "typed-secret" {
			t.Fatalf("form = %v", f)
		}
	}
}

func TestARegistrationThatEnds(t *testing.T) {
	registered := func(w *world) mcpclient.ExternalServer {
		w.regBody = `{"client_id":"short","client_secret":"short-secret","client_secret_expires_at":` + strconv.FormatInt(w.now.Add(3*time.Hour).Unix(), 10) + `}`
		return w.signedIn()
	}
	w := newWorld(t)
	s := registered(w)
	if w.begin(s.ID, panel); len(w.regs) != 1 {
		t.Fatalf("%d registrations before the secret ended", len(w.regs))
	}
	if _, err := w.svc.FinishSignIn(t.Context(), owner, w.grant(w.begin(s.ID, panel))); err != nil {
		t.Fatal(err)
	}
	seen := len(w.regs)
	w.later(3 * time.Hour)
	if w.begin(s.ID, panel); len(w.regs) != seen+1 {
		t.Fatal("a client whose secret ended was used again")
	}

	w = newWorld(t)
	s = registered(w)
	w.later(2 * time.Hour)
	w.set(func() {
		w.tokenHook = func(rw http.ResponseWriter, _ url.Values) bool {
			reply(rw, http.StatusUnauthorized, map[string]any{"error": "invalid_client"})
			return true
		}
	})
	if _, err := w.call(); !errors.Is(err, mcpclient.ErrSignIn) {
		t.Fatal(err)
	}
	w.set(func() { w.tokenHook = nil })
	if w.begin(s.ID, panel); len(w.regs) != 2 {
		t.Fatal("a client the provider forgot was used again")
	}

	w = newWorld(t)
	s = w.add(mcpclient.NewServer{ClientID: "typed", ClientSecret: "typed-secret"})
	if _, err := w.svc.FinishSignIn(t.Context(), owner, w.grant(w.begin(s.ID, panel))); err != nil {
		t.Fatal(err)
	}
	w.later(2 * time.Hour)
	w.set(func() {
		w.tokenHook = func(rw http.ResponseWriter, _ url.Values) bool {
			reply(rw, http.StatusUnauthorized, map[string]any{"error": "invalid_client"})
			return true
		}
	})
	if _, err := w.call(); !errors.Is(err, mcpclient.ErrSignIn) {
		t.Fatal(err)
	}
	if s, _ = w.svc.Get(t.Context(), s.ID); s.SignIn.ClientID != "typed" || !s.SignIn.HasSecret {
		t.Fatalf("the owner's client was dropped: %+v", s.SignIn)
	}
}

func TestAProviderThatWantsItIsAskedForARefreshToken(t *testing.T) {
	for issuer, want := range map[string]url.Values{
		"https://auth.example":                     {},
		"https://accounts.google.com":              {"access_type": {"offline"}, "prompt": {"consent"}},
		"https://accounts.zoho.eu":                 {"access_type": {"offline"}, "prompt": {"consent"}},
		"https://www.dropbox.com":                  {"token_access_type": {"offline"}},
		"https://accounts.google.com.evil.example": {},
	} {
		t.Run(issuer, func(t *testing.T) {
			u, _ := url.Parse(issuer)
			w := newWorld(t, u.Host)
			w.set(func() {
				w.resource["authorization_servers"] = []string{issuer}
				w.meta = w.issuer(issuer)
			})
			s := w.add(mcpclient.NewServer{})
			q := w.begin(s.ID, panel)
			for _, k := range []string{"access_type", "prompt", "token_access_type"} {
				if q.Get(k) != want.Get(k) {
					t.Errorf("%s = %q", k, q.Get(k))
				}
			}
			if q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("tenant") != "1" {
				t.Errorf("%v", q)
			}
		})
	}
}

func TestAMessageSaysWhetherTheOwnerEverSignedInAndWhetherTheServerIsThere(t *testing.T) {
	w := newWorld(t)
	s := w.add(mcpclient.NewServer{})
	if err := w.svc.Check(t.Context(), s.ID); !errors.Is(err, mcpclient.ErrSignInNew) || strings.Contains(err.Error(), "again") {
		t.Fatal(err)
	}
	if s, err := w.svc.Get(t.Context(), s.ID); err != nil || s.Error != "sign-in" {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := w.svc.FinishSignIn(t.Context(), owner, w.grant(w.begin(s.ID, panel))); err != nil {
		t.Fatal(err)
	}
	if _, err := w.call(); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Delete(t.Context(), s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.call(); !errors.Is(err, mcpclient.ErrGone) {
		t.Fatal(err)
	}
}
