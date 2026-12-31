package fritzbox

import (
	"bytes"
	"context"
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/icholy/digest"

	"github.com/popcan-app/popcan/internal/dialguard"
	"github.com/popcan-app/popcan/internal/telephony"
)

const (
	MaxAnswer = 4 << 20
	timeout   = 15 * time.Second
	// holdSignIn is how long a refused password is not tried again; each wrong one makes the box wait longer.
	holdSignIn = 10 * time.Minute
	maxBlock   = 24 * time.Hour
	maxRounds  = 500_000
	// minRounds keeps a stranger at the address from getting an answer that is quick to guess a password from.
	minRounds = 1000

	portPages = "443"
	portSOAP  = "49443"
	noSession = "0000000000000000"
)

var (
	errOutside = errors.New("fritzbox: not an address in the home network")
	errOther   = errors.New("fritzbox: another certificate than the pinned one")
)

type dialer func(ctx context.Context, network, address string) (net.Conn, error)

func guarded() dialer {
	d := &net.Dialer{Timeout: 5 * time.Second, Control: dialguard.Control(home, errOutside)}
	return d.DialContext
}

// Box is one box with one user: its session, its lock for confirmations and what it refused.
type Box struct {
	cred telephony.Credentials
	o    Options

	pages, soap *http.Client
	// slow is pages for a request the box takes long to answer.
	slow *http.Client

	mu        sync.Mutex
	sid       string
	rights    Rights
	held      error
	heldUntil time.Time
	refused   int

	confirming chan struct{}
	// apart is a box whose telephony takes no confirmation given to its pages.
	apart bool
}

type hold struct {
	err     error
	until   time.Time
	refused int
}

// Rights are what the user may do on the box: 1 is to read, 2 to change.
type Rights map[string]int

func newBox(cred telephony.Credentials, o Options, turn chan struct{}) *Box {
	b := &Box{cred: cred, o: o, confirming: turn}
	stay := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	b.pages = &http.Client{Timeout: timeout, CheckRedirect: stay, Transport: &http.Transport{
		DialContext: o.Dial, DialTLSContext: b.sealed, MaxIdleConns: 2, IdleConnTimeout: time.Minute, MaxResponseHeaderBytes: 64 << 10,
	}}
	b.slow = &http.Client{Timeout: sending, CheckRedirect: stay, Transport: b.pages.Transport}
	b.soap = &http.Client{Timeout: timeout, CheckRedirect: stay, Transport: &digest.Transport{Username: cred.Account, Password: cred.Secret, Transport: &http.Transport{
		DialContext: o.Dial, TLSClientConfig: pinned(cred.Key), MaxIdleConns: 2, IdleConnTimeout: time.Minute, MaxResponseHeaderBytes: 64 << 10,
	}}}
	return b
}

func fingerprint(cs tls.ConnectionState) string {
	if len(cs.PeerCertificates) == 0 {
		return ""
	}
	sum := sha256.Sum256(cs.PeerCertificates[0].Raw)
	return hex.EncodeToString(sum[:])
}

func pinned(want string) *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true, VerifyConnection: func(cs tls.ConnectionState) error { //nolint:gosec // the box makes its own certificate, and VerifyConnection takes only the pinned one
		if want == "" || subtle.ConstantTimeCompare([]byte(fingerprint(cs)), []byte(want)) != 1 {
			return errOther
		}
		return nil
	}}
}

// sealed opens a connection to the pages that the pinned certificate protects. Its failures are those of a dial, as
// nothing was sent yet.
func (b *Box) sealed(ctx context.Context, network, address string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, err := b.o.Dial(ctx, network, address)
	if err != nil {
		return nil, err
	}
	c := tls.Client(conn, pinned(b.cred.Key))
	if err := c.HandshakeContext(ctx); err != nil {
		_ = conn.Close()
		return nil, &net.OpError{Op: "dial", Net: network, Err: err}
	}
	return c, nil
}

// Plain says at the first contact whether the pages can only be read without TLS, because their port does not answer
// or shows another certificate than the pinned one. Nothing is sent. The answer belongs into the credentials for good.
func (b *Box) Plain(ctx context.Context) (bool, error) {
	if b.cred.Key == "" {
		return false, fault(FaultCertificate, telephony.ErrConnect)
	}
	var err error
	for range 2 {
		var conn net.Conn
		if conn, err = b.sealed(ctx, "tcp", net.JoinHostPort(b.cred.Host, portPages)); err == nil {
			_ = conn.Close()
			return false, nil
		}
		if ctx.Err() != nil || errors.Is(err, errOutside) {
			return false, netFault(err)
		}
		if errors.Is(err, errOther) {
			break
		}
	}
	return true, nil
}

