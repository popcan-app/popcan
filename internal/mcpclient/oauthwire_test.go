package mcpclient

import (
	"errors"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestParseChallenge(t *testing.T) {
	c := ParseChallenge([]string{`Basic realm="x", Bearer error="insufficient_scope", scope="a b a", resource_metadata="https://mcp.example/.well-known/oauth-protected-resource"`})
	if c.Error != "insufficient_scope" || !slices.Equal(c.Scopes, []string{"a", "b"}) || !strings.HasPrefix(c.Metadata, "https://mcp.example/") {
		t.Fatalf("challenge = %+v", c)
	}
	for _, bad := range []string{"", `Bearer scope="`, "Digest nonce=x", `Bearer x="` + strings.Repeat("a", maxChallenge) + `"`} {
		if c := ParseChallenge([]string{bad}); c.Metadata != "" || c.Error != "" || c.Scopes != nil {
			t.Errorf("%.40q gave %+v", bad, c)
		}
	}
}

func TestCovers(t *testing.T) {
	const at = "https://mcp.example/.well-known/oauth-protected-resource"
	for _, tc := range []struct {
		resource, server, at string
		want                 bool
	}{
		{"https://mcp.example/a/mcp", "https://mcp.example/a/mcp", "https://other.example/meta", true},
		{"https://MCP.example:443/a/mcp/", "https://mcp.example/a/mcp", at, true},
		{"https://mcp.example", "https://mcp.example/", at, true},
		{"https://mcp.example", "https://mcp.example/a/mcp", at, true},
		{"https://mcp.example/a", "https://mcp.example/a/mcp", at + "/a", true},
		{"https://mcp.example/a", "https://mcp.example/a/mcp", at, false},
		{"https://mcp.example", "https://mcp.example/a/mcp", at + "/a/mcp", false},
		{"https://mcp.example", "https://mcp.example/a/mcp", "https://evil.example/.well-known/oauth-protected-resource", false},
		{"https://mcp.example/b", "https://mcp.example/a/mcp", at + "/b", false},
		{"https://mcp.example/a/mc", "https://mcp.example/a/mcp", at + "/a/mc", false},
		{"https://mcp.example/a/../b", "https://mcp.example/a/../b/mcp", at, false},
		{"https://bank.example/a/mcp", "https://mcp.example/a/mcp", at, false},
		{"http://mcp.example/a/mcp", "https://mcp.example/a/mcp", at, false},
		{"https://mcp.example:8443/a/mcp", "https://mcp.example/a/mcp", at, false},
		{"https://u@mcp.example/a/mcp", "https://mcp.example/a/mcp", at, false},
		{"https://mcp.example/a/mcp#x", "https://mcp.example/a/mcp", at, false},
	} {
		u, err := url.Parse(tc.server)
		if err != nil {
			t.Fatal(err)
		}
		if got := covers(tc.resource, u, tc.at); got != tc.want {
			t.Errorf("covers(%s, %s, %s) = %v", tc.resource, tc.server, tc.at, got)
		}
	}
}

func TestIssuerMetadata(t *testing.T) {
	doc := func(issuer, pkce string) []byte {
		return []byte(`{"issuer":"` + issuer + `","authorization_endpoint":"https://a.example/x","token_endpoint":"https://a.example/t","code_challenge_methods_supported":[` + pkce + `]}`)
	}
	if _, err := decodeIssuer(doc("https://a.example", `"plain","S256"`), "https://a.example/"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		raw  []byte
		code string
	}{
		{doc("https://honest.example", `"S256"`), ProblemIssuer},
		{doc("https://a.example/tenant", `"S256"`), ProblemIssuer},
		{doc("https://a.example", `"plain"`), ProblemPKCE},
		{doc("https://a.example", ""), ProblemPKCE},
		{[]byte(`<html>`), ProblemMetadata},
	} {
		_, err := decodeIssuer(tc.raw, "https://a.example")
		if e, ok := errors.AsType[*SignInError](err); !ok || e.Code != tc.code {
			t.Errorf("%s: %v, want %s", tc.raw, err, tc.code)
		}
	}
}

func TestDecodeTokens(t *testing.T) {
	for raw, life := range map[string]int64{
		`{"access_token":"abc","token_type":"Bearer","expires_in":3600}`:   3600,
		`{"access_token":"abc","token_type":"bearer","expires_in":"60"}`:   60,
		`{"access_token":"abc","token_type":"bearer","expires_in":1e300}`:  maxLifetime,
		`{"access_token":"abc","token_type":"bearer","expires_in":-5}`:     0,
		`{"access_token":"abc","token_type":"bearer","expires_in":"soon"}`: 0,
		`{"access_token":"abc","token_type":"bearer"}`:                     0,
	} {
		if got, err := decodeTokens([]byte(raw)); err != nil || got.Lifetime != life {
			t.Errorf("%s = %+v, %v", raw, got, err)
		}
	}
	for _, bad := range []string{
		`{"access_token":"abc"}`, `{"access_token":"abc","token_type":"mac"}`, `{"access_token":"a b","token_type":"bearer"}`,
		`{"access_token":"a\r\nX: y","token_type":"bearer"}`, `{"token_type":"bearer"}`, `[]`,
		`{"access_token":"` + strings.Repeat("a", maxAccess+1) + `","token_type":"bearer"}`,
	} {
		if _, err := decodeTokens([]byte(bad)); err == nil {
			t.Errorf("%.60s passed", bad)
		}
	}
}

func TestRedirectFor(t *testing.T) {
	for origin, loopback := range map[string]bool{
		"https://home.cans.example": false, "https://192.0.2.7:8443": false,
		"http://localhost:8080": true, "http://127.0.0.1:9000": true, "http://[::1]:9000": true, "https://localhost": true,
	} {
		got, l, err := RedirectFor(origin)
		if err != nil || got != origin+CallbackPath || l != loopback {
			t.Errorf("RedirectFor(%s) = %s %v %v", origin, got, l, err)
		}
	}
	for _, bad := range []string{"", "http://192.0.2.7:8080", "http://popcan.example", "http://localhost.evil.example", "https://a.example/x", "https://u@a.example", "https://a.example?x", `https://a"b.example`, "https://", "ftp://localhost"} {
		if _, _, err := RedirectFor(bad); err == nil {
			t.Errorf("RedirectFor(%q) passed", bad)
		}
	}
}

func FuzzParseChallenge(f *testing.F) {
	f.Add(`Bearer resource_metadata="https://a.example/x", scope="a b", error="invalid_token"`)
	f.Add(`Basic, Bearer scope="\"" , ,=`)
	f.Fuzz(func(t *testing.T, h string) {
		c := ParseChallenge([]string{h})
		if len(c.Scopes) > maxScopes || len(strings.Join(c.Scopes, " ")) > maxScopeBytes || len(c.Metadata) > maxOAuthURL {
			t.Fatal("past a cap")
		}
		for _, s := range c.Scopes {
			if !validScope(s) {
				t.Fatalf("scope %q", s)
			}
		}
	})
}

func FuzzOAuthDocuments(f *testing.F) {
	f.Add([]byte(`{"resource":"https://m.example/mcp","authorization_servers":["https://a.example"],"scopes_supported":["r"]}`))
	f.Add([]byte(`{"issuer":"https://a.example","authorization_endpoint":"https://a.example/x","token_endpoint":"https://a.example/t","code_challenge_methods_supported":["S256"]}`))
	f.Add([]byte(`{"client_id":"c","client_secret":"s","client_secret_expires_at":1e400}`))
	f.Add([]byte(`{"access_token":"a","token_type":"bearer","expires_in":"NaN","scope":"a \u0000"}`))
	f.Add([]byte(`{"error":"invalid_grant","error_description":"x"}`))
	server := &url.URL{Scheme: "https", Host: "m.example", Path: "/mcp"}
	f.Fuzz(func(t *testing.T, raw []byte) {
		if m, err := decodeResource(raw); err == nil {
			if len(m.Issuers) == 0 || len(m.Issuers) > maxIssuers {
				t.Fatal("issuers")
			}
			if covers(m.Resource, server, "https://m.example/.well-known/oauth-protected-resource") {
				u, err := url.Parse(m.Resource)
				if err != nil || !sameOrigin(u, server) {
					t.Fatalf("%q covers another origin", m.Resource)
				}
			}
		}
		if m, err := decodeIssuer(raw, "https://a.example"); err == nil && !sameIssuer(m.Issuer, "https://a.example") {
			t.Fatalf("issuer %q", m.Issuer)
		}
		if r, err := decodeRegistration(raw); err == nil && (!visible(r.ID, maxClientID) || r.Expires < 0 || (r.Method == methodNone) != (r.Secret == "")) {
			t.Fatalf("registration %+v", r)
		}
		if k, err := decodeTokens(raw); err == nil && (!visible(k.Access, maxAccess) || k.Lifetime < 0 || k.Lifetime > maxLifetime) {
			t.Fatal("tokens")
		}
		if c := decodeRefusal(raw); c != "" && !validCode(c) {
			t.Fatalf("code %q", c)
		}
	})
}
