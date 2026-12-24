package mcpclient

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	AuthOAuth = "oauth"

	// SignInNew has never been signed in, SignInAgain was refused later, SignInScope works but a tool wants more.
	SignInNew   = "new"
	SignInOK    = "ok"
	SignInAgain = "again"
	SignInScope = "scope"

	clientOwner    = "owner"
	clientDocument = "document"
	clientDynamic  = "dynamic"

	pendingFor  = 10 * time.Minute
	renewBefore = time.Minute
	vainFor     = 10 * time.Minute
	maxCode     = 4 << 10
	maxFormer   = 4
	maxEnvelope = 15 << 10
)

type ServerSignIn struct {
	State     string `json:"state" enum:"new,ok,again,scope" doc:"new: not signed in yet; again: the sign-in was refused and tools fail until the owner signs in; scope: signed in, but a tool wants more rights"`
	Provider  string `json:"provider,omitempty" doc:"Host of the service the owner signed in at"`
	ClientID  string `json:"clientId,omitempty" doc:"The client ID the owner typed in"`
	HasSecret bool   `json:"hasSecret,omitempty" doc:"The owner typed in a client secret too; it is never returned"`
	Waiting   bool   `json:"waiting,omitempty" doc:"The owner was sent to the provider and has not come back yet"`
}

// envelope is what a server's Stash entry holds. Former are tokens a later sign-in replaced: some providers end the
// whole grant with any of its tokens, so they are revoked only together with the present one.
type envelope struct {
	Access  string   `json:"access,omitempty"`
	Refresh string   `json:"refresh,omitempty"`
	Secret  string   `json:"secret,omitempty"`
	Former  []string `json:"former,omitempty"`
}

func (e envelope) live() bool { return e.Access != "" || e.Refresh != "" || len(e.Former) > 0 }

// SignInStart has URL only once the owner agreed to Provider.
type SignInStart struct {
	Provider string `json:"provider" doc:"The sign-in service the MCP server names, for the owner to read"`
	URL      string `json:"url,omitempty" doc:"Where to send this browser; missing until the owner agreed to the provider"`
}

type pending struct {
	server    string
	session   [32]byte
	verifier  string
	redirect  string
	resource  string
	scopes    []string
	client    oauthClient
	issuer    string
	namesSelf bool
	tokenURL  string
	revokeURL string
	expires   time.Time
}

type SignInAnswer struct {
	State  string
	Code   string
	Issuer string
	Error  string
}

// SetNotify is told once when a server's sign-in stops working (more is false) or a tool wants more rights.
func (s *Service) SetNotify(f func(ctx context.Context, server string, more bool)) { s.notify = f }

func (s *Service) tell(ctx context.Context, server string, more bool) {
	if s.notify != nil {
		s.notify(context.WithoutCancel(ctx), server, more)
	}
}

func (s *Service) hold(ctx context.Context, id string) (release func(), err error) {
	s.mu.Lock()
	gate, ok := s.gates[id]
	if !ok {
		gate = make(chan struct{}, 1)
		s.gates[id] = gate
	}
	s.mu.Unlock()
	select {
	case gate <- struct{}{}:
		return func() { <-gate }, nil
	case <-ctx.Done():
		return nil, failure(ctx, ctx.Err())
	}
}

func (s *Service) signInRow(ctx context.Context, id string) (db.McpServerOauth, error) {
	o, err := s.q.GetMCPServerOAuth(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return db.McpServerOauth{ServerID: id, State: SignInNew}, nil
	}
	if err != nil {
		return o, ErrStorage
	}
	return o, nil
}

func (s *Service) putRow(ctx context.Context, o db.McpServerOauth) error {
	if err := s.q.PutMCPServerOAuth(ctx, db.PutMCPServerOAuthParams(o)); err != nil {
		return ErrStorage
	}
	return nil
}

