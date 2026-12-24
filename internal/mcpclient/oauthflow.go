package mcpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	// CallbackPath is the panel's page a provider sends the owner back to; DocumentPath describes Popcan to providers.
	CallbackPath = "/oauth/mcp"
	DocumentPath = "/oauth/mcp-client.json"

	signInTimeout = 30 * time.Second
	revokeTimeout = 8 * time.Second
)

const (
	ProblemPanel         = "panel-address"
	ProblemMetadata      = "metadata"
	ProblemIssuer        = "issuer"
	ProblemPKCE          = "pkce"
	ProblemClient        = "client"
	ProblemRegister      = "register"
	ProblemRedirect      = "redirect"
	ProblemIssuerChanged = "issuer-changed"
	ProblemState         = "state"
	ProblemMixUp         = "mix-up"
	ProblemDenied        = "denied"
	ProblemRefused       = "refused"
)

var problemWords = map[string]string{
	ProblemPanel:         "a provider sends you back only to https or to localhost; open the panel there",
	ProblemMetadata:      "the MCP server does not say where to sign in",
	ProblemIssuer:        "the sign-in service speaks for another one",
	ProblemPKCE:          "the sign-in service does not offer PKCE with S256",
	ProblemClient:        "the sign-in service needs a client ID you get there",
	ProblemRegister:      "the sign-in service refused to register Popcan",
	ProblemRedirect:      "the sign-in service refused the panel's address",
	ProblemIssuerChanged: "the MCP server uses another sign-in service than the client ID was made for",
	ProblemState:         "this sign-in is unknown, used or too old; start again",
	ProblemMixUp:         "the answer came from another sign-in service",
	ProblemDenied:        "the sign-in was declined",
	ProblemRefused:       "the sign-in service refused",
}

// SignInError is why a sign-in did not work, as a code the panel has words for.
type SignInError struct{ Code string }

func (e *SignInError) Error() string { return "mcpclient: " + problemWords[e.Code] }

func problem(code string) error { return &SignInError{Code: code} }

// checkFetch takes an address that came out of metadata. Only a private server's own origin gets what the server
// itself gets; every other address must be public and https.
func checkFetch(raw string, server *url.URL, private bool) (own bool, err error) {
	u, err := url.Parse(raw)
	if err != nil {
		return false, ErrURL
	}
	own = private && sameOrigin(u, server)
	_, err = checkURL(raw, own, maxOAuthURL)
	return own, err
}

type answer struct {
	status int
	body   []byte
}

func (c *Client) exchange(ctx context.Context, req *http.Request, own bool, most int64) (answer, error) {
	hc, cp := c.http(Endpoint{Private: own}, most)
	defer hc.CloseIdleConnections()
	req.Header.Set("Accept", "application/json")
	res, err := hc.Do(req)
	if err != nil {
		return answer{}, session{cp: cp}.failure(ctx, err)
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return answer{}, session{cp: cp}.failure(ctx, err)
	}
	return answer{status: res.StatusCode, body: b}, nil
}

