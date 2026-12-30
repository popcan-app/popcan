package siptest

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"log/slog"
	"maps"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
	"github.com/icholy/digest"

	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/voicetest"
)

const (
	User     = "alex"
	Password = "far-secret-pw"
	Domain   = "far.example"
	// Nobody is a user name the registrar does not know.
	Nobody   = "nobody"
	ID       = "far"
	maxDials = 64
)

var quiet = slog.New(slog.DiscardHandler)

type Options struct {
	Challenge   bool
	ClientTLS   *tls.Config
	Certificate *tls.Certificate
	ID          string
	// OneContact, when set, is the answer to a contact beside the one the account has. The server then does not notice
	// that a connection ended.
	OneContact int
	// Keeps makes the server not notice that a connection ended, as OneContact does.
	Keeps bool
	// OneHeader, when set, is the answer to a registration that names several contacts.
	OneHeader int
	// Rewrites makes the server keep the address a registration came from in place of the first contact's own.
	Rewrites bool
}

type binding struct {
	uri       sip.Uri
	source    string
	transport string
}

type Provider struct {
	t         *testing.T
	id        string
	ua        *sipgo.UserAgent
	cli       *sipgo.Client
	dc        *sipgo.DialogClientCache
	ds        *sipgo.DialogServerCache
	udp       netip.AddrPort
	tls       netip.AddrPort
	secure    *listener
	tcp       netip.AddrPort
	open      *listener
	pool      *x509.CertPool
	challenge bool
	one       int
	keeps     bool
	header    int
	rewrites  bool
	dials     chan *inbound
	plain     atomic.Bool
	grant     atomic.Int32
	forbids   atomic.Bool

	mu         sync.Mutex
	nonces     map[string]bool
	bindings   map[string]binding
	registers  int
	lastInvite string
}

func New(t *testing.T, o Options) *Provider {
	t.Helper()
	if o.ID == "" {
		o.ID = ID
	}
	ua, err := sipgo.NewUA(
		sipgo.WithUserAgent("far"),
		sipgo.WithUserAgenTLSConfig(o.ClientTLS),
		sipgo.WithUserAgentTransactionLayerOptions(sip.WithTransactionLayerLogger(quiet), sip.WithTransactionLayerUnhandledResponseHandler(func(*sip.Response) {})),
		sipgo.WithUserAgentTransportLayerOptions(sip.WithTransportLayerLogger(quiet)),
	)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := sipgo.NewServer(ua, sipgo.WithServerLogger(quiet))
	if err != nil {
		t.Fatal(err)
	}
	var lc net.ListenConfig
	pc, err := lc.ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cert, pool := Cert(t)
	if o.Certificate != nil {
		cert, pool = *o.Certificate, nil
		if o.ClientTLS != nil {
			pool = o.ClientTLS.RootCAs
		}
	}
	l, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	kept := &listener{Listener: l}
	bare, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	open := &listener{Listener: bare}
	p := &Provider{
		secure: kept, open: open, tcp: netip.MustParseAddrPort(bare.Addr().String()),
		t: t, id: o.ID, ua: ua, pool: pool, challenge: o.Challenge, one: o.OneContact, keeps: o.Keeps || o.OneContact != 0, header: o.OneHeader, rewrites: o.Rewrites,
		udp:      netip.MustParseAddrPort(pc.LocalAddr().String()),
		tls:      netip.MustParseAddrPort(l.Addr().String()),
		dials:    make(chan *inbound, maxDials),
		nonces:   map[string]bool{},
		bindings: map[string]binding{},
	}
	p.cli, err = sipgo.NewClient(ua, sipgo.WithClientLogger(quiet), sipgo.WithClientHostname("127.0.0.1"), sipgo.WithClientPort(int(p.udp.Port())))
	if err != nil {
		t.Fatal(err)
	}
	contact := sip.ContactHeader{Address: sip.Uri{Scheme: "sip", User: "far", Host: "127.0.0.1", Port: int(p.udp.Port())}}
	p.dc = sipgo.NewDialogClientCache(p.cli, contact)
	p.ds = sipgo.NewDialogServerCache(p.cli, contact)
	srv.OnRegister(p.onRegister)
	srv.OnInvite(p.onInvite)
	srv.OnAck(func(req *sip.Request, tx sip.ServerTransaction) { _ = p.ds.ReadAck(req, tx) })
	srv.OnBye(p.onBye)
	srv.OnOptions(func(req *sip.Request, tx sip.ServerTransaction) { reply(tx, req, 200, "OK") })
	go func() { _ = srv.ServeUDP(pc) }()
	go func() {
		_ = srv.ServeTLS(tls.NewListener(kept, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}))
	}()
	go func() { _ = srv.ServeTCP(open) }()
	t.Cleanup(func() {
		_ = pc.Close()
		_ = bare.Close()
		_ = l.Close()
		_ = ua.Close()
	})
	return p
}