func (s *Service) openEnvelope(ctx context.Context, r db.McpServer) (envelope, error) {
	if r.SecretID == "" {
		return envelope{}, nil
	}
	v, err := s.secrets.Value(ctx, r.SecretID, "mcp server "+r.Name)
	if errors.Is(err, secrets.ErrNotFound) {
		return envelope{}, nil
	}
	if err != nil {
		return envelope{}, ErrStorage
	}
	var e envelope
	if json.Unmarshal([]byte(v), &e) != nil {
		return envelope{}, nil //nolint:nilerr // an entry the owner overwrote in Stash is a sign-in that is gone
	}
	return e, nil
}

func (s *Service) sealEnvelope(ctx context.Context, r db.McpServer, e envelope) error {
	b, err := json.Marshal(e)
	if err != nil {
		return ErrStorage
	}
	if r.SecretID == "" && e.Secret == "" && !e.live() {
		return nil
	}
	in := secrets.Secret{Kind: secrets.KindKey, Name: "MCP server · " + r.Name, Value: string(b), Note: "Popcan's sign-in at the MCP server " + r.Name + ". Popcan renews it by itself.", Private: true}
	if r.SecretID != "" {
		_, err := s.secrets.Put(ctx, r.SecretID, in)
		if err == nil {
			return nil
		}
		if !errors.Is(err, secrets.ErrNotFound) {
			return ErrStorage
		}
	}
	id, err := s.secrets.Put(ctx, "", in)
	if err != nil {
		return ErrStorage
	}
	if n, err := s.q.SetMCPServerSecret(ctx, db.SetMCPServerSecretParams{SecretID: id, ID: r.ID}); err != nil || n == 0 {
		_ = s.secrets.Delete(ctx, id)
		return ErrStorage
	}
	return nil
}

func clientOf(o db.McpServerOauth, e envelope) oauthClient {
	return oauthClient{Kind: o.ClientKind, ID: o.ClientID, Secret: e.Secret, Method: o.ClientMethod, Issuer: o.ClientIssuer, Redirect: o.ClientRedirect, Expires: o.ClientExpires}
}

func clearClient(o *db.McpServerOauth) {
	o.ClientKind, o.ClientID, o.ClientMethod, o.ClientIssuer, o.ClientRedirect, o.ClientExpires = "", "", "", "", "", 0
}

func hostOf(o db.McpServerOauth, r db.McpServer) string {
	if u, err := url.Parse(o.Issuer); err == nil && u.Host != "" {
		return u.Host
	}
	return r.Name
}

func joinHosts(left, host string) string {
	if host == "" || slices.Contains(strings.Split(left, ", "), host) {
		return left
	}
	if left == "" {
		return host
	}
	return left + ", " + host
}

// takeBack revokes what gone holds, tokens Popcan got as o. Its answer is false when they may still be good.
func (s *Service) takeBack(ctx context.Context, r db.McpServer, o db.McpServerOauth, gone envelope) bool {
	if !gone.live() {
		return true
	}
	server, err := url.Parse(r.Url)
	return err == nil && s.client.revoke(ctx, o.RevokeUrl, clientOf(o, gone), gone, server, r.Private != 0)
}

func (s *Service) expired(o db.McpServerOauth) bool {
	return o.ExpiresAt != 0 && o.ExpiresAt <= s.now().Unix()
}