func (c *Client) document(ctx context.Context, raw string, server *url.URL, private bool) (answer, error) {
	own, err := checkFetch(raw, server, private)
	if err != nil {
		return answer{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return answer{}, ErrURL
	}
	return c.exchange(ctx, req, own, maxMetadata)
}

func (c *Client) resource(ctx context.Context, server *url.URL, private bool, ch Challenge) (resourceMeta, error) {
	at := []string{ch.Metadata}
	if ch.Metadata == "" {
		at = slices.Compact([]string{wellKnown(server, resourceDocument, true), wellKnown(server, resourceDocument, false)})
	}
	for _, raw := range at {
		a, err := c.document(ctx, raw, server, private)
		if err != nil {
			return resourceMeta{}, err
		}
		if a.status >= 500 {
			return resourceMeta{}, ErrReach
		}
		if a.status != http.StatusOK {
			continue
		}
		if m, err := decodeResource(a.body); err == nil && covers(m.Resource, server, raw) {
			return m, nil
		}
	}
	return resourceMeta{}, problem(ProblemMetadata)
}

func issuerDocuments(u *url.URL) []string {
	const oauth, oidc = "oauth-authorization-server", "openid-configuration"
	if strings.Trim(u.EscapedPath(), "/") == "" {
		return []string{wellKnown(u, oauth, false), wellKnown(u, oidc, false)}
	}
	return []string{
		wellKnown(u, oauth, true), wellKnown(u, oidc, true),
		u.Scheme + "://" + u.Host + strings.TrimSuffix(u.EscapedPath(), "/") + "/.well-known/" + oidc,
	}
}

func (c *Client) issuer(ctx context.Context, issuer string, server *url.URL, private bool) (issuerMeta, error) {
	u, err := url.Parse(issuer)
	if err != nil || u.RawQuery != "" {
		return issuerMeta{}, problem(ProblemMetadata)
	}
	if _, err := checkFetch(issuer, server, private); err != nil {
		return issuerMeta{}, err
	}
	why := problem(ProblemMetadata)
	for _, raw := range issuerDocuments(u) {
		a, err := c.document(ctx, raw, server, private)
		if err != nil {
			return issuerMeta{}, err
		}
		if a.status >= 500 {
			return issuerMeta{}, ErrReach
		}
		if a.status != http.StatusOK {
			continue
		}
		m, err := decodeIssuer(a.body, issuer)
		if err != nil {
			if e, ok := errors.AsType[*SignInError](err); ok && e.Code != ProblemMetadata {
				why = err
			}
			continue
		}
		for _, to := range []string{m.Authorize, m.Token, m.Register, m.Revoke} {
			if to == "" {
				continue
			}
			if _, err := checkFetch(to, server, private); err != nil {
				return issuerMeta{}, err
			}
		}
		return m, nil
	}
	return issuerMeta{}, why
}

type found struct {
	resource string
	scopes   []string
	meta     issuerMeta
}

// discover asks the MCP server without a token where to sign in, and reads what it points to. With only set, no
// other authorization server is taken.
func (c *Client) discover(ctx context.Context, e Endpoint, only string) (found, error) {
	server, err := url.Parse(e.URL)
	if err != nil {
		return found{}, ErrURL
	}
	var ch Challenge
	_, err = c.List(ctx, Endpoint{URL: e.URL, Private: e.Private})
	if no, ok := errors.AsType[*refusal](err); ok {
		ch = no.challenge
	} else if errors.Is(err, ErrAddress) || errors.Is(err, ErrURL) || errors.Is(err, ErrTimeout) {
		return found{}, err
	}
	res, err := c.resource(ctx, server, e.Private, ch)
	if err != nil {
		return found{}, err
	}
	if only != "" {
		i := slices.IndexFunc(res.Issuers, func(s string) bool { return sameIssuer(s, only) })
		if i < 0 {
			return found{}, problem(ProblemIssuerChanged)
		}
		res.Issuers = res.Issuers[i : i+1]
	}
	out := found{resource: res.Resource, scopes: ch.Scopes}
	if len(out.scopes) == 0 {
		out.scopes = res.Scopes
	}
	var first error
	for _, s := range res.Issuers {
		m, err := c.issuer(ctx, s, server, e.Private)
		if err == nil {
			out.meta = m
			return out, nil
		}
		if first == nil {
			first = err
		}
	}
	return found{}, first
}

type oauthClient struct {
	Kind     string
	ID       string
	Secret   string
	Method   string
	Issuer   string
	Redirect string
	Expires  int64
}

type clientMetadata struct {
	ClientID      string   `json:"client_id,omitempty"`
	ClientName    string   `json:"client_name"`
	RedirectURIs  []string `json:"redirect_uris"`
	GrantTypes    []string `json:"grant_types"`
	ResponseTypes []string `json:"response_types"`
	Method        string   `json:"token_endpoint_auth_method"`
	Application   string   `json:"application_type"`
}

func describe(redirect, method, application string) clientMetadata {
	return clientMetadata{
		ClientName: "Popcan", RedirectURIs: []string{redirect}, GrantTypes: []string{"authorization_code", "refresh_token"},
		ResponseTypes: []string{"code"}, Method: method, Application: application,
	}
}

func (c *Client) register(ctx context.Context, m issuerMeta, redirect string, loopback bool, server *url.URL, private bool) (oauthClient, error) {
	own, err := checkFetch(m.Register, server, private)
	if err != nil {
		return oauthClient{}, err
	}
	method := methodNone
	if len(m.Methods) > 0 && !slices.Contains(m.Methods, methodNone) {
		method = methodBasic
		if !slices.Contains(m.Methods, methodBasic) {
			method = methodPost
		}
	}
	application := "web"
	if loopback {
		application = "native"
	}
	b, err := json.Marshal(describe(redirect, method, application))
	if err != nil {
		return oauthClient{}, ErrStorage
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.Register, bytes.NewReader(b))
	if err != nil {
		return oauthClient{}, ErrURL
	}
	req.Header.Set("Content-Type", "application/json")
	a, err := c.exchange(ctx, req, own, maxMetadata)
	switch {
	case err != nil:
		return oauthClient{}, err
	case a.status >= 500 || a.status == http.StatusTooManyRequests:
		return oauthClient{}, ErrReach
	case a.status != http.StatusCreated && a.status != http.StatusOK:
		if decodeRefusal(a.body) == "invalid_redirect_uri" {
			return oauthClient{}, problem(ProblemRedirect)
		}
		return oauthClient{}, problem(ProblemRegister)
	}
	r, err := decodeRegistration(a.body)
	if err != nil {
		return oauthClient{}, err
	}
	return oauthClient{Kind: clientDynamic, ID: r.ID, Secret: r.Secret, Method: r.Method, Issuer: m.Issuer, Redirect: redirect, Expires: r.Expires}, nil
}

// denied is an OAuth error answer of a token endpoint.
type denied struct{ code string }

func (d *denied) Error() string { return "mcpclient: the sign-in service refused" }

func (c *Client) form(ctx context.Context, to string, cl oauthClient, form url.Values, server *url.URL, private bool) (answer, error) {
	own, err := checkFetch(to, server, private)
	if err != nil {
		return answer{}, err
	}
	if cl.Method != methodBasic {
		form.Set("client_id", cl.ID)
		if cl.Method == methodPost {
			form.Set("client_secret", cl.Secret)
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, to, strings.NewReader(form.Encode()))
	if err != nil {
		return answer{}, ErrURL
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cl.Method == methodBasic {
		req.SetBasicAuth(url.QueryEscape(cl.ID), url.QueryEscape(cl.Secret))
	}
	return c.exchange(ctx, req, own, maxTokenAnswer)
}

func (c *Client) tokens(ctx context.Context, to string, cl oauthClient, form url.Values, server *url.URL, private bool) (tokens, error) {
	a, err := c.form(ctx, to, cl, form, server, private)
	if err != nil {
		return tokens{}, err
	}
	code := decodeRefusal(a.body)
	if a.status == http.StatusOK {
		t, err := decodeTokens(a.body)
		if err == nil || code == "" {
			return t, err
		}
	}
	// Some providers answer a refusal with 200.
	if slices.Contains([]int{http.StatusOK, http.StatusBadRequest, http.StatusUnauthorized}, a.status) && code != "" &&
		!slices.Contains([]string{"temporarily_unavailable", "server_error", "slow_down"}, code) {
		return tokens{}, &denied{code: code}
	}
	return tokens{}, ErrReach
}

// revoke says whether the provider took back every token it was given.
func (c *Client) revoke(ctx context.Context, to string, cl oauthClient, e envelope, server *url.URL, private bool) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), revokeTimeout)
	defer cancel()
	ok := to != ""
	all := [][2]string{{e.Refresh, "refresh_token"}, {e.Access, "access_token"}}
	for _, t := range e.Former {
		all = append(all, [2]string{t, ""})
	}
	for _, t := range all {
		if to == "" || t[0] == "" {
			continue
		}
		form := url.Values{"token": {t[0]}}
		if t[1] != "" {
			form.Set("token_type_hint", t[1])
		}
		a, err := c.form(ctx, to, cl, form, server, private)
		ok = ok && err == nil && a.status == http.StatusOK
	}
	return ok
}

