package mcpclient

import (
	"encoding/json"
	"math"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

const (
	maxChallenge   = 8 << 10
	maxOAuthURL    = 2048
	maxMetadata    = 256 << 10
	maxTokenAnswer = 64 << 10
	maxScopes      = 64
	maxScopeBytes  = 2 << 10
	maxIssuers     = 4
	maxAccess      = 8 << 10
	maxRefresh     = 4 << 10
	maxClientID    = 1 << 10
	maxClientKey   = 2 << 10
	maxLifetime    = 366 * 24 * 3600

	methodNone  = "none"
	methodPost  = "client_secret_post"
	methodBasic = "client_secret_basic"
)

// Challenge is what a refused request says about signing in.
type Challenge struct {
	Metadata string
	Error    string
	Scopes   []string
}

func ParseChallenge(headers []string) Challenge {
	size := 0
	for _, h := range headers {
		size += len(h)
	}
	if size > maxChallenge {
		return Challenge{}
	}
	all, err := oauthex.ParseWWWAuthenticate(headers)
	if err != nil {
		return Challenge{}
	}
	for _, c := range all {
		if c.Scheme != "bearer" {
			continue
		}
		out := Challenge{Metadata: c.Params["resource_metadata"], Scopes: cleanScopes(strings.Fields(c.Params["scope"]))}
		if e := c.Params["error"]; validCode(e) {
			out.Error = e
		}
		if len(out.Metadata) > maxOAuthURL {
			return Challenge{}
		}
		return out
	}
	return Challenge{}
}

func validCode(s string) bool {
	return s != "" && len(s) <= 64 && !strings.ContainsFunc(s, func(r rune) bool { return r != '_' && (r < 'a' || r > 'z') })
}

func visible(s string, most int) bool {
	return s != "" && len(s) <= most && !strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r > '~' })
}

func validScope(s string) bool {
	return visible(s, 256) && !strings.ContainsAny(s, `"\`)
}

func cleanScopes(in []string) []string {
	var out []string
	size := 0
	for _, s := range in {
		if !validScope(s) || slices.Contains(out, s) {
			continue
		}
		size += len(s) + 1
		if len(out) == maxScopes || size > maxScopeBytes {
			break
		}
		out = append(out, s)
	}
	return out
}

func joinScopes(sets ...[]string) []string { return cleanScopes(slices.Concat(sets...)) }

type resourceMeta struct {
	Resource string
	Issuers  []string
	Scopes   []string
}

func decodeResource(raw []byte) (resourceMeta, error) {
	var in struct {
		Resource string   `json:"resource"`
		Servers  []string `json:"authorization_servers"`
		Scopes   []string `json:"scopes_supported"`
	}
	if len(raw) > maxMetadata || json.Unmarshal(raw, &in) != nil || !visible(in.Resource, maxOAuthURL) {
		return resourceMeta{}, problem(ProblemMetadata)
	}
	out := resourceMeta{Resource: in.Resource, Scopes: cleanScopes(in.Scopes)}
	for _, s := range in.Servers {
		if visible(s, maxOAuthURL) && len(out.Issuers) < maxIssuers {
			out.Issuers = append(out.Issuers, s)
		}
	}
	if len(out.Issuers) == 0 {
		return resourceMeta{}, problem(ProblemMetadata)
	}
	return out, nil
}

type issuerMeta struct {
	Issuer    string
	Authorize string
	Token     string
	Register  string
	Revoke    string
	Methods   []string
	Scopes    []string
	Document  bool
	NamesSelf bool
}

func sameIssuer(a, b string) bool { return strings.TrimSuffix(a, "/") == strings.TrimSuffix(b, "/") }

// decodeIssuer takes the metadata of an authorization server only when it speaks for issuer and offers PKCE with S256.
func decodeIssuer(raw []byte, issuer string) (issuerMeta, error) {
	var in struct {
		Issuer    string   `json:"issuer"`
		Authorize string   `json:"authorization_endpoint"`
		Token     string   `json:"token_endpoint"`
		Register  string   `json:"registration_endpoint"`
		Revoke    string   `json:"revocation_endpoint"`
		Methods   []string `json:"token_endpoint_auth_methods_supported"`
		Scopes    []string `json:"scopes_supported"`
		PKCE      []string `json:"code_challenge_methods_supported"`
		Document  bool     `json:"client_id_metadata_document_supported"`
		NamesSelf bool     `json:"authorization_response_iss_parameter_supported"`
	}
	if len(raw) > maxMetadata || json.Unmarshal(raw, &in) != nil || !visible(in.Issuer, maxOAuthURL) {
		return issuerMeta{}, problem(ProblemMetadata)
	}
	if !sameIssuer(in.Issuer, issuer) {
		return issuerMeta{}, problem(ProblemIssuer)
	}
	if !visible(in.Authorize, maxOAuthURL) || !visible(in.Token, maxOAuthURL) || len(in.Register) > maxOAuthURL || len(in.Revoke) > maxOAuthURL {
		return issuerMeta{}, problem(ProblemMetadata)
	}
	if !slices.Contains(in.PKCE, "S256") {
		return issuerMeta{}, problem(ProblemPKCE)
	}
	return issuerMeta{
		Issuer: in.Issuer, Authorize: in.Authorize, Token: in.Token, Register: in.Register, Revoke: in.Revoke,
		Methods: in.Methods, Scopes: in.Scopes, Document: in.Document, NamesSelf: in.NamesSelf,
	}, nil
}

type registration struct {
	ID      string
	Secret  string
	Method  string
	Expires int64
}

func decodeRegistration(raw []byte) (registration, error) {
	var in struct {
		ID      string  `json:"client_id"`
		Secret  string  `json:"client_secret"`
		Method  string  `json:"token_endpoint_auth_method"`
		Expires float64 `json:"client_secret_expires_at"`
	}
	if len(raw) > maxMetadata || json.Unmarshal(raw, &in) != nil || !visible(in.ID, maxClientID) || in.Secret != "" && !visible(in.Secret, maxClientKey) {
		return registration{}, problem(ProblemRegister)
	}
	out := registration{ID: in.ID, Secret: in.Secret, Method: in.Method}
	if in.Expires > 0 && in.Expires < math.MaxInt32*1000 {
		out.Expires = int64(in.Expires)
	}
	if out.Method == "" {
		out.Method = methodBasic
	}
	if out.Secret == "" {
		out.Method = methodNone
	}
	if out.Method == methodNone {
		out.Secret, out.Expires = "", 0
	}
	if !slices.Contains([]string{methodNone, methodPost, methodBasic}, out.Method) {
		return registration{}, problem(ProblemRegister)
	}
	return out, nil
}

type tokens struct {
	Access   string
	Refresh  string
	Scopes   []string
	Lifetime int64
}

func decodeTokens(raw []byte) (tokens, error) {
	var in struct {
		Access  string          `json:"access_token"`
		Type    string          `json:"token_type"`
		Refresh string          `json:"refresh_token"`
		Scope   string          `json:"scope"`
		Expires json.RawMessage `json:"expires_in"`
	}
	if len(raw) > maxTokenAnswer || json.Unmarshal(raw, &in) != nil || !strings.EqualFold(in.Type, "bearer") ||
		!visible(in.Access, maxAccess) || in.Refresh != "" && !visible(in.Refresh, maxRefresh) {
		return tokens{}, ErrAnswer
	}
	out := tokens{Access: in.Access, Refresh: in.Refresh, Scopes: cleanScopes(strings.Fields(in.Scope))}
	if f, err := strconv.ParseFloat(strings.Trim(string(in.Expires), `"`), 64); err == nil && f > 0 {
		out.Lifetime = int64(min(max(f, 1), maxLifetime))
	}
	return out, nil
}