// lost ends a sign-in the provider or the server no longer takes. The tokens go; a client ID the owner typed stays.
// why is the provider's refusal, or nil when the server refused.
func (s *Service) lost(ctx context.Context, r db.McpServer, o db.McpServerOauth, e envelope, why *denied) error {
	ctx = context.WithoutCancel(ctx)
	was, gone, wiped := o, e, e.Access == ""
	if s.expired(o) {
		gone.Access = ""
	}
	if why != nil && why.code == "invalid_grant" {
		gone.Access, gone.Refresh = "", ""
	}
	o.State, o.ExpiresAt = SignInAgain, 0
	e.Access, e.Refresh, e.Former = "", "", nil
	if why != nil && why.badClient() && o.ClientKind != clientOwner {
		clearClient(&o)
		e.Secret = ""
	}
	if wiped || gone.live() {
		o.LeftAt = joinHosts(o.LeftAt, hostOf(was, r))
	}
	if err := s.putRow(ctx, o); err != nil {
		return err
	}
	if err := s.sealEnvelope(ctx, r, e); err != nil {
		return err
	}
	_ = s.q.SetMCPServerCheck(ctx, db.SetMCPServerCheckParams{CheckedAt: r.CheckedAt, Error: errCode(ErrSignIn), ID: r.ID})
	if was.State == SignInOK {
		s.tell(ctx, r.Name, false)
	}
	if !wiped && gone.live() && s.takeBack(ctx, r, was, gone) {
		o.LeftAt = was.LeftAt
		_ = s.putRow(ctx, o)
	}
	return ErrSignIn
}

func signInError(state string) error {
	if state == SignInNew {
		return ErrSignInNew
	}
	return ErrSignIn
}

// access is a token for r. refused is a token r just answered 401 to: it is renewed unless somebody already did.
func (s *Service) access(ctx context.Context, r db.McpServer, refused string) (string, error) {
	release, err := s.hold(ctx, r.ID)
	if err != nil {
		return "", err
	}
	defer release()
	r, err = s.q.GetMCPServer(ctx, r.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrGone
	}
	if err != nil {
		return "", ErrStorage
	}
	o, err := s.signInRow(ctx, r.ID)
	if err != nil {
		return "", err
	}
	if o.State != SignInOK {
		return "", signInError(o.State)
	}
	e, err := s.openEnvelope(ctx, r)
	if err != nil {
		return "", err
	}
	fresh := o.ExpiresAt == 0 || s.now().Add(renewBefore).Unix() < o.ExpiresAt
	if e.Access != "" && fresh && e.Access != refused {
		return e.Access, nil
	}
	if e.Refresh == "" {
		return "", s.lost(ctx, r, o, e, nil)
	}
	return s.renew(ctx, r, o, e)
}

// renew spends the refresh token. A rotated one is worthless after the request, so the caller going away does not
// stop it, and the new one is stored before anybody uses the access token.
func (s *Service) renew(ctx context.Context, r db.McpServer, o db.McpServerOauth, e envelope) (string, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), signInTimeout)
	defer cancel()
	server, err := url.Parse(r.Url)
	if err != nil {
		return "", ErrURL
	}
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {e.Refresh}, "resource": {o.Resource}}
	t, err := s.client.tokens(ctx, o.TokenUrl, clientOf(o, e), form, server, r.Private != 0)
	if no, ok := errors.AsType[*denied](err); ok {
		return "", s.lost(ctx, r, o, e, no)
	}
	if err != nil {
		return "", err
	}
	e.Access = t.Access
	if t.Refresh != "" {
		e.Refresh = t.Refresh
	}
	if len(t.Scopes) > 0 {
		o.Scope = strings.Join(t.Scopes, " ")
	}
	o.ExpiresAt = s.until(t.Lifetime)
	if err := s.sealEnvelope(ctx, r, e); err != nil {
		return "", err
	}
	if err := s.putRow(ctx, o); err != nil {
		return "", err
	}
	return e.Access, nil
}

func (d *denied) badClient() bool {
	return slices.Contains([]string{"invalid_client", "unauthorized_client", "incorrect_client_credentials"}, d.code)
}

func (s *Service) until(lifetime int64) int64 {
	if lifetime == 0 {
		return 0
	}
	return s.now().Unix() + lifetime
}

func (s *Service) refuse(ctx context.Context, r db.McpServer, token string) error {
	release, err := s.hold(ctx, r.ID)
	if err != nil {
		return err
	}
	defer release()
	o, err := s.signInRow(ctx, r.ID)
	if err != nil {
		return err
	}
	if r, err = s.q.GetMCPServer(ctx, r.ID); err != nil {
		return ErrStorage
	}
	e, err := s.openEnvelope(ctx, r)
	if err != nil {
		return err
	}
	if o.State != SignInOK {
		return signInError(o.State)
	}
	if e.Access != token {
		return ErrReach
	}
	return s.lost(ctx, r, o, e, nil)
}

