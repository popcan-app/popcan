package gate

import (
	"crypto/subtle"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/s3"
)

const (
	skew      = 15 * time.Minute
	maxExpiry = 7 * 24 * 3600
	maxSigned = 64

	streamSigned        = "STREAMING-AWS4-HMAC-SHA256-PAYLOAD"
	streamSignedTrailer = "STREAMING-AWS4-HMAC-SHA256-PAYLOAD-TRAILER"
	streamTrailer       = "STREAMING-UNSIGNED-PAYLOAD-TRAILER"
)

// claim is what a request says of its signature.
type claim struct {
	key, day  string
	stamp     string
	signed    []string
	signature string
	payload   string
	expires   int64
	inQuery   bool
}

func isHex(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := range len(s) {
		if c := s[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func readClaim(h http.Header, q url.Values) (claim, error) {
	if h.Get("X-Amz-Security-Token") != "" || q.Get("X-Amz-Security-Token") != "" {
		return claim{}, errToken
	}
	text := h.Get("Authorization")
	if _, there := q["X-Amz-Signature"]; there || q.Has("X-Amz-Algorithm") {
		if text != "" {
			return claim{}, errAuthQuery
		}
		return queryClaim(h, q)
	}
	if text == "" {
		return claim{}, errAnonymous
	}
	rest, ok := strings.CutPrefix(text, s3.Algorithm+" ")
	if !ok || len(h.Values("Authorization")) != 1 {
		return claim{}, errAuth
	}
	parts := map[string]string{}
	for p := range strings.SplitSeq(rest, ",") {
		name, value, ok := strings.Cut(strings.TrimSpace(p), "=")
		if _, twice := parts[name]; !ok || twice || len(parts) == 3 {
			return claim{}, errAuth
		}
		parts[name] = value
	}
	c := claim{stamp: h.Get("X-Amz-Date"), signature: parts["Signature"], payload: h.Get("X-Amz-Content-Sha256")}
	if !c.fill(parts["Credential"], parts["SignedHeaders"]) {
		return claim{}, errAuth
	}
	if c.payload == "" {
		return claim{}, errNoHash
	}
	return c, nil
}

func queryClaim(h http.Header, q url.Values) (claim, error) {
	for _, name := range []string{"Algorithm", "Credential", "Date", "Expires", "SignedHeaders", "Signature"} {
		if len(q["X-Amz-"+name]) != 1 {
			return claim{}, errAuthQuery
		}
	}
	c := claim{stamp: q.Get("X-Amz-Date"), signature: q.Get("X-Amz-Signature"), payload: s3.Unsigned, inQuery: true}
	for _, p := range []string{h.Get("X-Amz-Content-Sha256"), q.Get("X-Amz-Content-Sha256")} {
		if p != "" {
			c.payload = p
		}
	}
	n, err := strconv.ParseInt(q.Get("X-Amz-Expires"), 10, 64)
	if err != nil || n < 1 || n > maxExpiry || q.Get("X-Amz-Algorithm") != s3.Algorithm || !c.fill(q.Get("X-Amz-Credential"), q.Get("X-Amz-SignedHeaders")) {
		return claim{}, errAuthQuery
	}
	c.expires = n
	return c, nil
}

func (c *claim) fill(credential, signed string) bool {
	parts := strings.Split(credential, "/")
	if len(parts) != 5 || parts[0] == "" || len(parts[0]) > 128 || parts[2] != objects.Region || parts[3] != "s3" || parts[4] != "aws4_request" {
		return false
	}
	c.key, c.day = parts[0], parts[1]
	c.signed = strings.Split(signed, ";")
	if len(c.signed) > maxSigned || !slices.IsSorted(c.signed) || len(slices.Compact(slices.Clone(c.signed))) != len(c.signed) {
		return false
	}
	for _, name := range c.signed {
		if name == "" || name != strings.ToLower(name) {
			return false
		}
	}
	return isHex(c.signature, 64) && slices.Contains(c.signed, "host")
}

func (c *claim) inTime(now time.Time) error {
	at, err := time.Parse(s3.Stamp, c.stamp)
	bad := errAuth
	if c.inQuery {
		bad = errAuthQuery
	}
	if err != nil || at.Format(s3.Day) != c.day {
		return bad
	}
	if c.inQuery {
		if at.After(now.Add(skew)) {
			return errSkewed
		}
		if now.After(at.Add(time.Duration(c.expires) * time.Second)) {
			return errExpired
		}
		return nil
	}
	if d := now.Sub(at); d > skew || d < -skew {
		return errSkewed
	}
	return nil
}

// unsigned finds a header that means something and was not signed.
func (c *claim) unsigned(h http.Header) bool {
	for name := range h {
		if low := strings.ToLower(name); strings.HasPrefix(low, "x-amz-") && !slices.Contains(c.signed, low) {
			return true
		}
	}
	return false
}

func (c *claim) header(r *http.Request, name, host string) string {
	switch name {
	case "host":
		return host
	case "content-length":
		if r.ContentLength >= 0 {
			return strconv.FormatInt(r.ContentLength, 10)
		}
		return ""
	case "transfer-encoding":
		return strings.Join(r.TransferEncoding, ",")
	}
	return s3.Trim(r.Header.Values(name))
}

// verify compares the signature for every address of ours, as whoever leads a request here may have written another one.
func (c *claim) verify(r *http.Request, q url.Values, secret string, hosts []string) (s3.Signer, bool) {
	signer := s3.NewSigner(secret, c.day, objects.Region)
	a := s3.Asked{Method: r.Method, Path: r.URL.Path, Query: s3.Query(q, "X-Amz-Signature"), Signed: c.signed, Payload: c.payload}
	good := 0
	for _, host := range hosts {
		a.Headers = a.Headers[:0]
		for _, name := range c.signed {
			a.Headers = append(a.Headers, c.header(r, name, host))
		}
		good |= subtle.ConstantTimeCompare([]byte(signer.Sign(s3.Algorithm, c.stamp, a.Sum())), []byte(c.signature))
	}
	return signer, good == 1
}

// inTheRightPlace: the key of an app works through the way in of that app alone, but for addresses it signed for browsers.
// Every other key works from outside alone.
func inTheRightPlace(k objects.Key, from objects.From, inQuery bool) bool {
	if k.Kind != objects.KeyApp {
		return from.Outside
	}
	if from.Outside {
		return inQuery
	}
	return k.App != "" && k.App == from.App
}

func (g *gate) who(from objects.From, r *http.Request, q url.Values) (objects.Key, claim, s3.Signer, error) {
	c, err := readClaim(r.Header, q)
	if err != nil {
		return objects.Key{}, c, s3.Signer{}, err
	}
	now := g.o.Now()
	k, known := g.o.Table.Key(c.key)
	secret := k.Secret.Open()
	if !known || secret == "" {
		known, secret = false, g.nobody
	}
	signer, good := c.verify(r, q, secret, from.Hosts)
	switch {
	case !known, !inTheRightPlace(k, from, c.inQuery):
		return k, c, signer, errKey
	case !good:
		return k, c, signer, errSignature
	}
	if err := c.inTime(now); err != nil {
		return k, c, signer, err
	}
	switch {
	case k.Ends != 0 && now.Unix() >= k.Ends:
		return k, c, signer, errExpired
	case c.unsigned(r.Header):
		return k, c, signer, errSignature
	}
	return k, c, signer, nil
}

// may says whether a key opens a file, or everything that begins with name in a list. A folder without its slash opens
// nothing.
func may(k objects.Key, bucket, name string, write bool) bool {
	for _, r := range k.Rights {
		if r.Bucket == bucket && (r.Write || !write) && (r.Folder == "" || strings.HasSuffix(r.Folder, "/") && strings.HasPrefix(name, r.Folder)) {
			return true
		}
	}
	return false
}

func has(k objects.Key, bucket string, write bool) bool {
	return slices.ContainsFunc(k.Rights, func(r objects.Right) bool { return r.Bucket == bucket && (r.Write || !write) })
}

func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
