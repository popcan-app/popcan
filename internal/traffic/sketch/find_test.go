package sketch

import (
	"strings"
	"testing"
)

func TestFindSecrets(t *testing.T) {
	t.Parallel()
	const random = "q7Xz2Lm9Rt4Vb8Nc1Kd6"
	for text, kind := range map[string]string{
		"-----BEGIN OPENSSH PRIVATE KEY-----":                   "a private key",
		"-----BEGIN PRIVATE KEY-----":                           "a private key",
		`const x = "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.abc_"`: "a token",
		`headers: { x: "Bearer ` + random + `" }`:               "a token",
		`const t = "pc_` + random + `"`:                         "a token of Popcan",
		`const t = "pcs_` + random + `"`:                        "a token of Popcan",
		`const t = "pck_` + random + `"`:                        "a token of Popcan",
		`const t = "pcd_` + random + `"`:                        "a token of Popcan",
		`const t = "pcw_` + random + `"`:                        "a token of Popcan",
		"ghp_" + strings.Repeat("aB3", 12):                      "an access key",
		`const apiKey = "` + random + `"`:                       "a secret in apiKey",
		`{"client_secret": '` + random + `'}`:                   "a secret in client_secret",
	} {
		got := FindSecrets("first line\n"+text, "")
		if len(got) != 1 || got[0].Line != 2 || got[0].Kind != kind || !strings.Contains(text, got[0].Value) {
			t.Errorf("%s: %+v", text, got)
		}
	}
	for _, text := range []string{
		"", `const token = await stash.get("mail password")`, `const password = "correct horse battery"`, `password: "` + Redacted + `"`,
		`const tokenUrl = "https://example.com/oauth/token/v2/` + random + `"`, `const passwordField = "com.example.app:id/password_input"`,
		`const session = "aaaaaaaaaaaaaaaaaaaa1"`, `const id = "` + random + `"`, "Authorization: Bearer <token>", "a -----BEGIN PUBLIC KEY-----",
		`const sessionCookieName = "SESSION_COOKIE_NAME_V2"`,
	} {
		if got := FindSecrets(text, ""); len(got) != 0 {
			t.Errorf("%s: %+v", text, got)
		}
	}
	if got := FindSecrets(strings.Repeat("-----BEGIN PRIVATE KEY-----\n", 100), ""); len(got) != maxSecrets {
		t.Error(len(got))
	}
}

func TestFindSecretsOfAChange(t *testing.T) {
	t.Parallel()
	var old strings.Builder
	for i := range 2 * maxSecrets {
		_, _ = old.WriteString("x = \"pc_" + strings.Repeat("a1B2c3D4", 3) + strings.Repeat("x", i) + "\"\n")
	}
	if got := FindSecrets("// new\n"+old.String(), old.String()); len(got) != 0 {
		t.Error("old values are told of:", got)
	}
	got := FindSecrets(old.String()+"ghp_"+strings.Repeat("aB3", 12), old.String())
	if len(got) != 1 || got[0].Line != 2*maxSecrets+1 {
		t.Errorf("%+v", got)
	}
	key := "-----BEGIN PRIVATE KEY-----\nb2xk\n-----END PRIVATE KEY-----\n"
	if got := FindSecrets("a\n"+key, key); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	if got := FindSecrets(strings.Replace(key, "b2xk", "bmV3", 1), key); len(got) != 1 || got[0].Line != 1 {
		t.Errorf("another private key: %+v", got)
	}
}

func FuzzFindSecrets(f *testing.F) {
	f.Add("const token = \"q7Xz2Lm9Rt4Vb8Nc1Kd6\"\nBearer abc")
	f.Fuzz(func(t *testing.T, s string) {
		for _, x := range FindSecrets(s, "") {
			if x.Value == "" || !strings.Contains(s, x.Value) || x.Line < 1 || x.Line > strings.Count(s, "\n")+1 {
				t.Fatalf("%+v", x)
			}
		}
	})
}