func (s *Service) wantMore(ctx context.Context, r db.McpServer, scopes []string) error {
	release, err := s.hold(ctx, r.ID)
	if err != nil {
		return err
	}
	defer release()
	o, err := s.signInRow(ctx, r.ID)
	if err != nil {
		return err
	}
	have := strings.Fields(o.Wanted)
	if o.State != SignInOK || !slices.ContainsFunc(scopes, func(x string) bool { return !slices.Contains(have, x) }) {
		return ErrScope
	}
	first := o.Wanted == ""
	o.Wanted = strings.Join(joinScopes(have, scopes), " ")
	if err := s.putRow(ctx, o); err != nil {
		return err
	}
	if first {
		s.tell(ctx, r.Name, true)
	}
	return ErrScope
}

func unauthorized(err error) bool {
	no, ok := errors.AsType[*refusal](err)
	return ok && no.status == http.StatusUnauthorized
}

type toolOf struct{ server, tool string }

// inVain says whether a new token did not help tool a moment ago, so that its refusals do not renew again and again.
func (s *Service) inVain(t toolOf) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	until, ok := s.vain[t]
	return ok && s.now().Before(until)
}

// with calls f with r's credentials. A token refused with 401 is renewed and f runs once more: a server that
// answers 401 has not done anything yet. When the new token is refused too, the sign-in ends only if the server also
// refuses to list its tools with it; else the refusal is that tool's own. tool is empty for a listing.
func (s *Service) with(ctx context.Context, r db.McpServer, tool string, f func(Endpoint) error) error {
	e, err := s.endpoint(ctx, r)
	if err != nil {
		return err
	}
	err = f(e)
	if r.Auth != AuthOAuth {
		return err
	}
	refused := func() bool {
		_, err := s.client.List(ctx, e)
		return unauthorized(err)
	}
	of := toolOf{server: r.ID, tool: tool}
	if unauthorized(err) && (!s.inVain(of) || refused()) {
		if e.Token, err = s.access(ctx, r, e.Token); err != nil {
			return err
		}
		if err = f(e); unauthorized(err) {
			if tool == "" || refused() {
				return s.refuse(ctx, r, e.Token)
			}
			s.mu.Lock()
			s.vain[of] = s.now().Add(vainFor)
			s.mu.Unlock()
		}
	}
	if no, ok := errors.AsType[*refusal](err); ok && no.status == http.StatusForbidden && no.challenge.Error == "insufficient_scope" && len(no.challenge.Scopes) > 0 {
		return s.wantMore(ctx, r, no.challenge.Scopes)
	}
	return err
}

func random() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Service) oauthServer(ctx context.Context, id string) (db.McpServer, error) {
	r, err := s.q.GetMCPServer(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, ErrStorage
	}
	if r.Auth != AuthOAuth {
		return r, ErrInvalid
	}
	return r, nil
}