// Certificate is the SHA-256 of the certificate the box shows, for the first contact. Nothing is sent to it.
func (b *Box) Certificate(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, err := b.o.Dial(ctx, "tcp", net.JoinHostPort(b.cred.Host, portSOAP))
	if err != nil {
		return "", soapDown(netFault(err))
	}
	defer func() { _ = conn.Close() }()
	c := tls.Client(conn, &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}) //nolint:gosec // only the fingerprint is read, and nothing is sent
	if err := c.HandshakeContext(ctx); err != nil {
		return "", netFault(err)
	}
	if fp := fingerprint(c.ConnectionState()); fp != "" {
		return fp, nil
	}
	return "", fault(FaultBox, telephony.ErrProvider)
}

func soapDown(err error) error {
	if f, _ := FaultOf(err); f == FaultAway {
		return fault(FaultApps, telephony.ErrConnect)
	}
	return err
}

func netFault(err error) error {
	switch {
	case errors.Is(err, errOutside):
		return fault(FaultAddress, telephony.ErrConnect)
	case errors.Is(err, errOther):
		return fault(FaultCertificate, telephony.ErrConnect)
	}
	if op, ok := errors.AsType[*net.OpError](err); ok && op.Op == "dial" {
		return fault(FaultAway, telephony.ErrConnect)
	}
	return fault(FaultAway, telephony.ErrUnsure)
}

func do(c *http.Client, req *http.Request) (int, []byte, error) {
	res, err := c.Do(req)
	if err != nil {
		return 0, nil, netFault(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(res.Body, MaxAnswer+1))
	if err != nil {
		return res.StatusCode, nil, fault(FaultAway, telephony.ErrUnsure)
	}
	if len(b) > MaxAnswer {
		return res.StatusCode, nil, fault(FaultBox, telephony.ErrProvider)
	}
	return res.StatusCode, b, nil
}

func (b *Box) url(path string) string {
	host := b.cred.Host
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if b.cred.Plain {
		return "http://" + host + path
	}
	return "https://" + host + path
}

func (b *Box) post(ctx context.Context, path string, form url.Values) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.url(path), strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, fault(FaultAddress, telephony.ErrInvalid)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if ctx.Value(slowKey{}) != nil {
		return do(b.slow, req)
	}
	return do(b.pages, req)
}

type slowKey struct{}

type session struct {
	SID       string   `xml:"SID"`
	Challenge string   `xml:"Challenge"`
	BlockTime int      `xml:"BlockTime"`
	Names     []string `xml:"Rights>Name"`
	Access    []int    `xml:"Rights>Access"`
	Users     []string `xml:"Users>User"`
}

func readSession(status int, body []byte) (session, error) {
	var s session
	if status != http.StatusOK || xml.Unmarshal(body, &s) != nil || len(s.SID) != len(noSession) || strings.Trim(strings.ToLower(s.SID), "0123456789abcdef") != "" {
		return session{}, fault(FaultBox, telephony.ErrProvider)
	}
	return s, nil
}

func (s session) blocked() time.Duration {
	return min(time.Duration(min(max(s.BlockTime, 0), 1<<20))*time.Second, maxBlock)
}

// answer is what the box expects for a challenge of version 2.
func answer(challenge, password string) (string, bool) {
	p := strings.Split(challenge, "$")
	if len(p) != 5 || p[0] != "2" || len(challenge) > 512 {
		return "", false
	}
	key, last := password, ""
	for i := 1; i < 5; i += 2 {
		rounds, err := strconv.Atoi(p[i])
		salt, err2 := hex.DecodeString(p[i+1])
		if err != nil || err2 != nil || rounds < minRounds || rounds > maxRounds || len(salt) == 0 {
			return "", false
		}
		k, err := pbkdf2.Key(sha256.New, key, salt, rounds, sha256.Size)
		if err != nil {
			return "", false
		}
		key, last = string(k), hex.EncodeToString(k)
	}
	return p[4] + "$" + last, true
}

func (b *Box) hold(err error, d time.Duration) error {
	b.heldUntil = b.o.Now().Add(max(d, time.Second))
	f, _ := FaultOf(err)
	b.held = faultUntil(f, telephony.ErrAuth, b.heldUntil)
	return b.held
}

// refuse holds a refused password, each time twice as long, because the box counts every one of them.
func (b *Box) refuse(least time.Duration) error {
	d := min(holdSignIn<<min(b.refused, 8), maxBlock)
	b.refused++
	return b.hold(fault(FaultAuth, telephony.ErrAuth), max(d, least))
}

