package oidc

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	maxForm = 16 << 10
	// AskPath and OutPath lie at the app's own address, not at the issuer.
	AskPath = "/.popcan/signin"
	OutPath = "/.popcan/out"
)

func (p *Provider) routes() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /.well-known/openid-configuration", p.document)
	m.HandleFunc("GET /keys", p.keyList)
	m.HandleFunc("POST /token", p.token)
	m.HandleFunc("GET /userinfo", p.userinfo)
	m.HandleFunc("POST /userinfo", p.userinfo)
	return m
}

func appOf(r *http.Request) string {
	app, _ := r.Context().Value(appKey{}).(string)
	return app
}

func answer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func refuse(w http.ResponseWriter, status int, code string) {
	answer(w, status, map[string]string{"error": code})
}

func (p *Provider) broken(w http.ResponseWriter, r *http.Request, err error) {
	p.o.Log.Warn("a server app got no answer about who is there", "app", appOf(r), "error", err)
	w.Header().Set("Retry-After", "10")
	refuse(w, http.StatusServiceUnavailable, "temporarily_unavailable")
}

// document names the address the app has at this moment.
func (p *Provider) document(w http.ResponseWriter, r *http.Request) {
	place, err := p.o.Apps.SignInOf(r.Context(), appOf(r))
	switch {
	case errors.Is(err, ErrOff):
		refuse(w, http.StatusNotFound, "not_found")
		return
	case err != nil:
		p.broken(w, r, err)
		return
	case place.Address == "":
		p.broken(w, r, errors.New("the app has no address"))
		return
	}
	answer(w, http.StatusOK, map[string]any{
		"issuer":                                Issuer,
		"authorization_endpoint":                place.Address + AskPath,
		"token_endpoint":                        Issuer + "/token",
		"userinfo_endpoint":                     Issuer + "/userinfo",
		"jwks_uri":                              Issuer + "/keys",
		"end_session_endpoint":                  place.Address + OutPath,
		"scopes_supported":                      []string{"openid", "profile", "email"},
		"response_types_supported":              []string{"code"},
		"response_modes_supported":              []string{"query"},
		"grant_types_supported":                 []string{"authorization_code"},
		"subject_types_supported":               []string{"pairwise"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"},
		"code_challenge_methods_supported":      []string{"S256"},
		"claims_supported":                      []string{"sub", "iss", "aud", "exp", "iat", "auth_time", "nonce", "at_hash", "name", "preferred_username", "uid", "email", "email_verified", "updated_at"},
		"request_uri_parameter_supported":       false,
	})
}

func (p *Provider) keyList(w http.ResponseWriter, r *http.Request) {
	k, err := p.keys(r.Context())
	if err != nil {
		p.broken(w, r, err)
		return
	}
	n, e := publicParts(&k.sign.PublicKey)
	answer(w, http.StatusOK, map[string]any{"keys": []map[string]string{{"kty": "RSA", "use": "sig", "alg": "RS256", "kid": k.id, "n": n, "e": e}}})
}

func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// client says whether the app knows its secret. basic: it said so in the head.
func client(r *http.Request, app, secret string) (ok, basic bool) {
	id, idOnce := one(r.PostForm, "client_id")
	word, wordOnce := one(r.PostForm, "client_secret")
	name, pass, basic := r.BasicAuth()
	if !idOnce || !wordOnce {
		return false, basic
	}
	if !basic {
		return id == app && same(word, secret), false
	}
	name, badName := url.QueryUnescape(name)
	pass, badPass := url.QueryUnescape(pass)
	return badName == nil && badPass == nil && name == app && (id == "" || id == app) && word == "" && same(pass, secret), true
}

func (p *Provider) token(w http.ResponseWriter, r *http.Request) {
	ctx, app := r.Context(), appOf(r)
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
	if kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || kind != "application/x-www-form-urlencoded" || r.ParseForm() != nil {
		refuse(w, http.StatusBadRequest, "invalid_request")
		return
	}
	k, err := p.keys(ctx)
	if err != nil {
		p.broken(w, r, err)
		return
	}
	if ok, basic := client(r, app, k.secret(app)); !ok {
		if basic {
			w.Header().Set("WWW-Authenticate", `Basic realm="popcan"`)
		}
		refuse(w, http.StatusUnauthorized, "invalid_client")
		return
	}
	words := map[string]string{}
	for _, name := range []string{"grant_type", "code", "redirect_uri", "code_verifier"} {
		word, ok := one(r.PostForm, name)
		if !ok {
			refuse(w, http.StatusBadRequest, "invalid_request")
			return
		}
		words[name] = word
	}
	if words["grant_type"] != "authorization_code" {
		refuse(w, http.StatusBadRequest, "unsupported_grant_type")
		return
	}
	now := p.o.Now()
	g, ok := p.grants.code(words["code"], app, now)
	if !ok || g.back != words["redirect_uri"] || !g.proved(words["code_verifier"]) {
		refuse(w, http.StatusBadRequest, "invalid_grant")
		return
	}
	if err := p.still(ctx, g); err != nil {
		if refusal(err) {
			refuse(w, http.StatusBadRequest, "invalid_grant")
			return
		}
		p.broken(w, r, err)
		return
	}
	access := rand.Text()
	id, err := k.idToken(g, access, now)
	if err != nil {
		p.broken(w, r, err)
		return
	}
	if !p.grants.spend(words["code"], access, now) {
		refuse(w, http.StatusBadRequest, "invalid_grant")
		return
	}
	answer(w, http.StatusOK, map[string]any{"access_token": access, "token_type": "Bearer", "expires_in": int(tokenLife.Seconds()), "id_token": id})
}

// proved: a verifier without a challenge is wrong too, somebody took the challenge out of the question then.
func (g grant) proved(verifier string) bool {
	if g.challenge == "" {
		return verifier == ""
	}
	sum := sha256.Sum256([]byte(verifier))
	return same(base64.RawURLEncoding.EncodeToString(sum[:]), g.challenge)
}

// still asks everything again that made the grant.
func (p *Provider) still(ctx context.Context, g grant) error {
	place, err := p.o.Apps.SignInOf(ctx, g.app)
	if err != nil {
		return err
	}
	if !place.On && g.from != Arrangement {
		return ErrOff
	}
	return p.o.People.May(ctx, g.app, g.who)
}

func (g grant) said() jwt.MapClaims {
	c := jwt.MapClaims{"sub": g.claims.Sub, "updated_at": g.at.Unix()}
	for name, v := range map[string]string{"name": g.claims.Name, "preferred_username": g.claims.Login, "uid": g.claims.UID, "email": g.claims.Mail} {
		if v != "" {
			c[name] = v
		}
	}
	if g.claims.Mail != "" {
		c["email_verified"] = true
	}
	return c
}

func (k *keys) idToken(g grant, access string, now time.Time) (string, error) {
	c := g.said()
	c["iss"], c["aud"], c["iat"], c["exp"], c["auth_time"] = Issuer, g.app, now.Unix(), now.Add(idLife).Unix(), g.at.Unix()
	if g.nonce != "" {
		c["nonce"] = g.nonce
	}
	sum := sha256.Sum256([]byte(access))
	c["at_hash"] = base64.RawURLEncoding.EncodeToString(sum[:len(sum)/2])
	t := jwt.NewWithClaims(jwt.SigningMethodRS256, c)
	t.Header["kid"] = k.id
	return t.SignedString(k.sign)
}

func (p *Provider) userinfo(w http.ResponseWriter, r *http.Request) {
	no := func() {
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		refuse(w, http.StatusUnauthorized, "invalid_token")
	}
	kind, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(kind, "Bearer") || len(r.Header.Values("Authorization")) != 1 {
		no()
		return
	}
	g, ok := p.grants.token(strings.TrimSpace(token), appOf(r), p.o.Now())
	if !ok {
		no()
		return
	}
	if err := p.still(r.Context(), g); err != nil {
		if refusal(err) {
			no()
			return
		}
		p.broken(w, r, err)
		return
	}
	answer(w, http.StatusOK, g.said())
}