// BeginSignIn finds out where to sign in and answers the address to send the owner's browser to. session is the
// owner's panel session: only it can finish. origin is the address the panel is open at. provider is the one the owner
// agreed to: the MCP server names it, so nothing is registered or sent anywhere before the owner has read it.
func (s *Service) BeginSignIn(ctx context.Context, id, session, origin, provider string) (SignInStart, error) {
	if session == "" {
		return SignInStart{}, ErrInvalid
	}
	redirect, loopback, err := RedirectFor(origin)
	if err != nil {
		return SignInStart{}, err
	}
	r, err := s.oauthServer(ctx, id)
	if err != nil {
		return SignInStart{}, err
	}
	o, err := s.signInRow(ctx, id)
	if err != nil {
		return SignInStart{}, err
	}
	env, err := s.openEnvelope(ctx, r)
	if err != nil {
		return SignInStart{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, signInTimeout)
	defer cancel()
	cl, only := clientOf(o, env), ""
	if cl.Kind == clientOwner {
		only = cl.Issuer
	}
	e := Endpoint{URL: r.Url, Private: r.Private != 0}
	f, err := s.client.discover(ctx, e, only)
	if err != nil {
		return SignInStart{}, err
	}
	if !sameIssuer(f.meta.Issuer, provider) && (o.Issuer == "" || !sameIssuer(f.meta.Issuer, o.Issuer)) {
		return SignInStart{Provider: f.meta.Issuer}, nil
	}
	server, err := url.Parse(r.Url)
	if err != nil {
		return SignInStart{}, ErrURL
	}
	retry := s.unfinished(id)
	if cl, err = s.chooseClient(ctx, cl, f.meta, origin, redirect, loopback, retry, server, e.Private); err != nil {
		return SignInStart{}, err
	}
	scopes := f.scopes
	if o.Issuer == f.meta.Issuer {
		scopes = joinScopes(strings.Fields(o.Scope), strings.Fields(o.Wanted), scopes)
	}
	if len(scopes) > 0 && slices.Contains(f.meta.Scopes, "offline_access") {
		scopes = joinScopes([]string{"offline_access"}, scopes)
	}
	to, err := url.Parse(f.meta.Authorize)
	if err != nil {
		return SignInStart{}, ErrURL
	}
	state, verifier := random(), random()
	sum := sha256.Sum256([]byte(verifier))
	q := to.Query()
	for k, v := range map[string]string{
		"response_type": "code", "client_id": cl.ID, "redirect_uri": redirect, "state": state, "resource": f.resource,
		"code_challenge": base64.RawURLEncoding.EncodeToString(sum[:]), "code_challenge_method": "S256",
	} {
		q.Set(k, v)
	}
	for _, kv := range offlineParams[strings.TrimSuffix(f.meta.Issuer, "/")] {
		q.Set(kv[0], kv[1])
	}
	q.Del("scope")
	if len(scopes) > 0 {
		q.Set("scope", strings.Join(scopes, " "))
	}
	to.RawQuery = q.Encode()
	s.mu.Lock()
	for k, p := range s.pending {
		if p.server == id {
			delete(s.pending, k)
		}
	}
	s.pending[state] = pending{
		server: id, session: sha256.Sum256([]byte(session)), verifier: verifier, redirect: redirect, resource: f.resource, scopes: scopes,
		client: cl, issuer: f.meta.Issuer, namesSelf: f.meta.NamesSelf, tokenURL: f.meta.Token, revokeURL: f.meta.Revoke, expires: s.now().Add(pendingFor),
	}
	s.mu.Unlock()
	return SignInStart{Provider: f.meta.Issuer, URL: to.String()}, nil
}

// unfinished says whether the owner went to a provider and has not come back, however long ago.
func (s *Service) unfinished(id string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.pending {
		if p.server == id {
			return true
		}
	}
	return false
}

func (s *Service) waiting(id string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.pending {
		if p.server == id && s.now().Before(p.expires) {
			return true
		}
	}
	return false
}

// chooseClient follows the order of the MCP specification: the client the owner typed in, Popcan's own metadata
// document, dynamic registration, and else the owner is asked. retry is set when the owner went to the provider and
// never came back, which is how a provider that refuses a client looks from here.
func (s *Service) chooseClient(ctx context.Context, had oauthClient, m issuerMeta, origin, redirect string, loopback, retry bool, server *url.URL, private bool) (oauthClient, error) {
	if had.Kind == clientOwner {
		had.Issuer, had.Redirect = m.Issuer, redirect
		had.Method = methodNone
		if had.Secret != "" {
			had.Method = methodBasic
			if len(m.Methods) > 0 && !slices.Contains(m.Methods, methodBasic) {
				had.Method = methodPost
			}
		}
		return had, nil
	}
	if m.Document && (!retry || m.Register == "") && s.client.public(ctx, origin) {
		return oauthClient{Kind: clientDocument, ID: origin + DocumentPath, Method: methodNone, Issuer: m.Issuer, Redirect: redirect}, nil
	}
	if m.Register == "" {
		return oauthClient{}, problem(ProblemClient)
	}
	live := had.Expires == 0 || s.now().Add(pendingFor).Unix() < had.Expires
	if had.Kind == clientDynamic && had.Issuer == m.Issuer && had.Redirect == redirect && live && !retry {
		return had, nil
	}
	return s.client.register(ctx, m, redirect, loopback, server, private)
}

func (s *Service) take(state, session string) (pending, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pending[state]
	if !ok || session == "" || p.session != sha256.Sum256([]byte(session)) {
		return pending{}, false
	}
	delete(s.pending, state)
	return p, s.now().Before(p.expires)
}

// FinishSignIn takes what the provider sent the owner's browser back with.
func (s *Service) FinishSignIn(ctx context.Context, session string, in SignInAnswer) (ExternalServer, error) {
	p, ok := s.take(in.State, session)
	if !ok {
		return ExternalServer{}, problem(ProblemState)
	}
	if in.Issuer != p.issuer && (in.Issuer != "" || p.namesSelf) {
		return ExternalServer{}, problem(ProblemMixUp)
	}
	switch in.Error {
	case "":
	case "access_denied":
		return ExternalServer{}, problem(ProblemDenied)
	case "invalid_client", "unauthorized_client", "incorrect_client_credentials":
		return ExternalServer{}, s.badClient(ctx, p)
	default:
		return ExternalServer{}, problem(ProblemRefused)
	}
	if !visible(in.Code, maxCode) {
		return ExternalServer{}, problem(ProblemRefused)
	}
	first, err := s.redeem(ctx, p, in.Code)
	if err != nil {
		return ExternalServer{}, err
	}
	_ = s.check(ctx, p.server, first)
	return s.Get(ctx, p.server)
}

func (s *Service) badClient(ctx context.Context, p pending) error {
	if release, err := s.hold(ctx, p.server); err == nil {
		defer release()
		if o, err := s.signInRow(ctx, p.server); err == nil && o.ClientKind == clientDynamic && o.ClientID == p.client.ID {
			clearClient(&o)
			_ = s.putRow(ctx, o)
		}
	}
	return problem(ProblemClient)
}

func (s *Service) redeem(ctx context.Context, p pending, code string) (first bool, err error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), signInTimeout)
	defer cancel()
	r, err := s.oauthServer(ctx, p.server)
	if err != nil {
		return false, err
	}
	server, err := url.Parse(r.Url)
	if err != nil {
		return false, ErrURL
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {p.redirect}, "code_verifier": {p.verifier}, "resource": {p.resource}}
	t, err := s.client.tokens(ctx, p.tokenURL, p.client, form, server, r.Private != 0)
	if no, ok := errors.AsType[*denied](err); ok {
		if no.badClient() {
			return false, s.badClient(ctx, p)
		}
		return false, problem(ProblemRefused)
	}
	if err != nil {
		return false, err
	}
	release, err := s.hold(ctx, p.server)
	if err != nil {
		return false, err
	}
	defer release()
	env := envelope{Access: t.Access, Refresh: t.Refresh, Secret: p.client.Secret}
	var row, former db.McpServerOauth
	var gone envelope
	keep := func() error {
		if r, err = s.oauthServer(ctx, p.server); err != nil {
			return err
		}
		o, err := s.signInRow(ctx, p.server)
		if err != nil {
			return err
		}
		if (o.ClientKind == clientOwner) != (p.client.Kind == clientOwner) || o.ClientKind == clientOwner && o.ClientID != p.client.ID {
			return problem(ProblemState)
		}
		had, err := s.openEnvelope(ctx, r)
		if err != nil {
			return err
		}
		if o.ClientKind == clientOwner && had.Secret != p.client.Secret {
			return problem(ProblemState)
		}
		wiped := o.State == SignInOK && had.Access == ""
		former = o
		env, gone = s.replace(o, had, env, o.ClientID == p.client.ID && sameIssuer(o.Issuer, p.issuer))
		left := o.LeftAt
		if wiped || gone.live() {
			left = joinHosts(left, hostOf(o, r))
		}
		if wiped {
			former.LeftAt = left
		}
		if err := s.sealEnvelope(ctx, r, env); err != nil {
			return err
		}
		granted := t.Scopes
		if len(granted) == 0 {
			granted = p.scopes
		}
		row = db.McpServerOauth{
			ServerID: r.ID, State: SignInOK, ClientKind: p.client.Kind, ClientID: p.client.ID, ClientMethod: p.client.Method, ClientIssuer: p.client.Issuer,
			ClientRedirect: p.client.Redirect, ClientExpires: p.client.Expires, Issuer: p.issuer, TokenUrl: p.tokenURL, RevokeUrl: p.revokeURL,
			Resource: p.resource, Scope: strings.Join(granted, " "), ExpiresAt: s.until(t.Lifetime), LeftAt: left,
		}
		return s.putRow(ctx, row)
	}
	if err := keep(); err != nil {
		s.client.revoke(ctx, p.revokeURL, p.client, envelope{Access: t.Access, Refresh: t.Refresh}, server, r.Private != 0)
		return false, err
	}
	if gone.live() && s.takeBack(ctx, r, former, gone) {
		row.LeftAt = former.LeftAt
		_ = s.putRow(ctx, row)
	}
	s.mu.Lock()
	maps.DeleteFunc(s.vain, func(t toolOf, _ time.Time) bool { return t.server == p.server })
	s.mu.Unlock()
	tools, err := s.q.ListMCPServerTools(ctx, r.ID)
	return err == nil && r.CheckedAt == 0 && len(tools) == 0, nil
}

