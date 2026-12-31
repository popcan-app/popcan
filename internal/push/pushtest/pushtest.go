// Package pushtest is a push service with browsers in memory. It takes a notice only as a real one would and decrypts it.
package pushtest

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const origin = "https://example.com"

var b64 = base64.RawURLEncoding

type Notice struct {
	Tag, Title, Text, Path string
	Quiet                  bool

	Topic, Urgency string
	TTL            time.Duration
	// Size is how long the encrypted notice was.
	Size int
}

type Browser struct {
	Endpoint, Key, Secret string

	own    *ecdh.PrivateKey
	secret []byte
	server string
}

// Service answers 201 until Answer says something else.
type Service struct {
	t   *testing.T
	srv *httptest.Server

	mu       sync.Mutex
	browsers map[string]*Browser
	got      map[string][]Notice
	tries    int
	status   int
	after    string
	refusals []string
}

func New(t *testing.T) *Service {
	t.Helper()
	s := &Service{t: t, browsers: map[string]*Browser{}, got: map[string][]Notice{}}
	s.srv = httptest.NewTLSServer(s)
	t.Cleanup(s.srv.Close)
	return s
}

// Client leads every connection to this service, whatever name was asked for.
func (s *Service) Client() *http.Client {
	c := s.srv.Client()
	tr := c.Transport.(*http.Transport).Clone()
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, network, s.srv.Listener.Addr().String())
	}
	return &http.Client{Transport: tr, CheckRedirect: c.CheckRedirect}
}

// Subscribe is what a browser does with the public key of a server.
func (s *Service) Subscribe(server string) *Browser {
	s.t.Helper()
	own, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		s.t.Fatal(err)
	}
	b := &Browser{own: own, secret: make([]byte, 16), server: server}
	_, _ = rand.Read(b.secret)
	b.Key, b.Secret = b64.EncodeToString(own.PublicKey().Bytes()), b64.EncodeToString(b.secret)
	path := "/push/" + rand.Text()
	b.Endpoint = origin + path
	s.mu.Lock()
	s.browsers[path] = b
	s.mu.Unlock()
	return b
}

// Unsubscribe makes the service answer 410 for a browser.
func (s *Service) Unsubscribe(b *Browser) {
	s.mu.Lock()
	delete(s.browsers, strings.TrimPrefix(b.Endpoint, origin))
	s.mu.Unlock()
}

// Answer makes the service refuse everything with a status, or take it again with 0.
func (s *Service) Answer(status int, retryAfter string) {
	s.mu.Lock()
	s.status, s.after = status, retryAfter
	s.mu.Unlock()
}

// Got empties what a browser was sent.
func (s *Service) Got(b *Browser) []Notice {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.got[b.Endpoint]
	delete(s.got, b.Endpoint)
	return out
}

func (s *Service) Tries() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tries
}

// Refusals are notices no real service or browser would have taken.
func (s *Service) Refusals() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.refusals
}

func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tries++
	if s.status != 0 {
		w.Header().Set("Retry-After", s.after)
		w.WriteHeader(s.status)
		return
	}
	b := s.browsers[r.URL.Path]
	if b == nil {
		w.WriteHeader(http.StatusGone)
		return
	}
	n, err := b.take(r)
	if err != nil {
		s.refusals = append(s.refusals, err.Error())
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	s.got[b.Endpoint] = append(s.got[b.Endpoint], n)
	w.WriteHeader(http.StatusCreated)
}

func (b *Browser) take(r *http.Request) (Notice, error) {
	n := Notice{Topic: r.Header.Get("Topic"), Urgency: r.Header.Get("Urgency")}
	if r.Method != http.MethodPost || r.Header.Get("Content-Encoding") != "aes128gcm" {
		return n, errors.New("not a notice")
	}
	if err := b.vouched(r.Header.Get("Authorization")); err != nil {
		return n, err
	}
	if len(n.Topic) > 32 || strings.ContainsAny(n.Topic, "+/=") {
		return n, errors.New("a topic no service takes")
	}
	ttl, err := strconv.Atoi(r.Header.Get("Ttl"))
	if err != nil || ttl < 0 {
		return n, errors.New("no time to live")
	}
	n.TTL = time.Duration(ttl) * time.Second
	body, err := io.ReadAll(io.LimitReader(r.Body, 4097))
	if err != nil || len(body) > 4096 {
		return n, errors.New("too large")
	}
	n.Size = len(body)
	plain, err := b.Open(body)
	if err != nil {
		return n, err
	}
	return n, json.Unmarshal(plain, &n)
}

func (b *Browser) vouched(head string) error {
	rest, ok := strings.CutPrefix(head, "vapid t=")
	token, key, both := strings.Cut(rest, ", k=")
	if !ok || !both || key != b.server {
		return errors.New("not signed by the server this browser subscribed to")
	}
	raw, err := b64.DecodeString(key)
	if err != nil {
		return err
	}
	public, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), raw)
	if err != nil {
		return err
	}
	c := jwt.MapClaims{}
	if _, err := jwt.ParseWithClaims(token, c, func(*jwt.Token) (any, error) { return public, nil },
		jwt.WithValidMethods([]string{"ES256"}), jwt.WithAudience(origin), jwt.WithExpirationRequired()); err != nil {
		return err
	}
	if exp, _ := c.GetExpirationTime(); time.Until(exp.Time) > 24*time.Hour {
		return errors.New("signed for more than a day")
	}
	if sub, _ := c.GetSubject(); !strings.HasPrefix(sub, "https://") && !strings.HasPrefix(sub, "mailto:") {
		return errors.New("no contact")
	}
	return nil
}

// Open decrypts as a browser does, by RFC 8188 and RFC 8291.
func (b *Browser) Open(body []byte) ([]byte, error) {
	if len(body) < 86 || body[20] != 65 {
		return nil, errors.New("too short")
	}
	salt, size, from, sealed := body[:16], binary.BigEndian.Uint32(body[16:20]), body[21:86], body[86:]
	if uint32(len(sealed)) > size {
		return nil, errors.New("more than one record")
	}
	sender, err := ecdh.P256().NewPublicKey(from)
	if err != nil {
		return nil, err
	}
	shared, err := b.own.ECDH(sender)
	if err != nil {
		return nil, err
	}
	ikm, err := hkdf.Key(sha256.New, shared, b.secret, "WebPush: info\x00"+string(b.own.PublicKey().Bytes())+string(from), 32)
	if err != nil {
		return nil, err
	}
	key, err1 := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, err2 := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	block, err3 := aes.NewCipher(key)
	if err := errors.Join(err1, err2, err3); err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nonce, sealed, nil)
	if err != nil {
		return nil, err
	}
	plain = []byte(strings.TrimRight(string(plain), "\x00"))
	if len(plain) == 0 || plain[len(plain)-1] != 2 {
		return nil, errors.New("no end of the last record")
	}
	return plain[:len(plain)-1], nil
}