var hostName = regexp.MustCompile(`^(?:[A-Za-z0-9](?:[A-Za-z0-9.-]{0,251}[A-Za-z0-9])?|\[[0-9A-Fa-f:.]{2,45}\])(?::[0-9]{1,5})?$`)

// RedirectFor is the address a provider sends the owner back to: the one the panel is open at, since only there the
// browser has the owner's session. OAuth 2.1 takes https, or http on this very machine.
func RedirectFor(origin string) (redirect string, loopback bool, err error) {
	u, err := url.Parse(origin)
	if err != nil || !hostName.MatchString(u.Host) || origin != u.Scheme+"://"+u.Host {
		return "", false, problem(ProblemPanel)
	}
	host := u.Hostname()
	loopback = strings.EqualFold(host, "localhost")
	if a, err := netip.ParseAddr(host); err == nil {
		loopback = a.IsLoopback()
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !loopback) {
		return "", false, problem(ProblemPanel)
	}
	return origin + CallbackPath, loopback, nil
}

// public says whether providers on the internet can probably read this address: a name with public addresses only.
func (c *Client) public(ctx context.Context, origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" {
		return false
	}
	if _, err := netip.ParseAddr(u.Hostname()); err == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	all, err := c.resolve(ctx, u.Hostname())
	return err == nil && len(all) > 0 && !slices.ContainsFunc(all, func(a netip.Addr) bool { return !Allowed(a, false) })
}