// replace puts next in the place of had. The same client's earlier tokens stay in Former until the sign-in ends, as
// far as the entry has room; gone is what has to be revoked now.
func (s *Service) replace(o db.McpServerOauth, had, next envelope, same bool) (kept, gone envelope) {
	if s.expired(o) {
		had.Access = ""
	}
	if !same {
		return next, had
	}
	next.Former = slices.Clone(had.Former)
	old := had.Refresh
	if old == "" {
		old = had.Access
	}
	if old != "" {
		next.Former = append(next.Former, old)
	}
	next.Former = slices.DeleteFunc(next.Former, func(t string) bool { return t == next.Refresh || t == next.Access })
	gone.Secret = had.Secret
	for len(next.Former) > 0 {
		b, err := json.Marshal(next)
		if err == nil && len(b) <= maxEnvelope && len(next.Former) <= maxFormer {
			break
		}
		gone.Former = append(gone.Former, next.Former[0])
		next.Former = next.Former[1:]
	}
	return next, gone
}

// SetClient takes the client ID the owner got from the provider; an empty one goes back to registering by itself.
// The present sign-in was made for another client, so it ends.
func (s *Service) SetClient(ctx context.Context, id, clientID, secret string) (ExternalServer, error) {
	clientID, secret = strings.TrimSpace(clientID), strings.TrimSpace(secret)
	if !validClient(clientID, secret) {
		return ExternalServer{}, ErrInvalid
	}
	if err := s.setClient(ctx, id, clientID, secret); err != nil {
		return ExternalServer{}, err
	}
	return s.Get(ctx, id)
}