func reply(tx sip.ServerTransaction, req *sip.Request, code int, reason string, hdrs ...sip.Header) {
	res := sip.NewResponseFromRequest(req, code, reason, nil)
	for _, h := range hdrs {
		res.AppendHeader(h)
	}
	_ = tx.Respond(res)
}

func newID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func toTag(req *sip.Request) string {
	if to := req.To(); to != nil && to.Params != nil {
		v, _ := to.Params.Get("tag")
		return v
	}
	return ""
}

func (p *Provider) RootCAs() *x509.CertPool { return p.pool }
func (p *Provider) UDPPort() int            { return int(p.udp.Port()) }
func (p *Provider) TLSPort() int            { return int(p.tls.Port()) }
func (p *Provider) TCPPort() int            { return int(p.tcp.Port()) }

// HomeAccount is an account as a box in a home network gives it: over TCP, without encryption and without a domain.
func (p *Provider) HomeAccount(id string) voice.Account {
	return voice.Account{ID: id, Host: "127.0.0.1", Port: p.TCPPort(), Transport: voice.TCP, Username: User, Password: Password}
}

func (p *Provider) Account(id string, secure bool) voice.Account {
	a := voice.Account{ID: id, Host: "127.0.0.1", Port: p.UDPPort(), Transport: voice.UDP, Domain: Domain, Username: User, Password: Password}
	if secure {
		a.Port, a.Transport, a.Secure = p.TLSPort(), voice.TLS, true
	}
	return a
}

func (p *Provider) Bindings() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.bindings)
}

// Bound is where the last registration asks to be called and the address it came from.
func (p *Provider) Bound() (contact, source string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, b := range p.bindings {
		return net.JoinHostPort(b.uri.Host, strconv.Itoa(b.uri.Port)), b.source
	}
	return "", ""
}

// Contacts are the addresses of a user the server would call.
func (p *Provider) Contacts(user string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
	for _, b := range p.bindings {
		if user == "" || b.uri.User == user {
			out = append(out, net.JoinHostPort(b.uri.Host, strconv.Itoa(b.uri.Port)))
		}
	}
	return out
}

// Drop closes every TCP and TLS connection and, as a server that restarts, forgets who was registered over them.
func (p *Provider) Drop() {
	p.mu.Lock()
	for tok, b := range p.bindings {
		if b.transport != "UDP" && !p.keeps {
			delete(p.bindings, tok)
		}
	}
	p.mu.Unlock()
	p.secure.drop()
	p.open.drop()
}

type listener struct {
	net.Listener
	mu    sync.Mutex
	conns []net.Conn
}

func (l *listener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil {
		l.mu.Lock()
		l.conns = append(l.conns, c)
		l.mu.Unlock()
	}
	return c, err
}

func (l *listener) drop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range l.conns {
		_ = c.Close()
	}
	l.conns = nil
}

func (p *Provider) Registers() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.registers
}