func (b *Box) heldNow() error {
	if b.held != nil && b.o.Now().Before(b.heldUntil) {
		return b.held
	}
	b.held = nil
	return nil
}

// Retry forgets that the box refused the password, for an owner who says that it is right now.
func (b *Box) Retry() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if f, _ := FaultOf(b.held); f == FaultAuth {
		b.held = nil
	}
}

// signedIn is the session, a new one when stale is the one there is.
func (b *Box) signedIn(ctx context.Context, stale string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.sid != "" && b.sid != stale {
		return b.sid, nil
	}
	b.sid = ""
	if b.cred.Account == "" || b.cred.Secret == "" || b.cred.Host == "" {
		return "", fault(FaultAuth, telephony.ErrAuth)
	}
	if err := b.heldNow(); err != nil {
		return "", err
	}
	const path = "/login_sid.lua?version=2"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.url(path), nil)
	if err != nil {
		return "", fault(FaultAddress, telephony.ErrInvalid)
	}
	status, body, err := do(b.pages, req)
	if err != nil {
		return "", err
	}
	s, err := readSession(status, body)
	if err != nil {
		return "", err
	}
	if d := s.blocked(); d > 0 {
		return "", b.hold(fault(FaultSignInBlocked, telephony.ErrAuth), d)
	}
	response, ok := answer(s.Challenge, b.cred.Secret)
	if !ok {
		return "", fault(FaultOld, telephony.ErrProvider)
	}
	status, body, err = b.post(ctx, path, url.Values{"username": {b.cred.Account}, "response": {response}})
	if err != nil {
		return "", err
	}
	if s, err = readSession(status, body); err != nil {
		return "", err
	}
	if s.SID == noSession {
		return "", b.refuse(s.blocked())
	}
	b.sid, b.rights = s.SID, Rights{}
	for i, n := range s.Names[:min(len(s.Names), len(s.Access), 64)] {
		b.rights[n] = s.Access[i]
	}
	return b.sid, nil
}

// Rights signs in when there is no session and says what the user may do.
func (b *Box) Rights(ctx context.Context) (Rights, error) {
	if _, err := b.signedIn(ctx, ""); err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.rights, nil
}

// SignOut ends the session on the box.
func (b *Box) SignOut(ctx context.Context) {
	b.mu.Lock()
	sid := b.sid
	b.sid = ""
	b.mu.Unlock()
	if sid != "" {
		_, _, _ = b.post(ctx, "/login_sid.lua?version=2", url.Values{"sid": {sid}, "logout": {"1"}})
	}
}

type loose bool

func (l *loose) UnmarshalJSON(b []byte) error {
	switch strings.Trim(string(b), `"`) {
	case "true", "1":
		*l = true
	default:
		*l = false
	}
	return nil
}

type word string

func (w *word) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) != nil {
		if s = string(b); s == "null" || strings.ContainsAny(s, "{[") {
			s = ""
		}
	}
	*w = word(s)
	return nil
}

type pageAnswer struct {
	PID  word            `json:"pid"`
	SID  word            `json:"sid"`
	Data json.RawMessage `json:"data"`
}

var errSession = &Error{Fault: FaultBox, kind: telephony.ErrProvider}

func (b *Box) ask(ctx context.Context, path, sid string, form url.Values, out any) error {
	form.Set("sid", sid)
	status, body, err := b.post(ctx, path, form)
	if err != nil {
		return err
	}
	body = bytes.TrimSpace(body)
	switch {
	case status == http.StatusForbidden, status == http.StatusUnauthorized, status == http.StatusOK && !bytes.HasPrefix(body, []byte("{")):
		return errSession
	case status != http.StatusOK, json.Unmarshal(body, out) != nil:
		return fault(FaultBox, telephony.ErrProvider)
	}
	return nil
}

// page asks for a page as JSON and signs in anew once when the session is over. With once it does not, for a request
// the box may have carried out before it answered so.
func (b *Box) page(ctx context.Context, form url.Values, once bool) (pageAnswer, string, error) {
	for name, v := range map[string]string{"xhr": "1", "xhrId": "all", "lang": "en"} {
		form.Set(name, v)
	}
	stale := ""
	for again := range 2 {
		sid, err := b.signedIn(ctx, stale)
		if err != nil {
			return pageAnswer{}, "", err
		}
		var a pageAnswer
		err = b.ask(ctx, "/data.lua", sid, form, &a)
		if err == nil && a.SID == noSession {
			err = errSession
		}
		if again == 0 && !once && errors.Is(err, errSession) {
			stale = sid
			continue
		}
		return a, sid, err
	}
	return pageAnswer{}, "", errSession
}