func validClient(id, secret string) bool {
	if id == "" {
		return secret == ""
	}
	return visible(id, maxClientID) && (secret == "" || visible(secret, maxClientKey))
}

func (s *Service) setClient(ctx context.Context, id, clientID, secret string) error {
	release, err := s.hold(ctx, id)
	if err != nil {
		return err
	}
	defer release()
	r, err := s.oauthServer(ctx, id)
	if err != nil {
		return err
	}
	s.forget(id)
	o := db.McpServerOauth{ServerID: id, State: SignInNew}
	if clientID != "" {
		o.ClientKind, o.ClientID, o.ClientMethod = clientOwner, clientID, methodNone
		if secret != "" {
			o.ClientMethod = methodBasic
		}
	}
	end, err := s.ending(ctx, r)
	if err != nil {
		return err
	}
	if err := s.sealEnvelope(ctx, r, envelope{Secret: secret}); err != nil {
		return err
	}
	_ = s.q.SetMCPServerCheck(ctx, db.SetMCPServerCheckParams{CheckedAt: r.CheckedAt, Error: errCode(ErrSignIn), ID: id})
	if err := s.putRow(ctx, o); err != nil {
		return err
	}
	if o.LeftAt = end(); o.LeftAt != "" {
		return s.putRow(ctx, o)
	}
	return nil
}