// Forbid makes the server answer every registration with 403.
func (p *Provider) Forbid(on bool) { p.forbids.Store(on) }

func (p *Provider) Grant(seconds int) { p.grant.Store(int32(seconds)) }

func (p *Provider) Token() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, b := range p.bindings {
		return b.uri.User
	}
	return ""
}

func (p *Provider) SecureConfig() voice.Config {
	return voice.Config{Trunks: []voice.Account{p.Account(p.id, true)}}
}

func (p *Provider) AnswerPlain(on bool) { p.plain.Store(on) }

type authResult int

const (
	authMissing authResult = iota
	authStale
	authBad
	authOK
)

func (p *Provider) challengeHeader(name string, stale bool) sip.Header {
	nonce := newID()
	p.mu.Lock()
	p.nonces[nonce] = true
	p.mu.Unlock()
	c := digest.Challenge{Realm: Domain, Nonce: nonce, Algorithm: "MD5", QOP: []string{"auth"}, Stale: stale}
	return sip.NewHeader(name, c.String())
}

func (p *Provider) check(req *sip.Request, header string) authResult {
	h := req.GetHeader(header)
	if h == nil {
		return authMissing
	}
	creds, err := digest.ParseCredentials(h.Value())
	if err != nil {
		return authBad
	}
	p.mu.Lock()
	known := p.nonces[creds.Nonce]
	p.mu.Unlock()
	if !known {
		return authStale
	}
	chal := digest.Challenge{Realm: Domain, Nonce: creds.Nonce, Algorithm: "MD5"}
	if creds.QOP != "" {
		chal.QOP = []string{creds.QOP}
	}
	want, err := digest.Digest(&chal, digest.Options{Method: req.Method.String(), URI: creds.URI, Username: User, Password: Password, Count: creds.Nc, Cnonce: creds.Cnonce})
	if err != nil || creds.Username != User || creds.Realm != Domain || subtle.ConstantTimeCompare([]byte(want.Response), []byte(creds.Response)) != 1 {
		return authBad
	}
	return authOK
}

func (p *Provider) onRegister(req *sip.Request, tx sip.ServerTransaction) {
	if req.To().Address.User == Nobody {
		reply(tx, req, 404, "Not Found")
		return
	}
	if p.forbids.Load() {
		reply(tx, req, 403, "Forbidden")
		return
	}
	switch res := p.check(req, "Authorization"); res {
	case authMissing, authStale:
		reply(tx, req, 401, "Unauthorized", p.challengeHeader("WWW-Authenticate", res == authStale))
		return
	case authBad:
		reply(tx, req, 403, "Forbidden")
		return
	}
	expires := 3600
	if h := req.GetHeader("Expires"); h != nil {
		expires, _ = strconv.Atoi(h.Value())
	}
	if g := int(p.grant.Load()); g > 0 && expires > 0 {
		expires = g
	}
	resp := sip.NewResponseFromRequest(req, 200, "OK", nil)
	p.mu.Lock()
	p.registers++
	if n := len(req.GetHeaders("Contact")); p.header != 0 && n > 1 {
		p.mu.Unlock()
		reply(tx, req, p.header, "One Contact Only")
		return
	}
	if p.one != 0 && !p.makeRoom(req) {
		p.mu.Unlock()
		reply(tx, req, p.one, "Too Many Contacts")
		return
	}
	for i, h := range req.GetHeaders("Contact") {
		c, ok := h.(*sip.ContactHeader)
		if !ok {
			continue
		}
		c = c.Clone()
		if at, err := netip.ParseAddrPort(req.Source()); err == nil && p.rewrites && i == 0 {
			c.Address.Host, c.Address.Port = "localhost", int(at.Port())
		}
		if v, _ := c.Params.Get("expires"); v == "0" {
			maps.DeleteFunc(p.bindings, func(_ string, b binding) bool { return b.uri.String() == c.Address.String() })
			continue
		}
		if expires == 0 {
			delete(p.bindings, key(c.Address))
			continue
		}
		p.bindings[key(c.Address)] = binding{uri: *c.Address.Clone(), source: req.Source(), transport: req.Transport()}
	}
	for _, b := range p.bindings {
		rc := &sip.ContactHeader{Address: *b.uri.Clone(), Params: sip.NewParams()}
		rc.Params.Add("expires", strconv.Itoa(max(expires, 1)))
		resp.AppendHeader(rc)
	}
	p.mu.Unlock()
	_ = tx.Respond(resp)
}

