package sketch

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

const Redacted = "‹redacted›"

var secretWords = map[string]bool{
	"pass": true, "password": true, "passwd": true, "pwd": true, "passcode": true, "token": true, "secret": true,
	"otp": true, "totp": true, "auth": true, "authorization": true, "cookie": true, "session": true, "sessionid": true, "sid": true,
	"apikey": true, "cvv": true, "cvc": true, "pin": true, "credential": true, "credentials": true, "jwt": true, "bearer": true,
	"signature": true, "privatekey": true, "tokens": true, "secrets": true, "passwords": true,
	"smscode": true, "logincode": true, "verificationcode": true,
}

// SecretKey reports whether a field name holds a credential: one of its words (split at
// separators and camel case) is a password, token, secret, OTP, session or key word.
func SecretKey(key string) bool {
	words := splitWords(key)
	for i, w := range words {
		if secretWords[w] {
			return true
		}
		if i+1 < len(words) && secretWords[w+words[i+1]] {
			return true
		}
	}
	return false
}

func splitWords(key string) []string {
	var out []string
	var cur []rune
	prevLower := false
	flush := func() {
		if len(cur) > 0 {
			out = append(out, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	for i, r := range key {
		if i > 64 {
			break
		}
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush()
			prevLower = false
			continue
		case unicode.IsUpper(r) && prevLower:
			flush()
		}
		cur = append(cur, r)
		prevLower = unicode.IsLower(r) || unicode.IsDigit(r)
	}
	flush()
	return out
}

// SecretValue reports values that are credentials whatever their key: JWTs and bearer tokens.
func SecretValue(s string) bool {
	if strings.HasPrefix(strings.ToLower(s), "bearer ") {
		return true
	}
	return isJWT(s)
}

func isJWT(s string) bool {
	if !strings.HasPrefix(s, "eyJ") || len(s) < 30 || len(s) > 16<<10 {
		return false
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return false
	}
	for _, p := range parts[:2] {
		if p == "" || !allOf(p, func(r rune) bool { return isAlnum(r) || r == '-' || r == '_' || r == '=' }) {
			return false
		}
	}
	return true
}

// maskText replaces the credentials inside a value: those of a link's query and of JSON kept as text.
func maskText(s string) string {
	if strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") {
		return MaskURL(s)
	}
	if !strings.HasPrefix(s, "{") && !strings.HasPrefix(s, "[") {
		return s
	}
	v, ok := parseJSON([]byte(s))
	if !ok {
		return s
	}
	was, err := json.Marshal(v)
	now, err2 := json.Marshal(Masked(v))
	if err != nil || err2 != nil || string(was) == string(now) {
		return s
	}
	return string(now)
}

var (
	loosePair    = regexp.MustCompile(`("([^"\\]{1,64})"\s*:\s*)("(?:[^"\\]|\\.)*(?:"|\\?$)|[\[{][^\]}]*(?:[\]}]|$)|[^\s,}\]"\[{]+)`)
	looseEscaped = regexp.MustCompile(`(\\"([^"\\]{1,64})\\"\s*:\s*)(\\"(?:[^"\\]|\\[^"])*(?:\\"|\\?$)|[\[{][^\]}]*(?:[\]}]|$)|[^\s,}\]"\\\[{]+)`)
	looseJWT     = regexp.MustCompile(`(?i:bearer\s+)[A-Za-z0-9._~+/=-]{8,}|eyJ[A-Za-z0-9_=-]{8,}\.[A-Za-z0-9_=-]+\.[A-Za-z0-9_=-]*`)
)

// maskLoose masks credentials in text that is no whole JSON, such as a stream of events or a body cut while it was captured.
func maskLoose(s string) string {
	for _, re := range []*regexp.Regexp{loosePair, looseEscaped} {
		s = re.ReplaceAllStringFunc(s, func(m string) string {
			if g := re.FindStringSubmatch(m); SecretKey(g[2]) {
				return g[1] + Redacted
			}
			return m
		})
	}
	return looseJWT.ReplaceAllString(s, Redacted)
}

// MaskBody is a decoded body as text with the credentials in it replaced.
func MaskBody(p Part) string {
	if v, ok := JSON(p); ok {
		was, now := encode(v), encode(Masked(v))
		if was != now {
			return now
		}
		return strings.ToValidUTF8(string(p.Body), "�")
	}
	s := strings.ToValidUTF8(string(p.Body), "�")
	if mediaType(p.ContentType) == "application/x-www-form-urlencoded" {
		if f := MaskForm(s); f != "" {
			return f
		}
	}
	return maskLoose(s)
}

// MaskForm replaces the values of credential fields of a form body, re-encoding it only then; a body that is not a form comes back empty.
func MaskForm(body string) string {
	q, err := url.ParseQuery(body)
	if err != nil {
		return ""
	}
	masked := false
	for k, vs := range q {
		for i, v := range vs {
			if SecretKey(k) || SecretValue(v) {
				vs[i], masked = Redacted, true
			}
		}
	}
	if !masked {
		return body
	}
	return q.Encode()
}

// MaskURL replaces the values of credential query parameters.
func MaskURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.RawQuery == "" {
		return raw
	}
	q := u.Query()
	changed := false
	for k, vs := range q {
		for i, v := range vs {
			if SecretKey(k) || SecretValue(v) {
				vs[i] = "redacted"
				changed = true
			}
		}
	}
	if !changed {
		return raw
	}
	u.RawQuery = q.Encode()
	return u.String()
}