// ending reads r's sign-in and answers how to take it back, to be called once Popcan forgot it. That names the
// providers where this sign-in or an earlier one may still be good.
func (s *Service) ending(ctx context.Context, r db.McpServer) (func() string, error) {
	o, err := s.signInRow(ctx, r.ID)
	if err != nil {
		return nil, err
	}
	e, err := s.openEnvelope(ctx, r)
	if err != nil {
		return nil, err
	}
	return func() string {
		wiped := o.State == SignInOK && e.Access == ""
		if s.takeBack(ctx, r, o, e) && !wiped {
			return o.LeftAt
		}
		return joinHosts(o.LeftAt, hostOf(o, r))
	}, nil
}

func (s *Service) forget(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, p := range s.pending {
		if p.server == id {
			delete(s.pending, k)
		}
	}
	maps.DeleteFunc(s.vain, func(t toolOf, _ time.Time) bool { return t.server == id })
}

func (s *Service) signInOf(ctx context.Context, r db.McpServer) (*ServerSignIn, error) {
	if r.Auth != AuthOAuth {
		return nil, nil //nolint:nilnil // a server without OAuth has no sign-in, which is no error
	}
	o, err := s.signInRow(ctx, r.ID)
	if err != nil {
		return nil, err
	}
	out := &ServerSignIn{State: o.State, Waiting: s.waiting(r.ID)}
	if o.State == SignInOK && o.Wanted != "" {
		out.State = SignInScope
	}
	if u, err := url.Parse(o.Issuer); err == nil {
		out.Provider = u.Host
	}
	if o.ClientKind == clientOwner {
		out.ClientID = o.ClientID
		out.HasSecret = o.ClientMethod != methodNone
	}
	return out, nil
}

// ClientDocument describes Popcan to a provider that reads clients from an address. It exists only while a server's
// sign-in uses it.
func (s *Service) ClientDocument(ctx context.Context, origin string) ([]byte, bool) {
	redirect, _, err := RedirectFor(origin)
	if err != nil || !strings.HasPrefix(origin, "https://") {
		return nil, false
	}
	id := origin + DocumentPath
	if !s.documentUsed(ctx, id) {
		return nil, false
	}
	m := describe(redirect, methodNone, "web")
	m.ClientID = id
	b, err := json.Marshal(m)
	return b, err == nil
}

func (s *Service) documentUsed(ctx context.Context, id string) bool {
	s.mu.RLock()
	for _, p := range s.pending {
		if p.client.Kind == clientDocument && p.client.ID == id && s.now().Before(p.expires) {
			s.mu.RUnlock()
			return true
		}
	}
	s.mu.RUnlock()
	rows, err := s.q.ListMCPServerOAuth(ctx)
	return err == nil && slices.ContainsFunc(rows, func(o db.McpServerOauth) bool { return o.ClientKind == clientDocument && o.ClientID == id })
}
