package reach

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/settings"
	"github.com/popcan-app/popcan/internal/store/db"
)

// CheckPath is where the browser's check arrives, on both ports.
const CheckPath = "/.well-known/popcan/check"

const (
	Panel = "panel"
	Pages = "pages"

	ticketLife = time.Minute
	maxTickets = 16
	helloWait  = 5 * time.Second
	helloBytes = 64
)

// The problems a check can find, in the order the owner should mend them.
const (
	Unreachable = "unreachable"
	OtherPort   = "otherPort"
	OtherHost   = "otherHost"
	NoTLS       = "noTls"
	NoLive      = "noLive"
	ProxyUnset  = "proxyUnset"
	ProxySilent = "proxySilent"
)

var (
	ErrNotSet  = errors.New("this address is not set")
	ErrUnknown = errors.New("this check is over")
)

type Result struct {
	Problems []string `json:"problems" enum:"unreachable,otherPort,otherHost,noTls,noLive,proxyUnset,proxySilent" doc:"What to mend, the most important first; empty when all is well"`
	Host     string   `json:"host,omitempty" doc:"The host name that arrived, when it is another one than the address has"`
	Proxy    string   `json:"proxy,omitempty" doc:"The address the request came from, when a proxy there does not name its visitors to Popcan"`
}

type ticket struct {
	id      string
	kind    string
	address *url.URL
	saved   string
	made    time.Time
	arrived bool
	door    string
	host    string
	direct  bool
	proxy   api.Proxy
	live    bool
}

type Service struct {
	address func(ctx context.Context, kind string) string
	now     func() time.Time

	mu      sync.Mutex
	tickets []*ticket

	q     *db.Queries
	place func(ctx context.Context) Place
	// before is the panel's earlier address while it still works.
	before func() string
}

// Who can open Popcan at the server's own address.
const (
	ListensServer  = "server"
	ListensNetwork = "network"
	ListensUnknown = "unknown"
)

// Place is where the server itself listens. Host is empty when it listens on every address.
type Place struct {
	Listens string
	Host    string
	Port    int
}

type CheckBefore struct {
	Result
	At int64 `json:"at"`
}

// Keep stores the result of every check in q.
func (s *Service) Keep(q *db.Queries) { s.q = q }

// SetBefore tells the panel's earlier address, which works until the owner has opened the new one.
func (s *Service) SetBefore(f func() string) { s.before = f }

func (s *Service) SetPlace(f func(ctx context.Context) Place) { s.place = f }

// Last is the result of the last check of the address as it is now.
func (s *Service) Last(ctx context.Context, kind string) *CheckBefore {
	if s.q == nil {
		return nil
	}
	r, err := s.q.AddressCheckGet(ctx, kind)
	if err != nil || r.Address != s.address(ctx, kind) {
		return nil
	}
	c := CheckBefore{At: r.At}
	c.Host, c.Proxy = r.Host, r.Proxy
	if json.Unmarshal([]byte(r.Problems), &c.Problems) != nil || c.Problems == nil {
		return nil
	}
	return &c
}

func (s *Service) note(ctx context.Context, t *ticket, r Result) error {
	if s.q == nil {
		return nil
	}
	b, err := json.Marshal(r.Problems)
	if err != nil {
		return err
	}
	if err := s.q.AddressChecksTidy(ctx); err != nil {
		return err
	}
	return s.q.AddressCheckPut(ctx, db.AddressCheckPutParams{Kind: t.kind, Address: t.saved, At: s.now().Unix(), Problems: string(b), Host: r.Host, Proxy: r.Proxy})
}

// New takes the address of the panel or of the pages, as the owner set it, or of an app, whose kind is OneApp with its name.
func New(address func(ctx context.Context, kind string) string, now func() time.Time) *Service {
	return &Service{address: address, now: now}
}