// decodeRefusal is the code of an OAuth error answer, or nothing. What the provider wrote beside it is never kept.
func decodeRefusal(raw []byte) string {
	var in struct {
		Error string `json:"error"`
	}
	if len(raw) > maxTokenAnswer || json.Unmarshal(raw, &in) != nil || !validCode(in.Error) {
		return ""
	}
	return in.Error
}

func port(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}

func sameOrigin(a, b *url.URL) bool {
	return a.Scheme == b.Scheme && strings.EqualFold(a.Hostname(), b.Hostname()) && port(a) == port(b)
}

func wellKnown(u *url.URL, name string, withPath bool) string {
	p := ""
	if withPath {
		p = strings.TrimSuffix(u.EscapedPath(), "/")
	}
	return u.Scheme + "://" + u.Host + "/.well-known/" + name + p
}

const resourceDocument = "oauth-protected-resource"

// covers says whether metadata read from at may speak for server: its resource is the server's own address, or a
// parent of it on the same origin that the document of that very parent describes (RFC 9728, section 3.3).
func covers(resource string, server *url.URL, at string) bool {
	r, err := url.Parse(resource)
	if err != nil || r.User != nil || r.Fragment != "" || r.Opaque != "" || !sameOrigin(r, server) {
		return false
	}
	rp, sp := strings.TrimSuffix(r.EscapedPath(), "/"), strings.TrimSuffix(server.EscapedPath(), "/")
	if rp != "" && path.Clean(rp) != rp || sp != "" && path.Clean(sp) != sp {
		return false
	}
	if rp == sp {
		return r.RawQuery == "" || r.RawQuery == server.RawQuery
	}
	a, err := url.Parse(at)
	if err != nil || r.RawQuery != "" || !strings.HasPrefix(sp, rp+"/") {
		return false
	}
	return sameOrigin(a, server) && a.RawQuery == "" && a.EscapedPath() == "/.well-known/"+resourceDocument+rp
}
