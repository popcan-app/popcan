package sipua

import (
	"crypto/md5"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emiago/sipgo/sip"
)

const (
	maxNonces     = 256
	nonceTTL      = 5 * time.Minute
	maxAuthHeader = 2048
	maxAuthParams = 16
	defaultRealm  = "popcan"
)

var errCredentials = errors.New("sipua: bad credentials header")

type authResult int

const (
	authMissing authResult = iota
	authStale
	authBad
	authOK
)

type nonceState struct {
	issued time.Time
	nc     uint64
	used   bool
}

type digestServer struct {
	realm  string
	now    func() time.Time
	mu     sync.Mutex
	nonces map[string]*nonceState
	order  []string
}

func newDigestServer(realm string, now func() time.Time) *digestServer {
	return &digestServer{realm: safeRealm(realm), now: now, nonces: map[string]*nonceState{}}
}

func safeRealm(r string) string {
	if r == "" || len(r) > 64 {
		return defaultRealm
	}
	for _, c := range r {
		if c < 0x20 || c > 0x7e || c == '"' || c == '\\' {
			return defaultRealm
		}
	}
	return r
}

func (s *digestServer) challenge(header string, stale bool) sip.Header {
	n := newID() + newID()
	s.mu.Lock()
	if len(s.order) >= maxNonces {
		delete(s.nonces, s.order[0])
		s.order = s.order[1:]
	}
	s.nonces[n] = &nonceState{issued: s.now()}
	s.order = append(s.order, n)
	s.mu.Unlock()
	v := `Digest realm="` + s.realm + `", nonce="` + n + `", algorithm=MD5, qop="auth"`
	if stale {
		v += ", stale=true"
	}
	return sip.NewHeader(header, v)
}

func (s *digestServer) check(req *sip.Request, header string, lookup func(user string) (string, bool)) (string, authResult) {
	h := req.GetHeader(header)
	if h == nil {
		return "", authMissing
	}
	c, err := parseCredentials(h.Value())
	if err != nil {
		return "", authBad
	}
	user, nonce, uri, resp := c["username"], c["nonce"], c["uri"], strings.ToLower(c["response"])
	if c["realm"] != s.realm || user == "" || uri == "" || len(resp) != 32 {
		return "", authBad
	}
	if alg := c["algorithm"]; alg != "" && !strings.EqualFold(alg, "MD5") {
		return "", authBad
	}
	qop, cnonce, ncText := c["qop"], c["cnonce"], c["nc"]
	var nc uint64
	switch qop {
	case "":
	case "auth":
		n, err := strconv.ParseUint(ncText, 16, 32)
		if err != nil || len(ncText) != 8 || cnonce == "" || n == 0 {
			return "", authBad
		}
		nc = n
	default:
		return "", authBad
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.nonces[nonce]
	if st == nil || s.now().Sub(st.issued) > nonceTTL || st.used || (qop == "auth" && nc <= st.nc) {
		return "", authStale
	}
	pass, known := lookup(user)
	if !known {
		pass = newID()
	}
	ha1 := md5hex(user + ":" + s.realm + ":" + pass)
	ha2 := md5hex(string(req.Method) + ":" + uri)
	var want string
	if qop == "auth" {
		want = md5hex(ha1 + ":" + nonce + ":" + ncText + ":" + cnonce + ":auth:" + ha2)
	} else {
		want = md5hex(ha1 + ":" + nonce + ":" + ha2)
	}
	if subtle.ConstantTimeCompare([]byte(want), []byte(resp)) != 1 || !known {
		return "", authBad
	}
	if qop == "auth" {
		st.nc = nc
	} else {
		st.used = true
	}
	return user, authOK
}

func md5hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func parseCredentials(v string) (map[string]string, error) {
	if len(v) > maxAuthHeader {
		return nil, errCredentials
	}
	scheme, rest, ok := strings.Cut(strings.TrimSpace(v), " ")
	if !ok || !strings.EqualFold(scheme, "Digest") {
		return nil, errCredentials
	}
	params := map[string]string{}
	s := rest
	for {
		s = strings.TrimLeft(s, " \t,")
		if s == "" {
			return params, nil
		}
		eq := strings.IndexByte(s, '=')
		if eq <= 0 {
			return nil, errCredentials
		}
		key := strings.ToLower(strings.TrimSpace(s[:eq]))
		if !tokenOnly(key) {
			return nil, errCredentials
		}
		s = strings.TrimLeft(s[eq+1:], " \t")
		var val string
		if strings.HasPrefix(s, `"`) {
			var b strings.Builder
			i, closed := 1, false
			for i < len(s) {
				ch := s[i]
				if ch == '\\' && i+1 < len(s) {
					b.WriteByte(s[i+1])
					i += 2
					continue
				}
				if ch == '"' {
					closed = true
					i++
					break
				}
				b.WriteByte(ch)
				i++
			}
			if !closed {
				return nil, errCredentials
			}
			val, s = b.String(), s[i:]
		} else {
			end := strings.IndexByte(s, ',')
			if end < 0 {
				end = len(s)
			}
			val, s = strings.TrimSpace(s[:end]), s[end:]
		}
		if _, dup := params[key]; dup || len(params) >= maxAuthParams {
			return nil, errCredentials
		}
		params[key] = val
	}
}

func tokenOnly(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' && c != '_' {
			return false
		}
	}
	return true
}