// Start makes a ticket and says which WebSocket the owner's browser opens with it.
func (s *Service) Start(ctx context.Context, kind string) (id, socket string, err error) {
	saved := s.address(ctx, kind)
	u, err := url.Parse(saved)
	if err != nil || u.Host == "" {
		return "", "", ErrNotSet
	}
	t := &ticket{id: ids.New("chk_"), kind: kind, address: u, saved: saved, made: s.now()}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep()
	if len(s.tickets) >= maxTickets {
		s.tickets = s.tickets[1:]
	}
	s.tickets = append(s.tickets, t)
	scheme := "wss"
	if u.Scheme == "http" {
		scheme = "ws"
	}
	at := url.URL{Scheme: scheme, Host: u.Host, Path: CheckPath, RawQuery: url.Values{"ticket": {t.id}}.Encode()}
	return t.id, at.String(), nil
}

func (s *Service) sweep() {
	keep := s.tickets[:0]
	for _, t := range s.tickets {
		if s.now().Sub(t.made) < ticketLife {
			keep = append(keep, t)
		}
	}
	clear(s.tickets[len(keep):])
	s.tickets = keep
}

func (s *Service) find(id string) *ticket {
	s.sweep()
	for _, t := range s.tickets {
		if t.id == id {
			return t
		}
	}
	return nil
}

// Result says what arrived with a ticket. Only this server's own memory counts, never what the browser was told.
func (s *Service) Result(ctx context.Context, id string) (Result, error) {
	s.mu.Lock()
	t := s.find(id)
	if t == nil {
		s.mu.Unlock()
		return Result{}, ErrUnknown
	}
	r := t.result()
	s.mu.Unlock()
	return r, s.note(ctx, t, r)
}

func (t *ticket) result() Result {
	r := Result{Problems: []string{}}
	add := func(bad bool, problem string) {
		if bad {
			r.Problems = append(r.Problems, problem)
		}
	}
	tls := t.address.Scheme == "https"
	plain := !tls && !settings.OnThisComputer(t.address.Hostname()) && portOf(t.kind) != Apps
	if !t.arrived {
		add(true, Unreachable)
		add(plain, NoTLS)
		return r
	}
	add(t.door != portOf(t.kind), OtherPort)
	other := !strings.EqualFold(bare(t.host), bare(t.address.Host))
	add(other, OtherHost)
	if other {
		r.Host = t.host
	}
	add(plain, NoTLS)
	add(!t.live, NoLive)
	if tls && !t.direct && (!t.proxy.Trusted || !t.proxy.Named) {
		add(t.proxy.Named, ProxyUnset)
		add(!t.proxy.Named, ProxySilent)
		if t.proxy.Peer.IsValid() {
			r.Proxy = t.proxy.Peer.String()
		}
	}
	return r
}

func bare(host string) string { return strings.TrimSuffix(strings.TrimSuffix(host, ":443"), ":80") }

// Door answers checks with a ticket that arrive at a port, and hands everything else on. It asks for no session and tells
// the caller nothing.
func (s *Service) Door(kind string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != CheckPath || !s.arrive(kind, r) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		s.talk(w, r)
	})
}

func (s *Service) arrive(kind string, r *http.Request) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.find(r.URL.Query().Get("ticket"))
	if t == nil {
		return false
	}
	if !t.arrived {
		t.arrived, t.door, t.host, t.direct, t.proxy = true, kind, printable(r.Host), r.TLS != nil, api.ProxyOf(r)
	}
	return true
}

func printable(host string) string {
	if len(host) > 253+6 {
		host = host[:253+6]
	}
	return strings.Map(func(c rune) rune {
		if c <= ' ' || c > '~' {
			return '?'
		}
		return c
	}, host)
}

func (s *Service) talk(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(helloBytes)
	ctx, cancel := context.WithTimeout(r.Context(), helloWait)
	defer cancel()
	if _, _, err := ws.Read(ctx); err != nil {
		return
	}
	s.mu.Lock()
	if t := s.find(r.URL.Query().Get("ticket")); t != nil {
		t.live = true
	}
	s.mu.Unlock()
	if ws.Write(ctx, websocket.MessageText, []byte("ok")) == nil {
		_ = ws.Close(websocket.StatusNormalClosure, "")
	}
}

// PagesHandler is all that the port for published pages serves: the check, and pages. It has no way to look at a session.
func (s *Service) PagesHandler(pages http.Handler) http.Handler {
	h := s.Door(Pages, pages)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		h.ServeHTTP(w, r)
	})
}