func key(u sip.Uri) string { return u.User + "@" + net.JoinHostPort(u.Host, strconv.Itoa(u.Port)) }

// makeRoom takes back the contacts a request gives up and says whether no other than the one it names is left.
func (p *Provider) makeRoom(req *sip.Request) bool {
	left := maps.Clone(p.bindings)
	named := map[string]bool{}
	for _, h := range req.GetHeaders("Contact") {
		c, ok := h.(*sip.ContactHeader)
		if !ok || c.Address.Wildcard {
			return false
		}
		if v, _ := c.Params.Get("expires"); v != "0" {
			named[c.Address.String()] = true
			continue
		}
		maps.DeleteFunc(left, func(_ string, b binding) bool { return b.uri.String() == c.Address.String() })
	}
	for _, b := range left {
		if !named[b.uri.String()] {
			return false
		}
	}
	p.bindings = left
	return true
}

// Bind registers a contact of another phone of the same account, in place of all others where only one is allowed.
func (p *Provider) Bind(user string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	b := binding{uri: sip.Uri{Scheme: "sip", User: user, Host: "192.0.2.7", Port: 5060}, transport: "UDP"}
	if p.one != 0 {
		clear(p.bindings)
	}
	p.bindings[key(b.uri)] = b
}

func (p *Provider) onBye(req *sip.Request, tx sip.ServerTransaction) {
	if err := p.dc.ReadBye(req, tx); err == nil {
		return
	}
	if err := p.ds.ReadBye(req, tx); err == nil {
		return
	}
	reply(tx, req, 481, "Call Does Not Exist")
}

func (p *Provider) onInvite(req *sip.Request, tx sip.ServerTransaction) {
	if toTag(req) != "" {
		reply(tx, req, 481, "Call Does Not Exist")
		return
	}
	if p.challenge {
		switch res := p.check(req, "Proxy-Authorization"); res {
		case authMissing, authStale:
			reply(tx, req, 407, "Proxy Authentication Required", p.challengeHeader("Proxy-Authenticate", res == authStale))
			return
		case authBad:
			reply(tx, req, 403, "Forbidden")
			return
		}
	}
	dlg, err := p.ds.ReadInvite(req, tx)
	if err != nil {
		reply(tx, req, 400, "Bad Request")
		return
	}
	in := &inbound{p: p, req: req, dlg: dlg, final: make(chan struct{})}
	select {
	case p.dials <- in:
	default:
		reply(tx, req, 486, "Busy Here")
		return
	}
	select {
	case <-in.final:
	case <-dlg.Context().Done():
	case <-time.After(30 * time.Second):
		_ = dlg.Respond(480, "Temporarily Unavailable", nil)
	}
}

func (p *Provider) NextDial(ctx context.Context) (voicetest.Inbound, error) {
	select {
	case in := <-p.dials:
		return in, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (p *Provider) binding(ctx context.Context) (binding, error) {
	for {
		p.mu.Lock()
		var b binding
		found := false
		for _, v := range p.bindings {
			b, found = v, true
		}
		p.mu.Unlock()
		if found {
			return b, nil
		}
		select {
		case <-ctx.Done():
			return binding{}, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

var (
	_ voicetest.Far       = (*Provider)(nil)
	_ voicetest.Registrar = (*Provider)(nil)
	_ voicetest.Securer   = (*Provider)(nil)
	_ voicetest.Attacker  = (*Provider)(nil)
)
