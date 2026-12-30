package s3

import (
	"cmp"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Words of Amazon's signature of version 4.
const (
	Algorithm   = "AWS4-HMAC-SHA256"
	Unsigned    = "UNSIGNED-PAYLOAD"
	EmptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	Stamp       = "20060102T150405Z"
	Day         = "20060102"
)

const upperhex = "0123456789ABCDEF"

// Encode writes a text as Amazon signs it: everything but letters, digits and -._~ by its bytes. A path keeps its slashes.
func Encode(text string, path bool) string {
	var b strings.Builder
	b.Grow(len(text) + 8)
	for i := range len(text) {
		c := text[i]
		switch {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9', c == '-', c == '.', c == '_', c == '~', c == '/' && path:
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(upperhex[c>>4])
			b.WriteByte(upperhex[c&15])
		}
	}
	return b.String()
}

// Query is a query in the order and form it is signed in, without the names in but.
func Query(q url.Values, but ...string) string {
	type pair struct{ name, value string }
	var all []pair
	for name, values := range q {
		if slices.Contains(but, name) {
			continue
		}
		for _, v := range values {
			all = append(all, pair{Encode(name, false), Encode(v, false)})
		}
	}
	slices.SortFunc(all, func(a, b pair) int { return cmp.Or(cmp.Compare(a.name, b.name), cmp.Compare(a.value, b.value)) })
	var b strings.Builder
	for i, p := range all {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(p.name + "=" + p.value)
	}
	return b.String()
}

// Asked is a request as it is signed. Headers are the values of Signed, which are sorted names in small letters.
type Asked struct {
	Method, Path, Query string
	Signed              []string
	Headers             []string
	Payload             string
}

// Sum is the hash of its canonical form.
func (a Asked) Sum() string {
	var b strings.Builder
	b.WriteString(a.Method + "\n" + Encode(a.Path, true) + "\n" + a.Query + "\n")
	for i, name := range a.Signed {
		b.WriteString(name + ":" + a.Headers[i] + "\n")
	}
	b.WriteString("\n" + strings.Join(a.Signed, ";") + "\n" + a.Payload)
	return Hash([]byte(b.String()))
}

func Hash(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Trim is the value of a header as it is signed.
func Trim(values []string) string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = strings.Join(strings.FieldsFunc(v, func(r rune) bool { return r == ' ' || r == '\t' }), " ")
	}
	return strings.Join(out, ",")
}

// Signer makes signatures for one key, day and region.
type Signer struct {
	Scope string
	key   []byte
}

func NewSigner(secret, day, region string) Signer {
	key := []byte("AWS4" + secret)
	for _, x := range []string{day, region, "s3", "aws4_request"} {
		key = mac(key, x)
	}
	return Signer{Scope: day + "/" + region + "/s3/aws4_request", key: key}
}

func mac(key []byte, text string) []byte {
	m := hmac.New(sha256.New, key)
	_, _ = m.Write([]byte(text))
	return m.Sum(nil)
}

// Sign signs lines below one of the algorithms, the time and the scope.
func (s Signer) Sign(algorithm, stamp string, lines ...string) string {
	return hex.EncodeToString(mac(s.key, algorithm+"\n"+stamp+"\n"+s.Scope+"\n"+strings.Join(lines, "\n")))
}

func sign(r *http.Request, path string, q url.Values, payload, key, secret, region string, now time.Time) {
	now = now.UTC()
	stamp := now.Format(Stamp)
	r.Header.Set("X-Amz-Date", stamp)
	r.Header.Set("X-Amz-Content-Sha256", payload)
	names := []string{"host"}
	for name := range r.Header {
		if low := strings.ToLower(name); strings.HasPrefix(low, "x-amz-") || low == "content-md5" || low == "content-type" {
			names = append(names, low)
		}
	}
	slices.Sort(names)
	a := Asked{Method: r.Method, Path: path, Query: Query(q), Signed: names, Payload: payload}
	for _, name := range names {
		if name == "host" {
			a.Headers = append(a.Headers, r.URL.Host)
			continue
		}
		a.Headers = append(a.Headers, Trim(r.Header.Values(name)))
	}
	s := NewSigner(secret, now.Format(Day), region)
	r.Header.Set("Authorization", Algorithm+" Credential="+key+"/"+s.Scope+", SignedHeaders="+strings.Join(names, ";")+
		", Signature="+s.Sign(Algorithm, stamp, a.Sum()))
}
