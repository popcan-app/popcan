package sipua

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"

	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/voice"
)

const (
	maxBindings      = 8
	maxContactsInReq = 8
	minBinding       = 60
	maxBinding       = 3600
	maxAgent         = 64
	endpointUser     = "popcan"
	listenTries      = 5
)

type binding struct {
	user      string
	agent     string
	transport string
	secure    bool
	expires   time.Time
	uri       sip.Uri
	source    string
	key       string
}

type endpoint struct {
	p    *Phone
	cfg  voice.Endpoint
	st   *stack
	port int

	mu       sync.Mutex
	auth     *digestServer
	users    map[string]string
	bindings map[string][]*binding
}

func startEndpoint(p *Phone, c voice.Endpoint, cert *tls.Certificate) (*endpoint, error) {
	host, portText, err := net.SplitHostPort(c.Listen)
	if err != nil {
		return nil, voice.ErrInvalid
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 0 || port > 65535 {
		return nil, voice.ErrInvalid
	}
	st, err := newStack(nil)
	if err != nil {
		return nil, voice.ErrFailed
	}
	e := &endpoint{p: p, cfg: c, st: st, auth: newDigestServer(c.Realm, p.now), users: map[string]string{}, bindings: map[string][]*binding{}}
	st.handle(map[sip.RequestMethod]sipgo.RequestHandler{
		sip.REGISTER: e.onRegister,
		sip.INVITE:   e.onInvite,
		sip.ACK:      p.inDialog,
		sip.BYE:      p.inDialog,
		sip.INFO:     p.inDialog,
		sip.UPDATE:   p.inDialog,
		sip.CANCEL:   noTransaction,
		sip.OPTIONS:  options,
	}, p.guard)
	var lc net.ListenConfig
	ctx := context.Background()
	if c.Secure {
		l, err := lc.Listen(ctx, "tcp", c.Listen)
		if err != nil {
			st.close()
			return nil, voice.ErrInvalid
		}
		e.port = l.Addr().(*net.TCPAddr).Port
		st.serveTCP(l, &tls.Config{Certificates: []tls.Certificate{*cert}, MinVersion: tls.VersionTLS12})
		return e, nil
	}
	for try := range listenTries {
		pc, err := lc.ListenPacket(ctx, "udp", c.Listen)
		if err != nil {
			st.close()
			return nil, voice.ErrInvalid
		}
		bound := pc.LocalAddr().(*net.UDPAddr).Port
		l, err := lc.Listen(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(bound)))
		if err != nil {
			_ = pc.Close()
			if port == 0 && try < listenTries-1 {
				continue
			}
			st.close()
			return nil, voice.ErrInvalid
		}
		e.port = bound
		st.serveUDP(pc)
		st.serveTCP(l, nil)
		return e, nil
	}
	st.close()
	return nil, voice.ErrInvalid
}

func (e *endpoint) sameListener(c voice.Endpoint) bool {
	return e.cfg.Listen == c.Listen && e.cfg.Secure == c.Secure
}

func (e *endpoint) close() { e.st.close() }

func (e *endpoint) setUsers(c voice.Endpoint) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if safeRealm(c.Realm) != e.auth.realm {
		e.auth = newDigestServer(c.Realm, e.p.now)
	}
	users := make(map[string]string, len(c.Users))
	for _, u := range c.Users {
		users[u.Name] = u.Password
	}
	for name, pass := range e.users {
		if users[name] != pass {
			delete(e.bindings, name)
		}
	}
	e.users = users
}

func (e *endpoint) hasUser(name string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, ok := e.users[name]
	return ok
}

func (e *endpoint) password(name string) (string, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	p, ok := e.users[name]
	return p, ok
}

func (e *endpoint) digest() *digestServer {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.auth
}

func (e *endpoint) authenticate(req *sip.Request, tx sip.ServerTransaction) (string, bool) {
	auth := e.digest()
	user, res := auth.check(req, "Authorization", e.password)
	switch res {
	case authOK:
		return user, true
	case authMissing, authStale:
		reply(tx, req, sip.StatusUnauthorized, "Unauthorized", auth.challenge("WWW-Authenticate", res == authStale))
	default:
		reply(tx, req, sip.StatusForbidden, "Forbidden")
		e.p.log.Info("sipua: endpoint credentials refused", "method", methodName(req.Method))
	}
	return "", false
}

func methodName(m sip.RequestMethod) string {
	switch m {
	case sip.REGISTER, sip.INVITE:
		return string(m)
	}
	return "other"
}

func (e *endpoint) onRegister(req *sip.Request, tx sip.ServerTransaction) {
	user, ok := e.authenticate(req, tx)
	if !ok {
		return
	}
	if req.To().Address.User != user {
		reply(tx, req, sip.StatusForbidden, "Forbidden")
		return
	}
	hs := req.GetHeaders("Contact")
	if len(hs) > maxContactsInReq {
		reply(tx, req, sip.StatusBadRequest, "Bad Request")
		return
	}
	defExpiry := maxBinding
	if h := req.GetHeader("Expires"); h != nil {
		if n, err := strconv.Atoi(strings.TrimSpace(h.Value())); err == nil && n >= 0 {
			defExpiry = n
		}
	}
	agent := ""
	if h := req.GetHeader("User-Agent"); h != nil {
		agent = textcap.Line(h.Value(), maxAgent)
	}
	now := e.p.now()
	transport := strings.ToUpper(req.Transport())
	e.mu.Lock()
	if _, ok := e.users[user]; !ok {
		e.mu.Unlock()
		reply(tx, req, sip.StatusForbidden, "Forbidden")
		return
	}
	list := e.pruneLocked(user, now)
	for _, h := range hs {
		c, ok := h.(*sip.ContactHeader)
		if !ok {
			continue
		}
		exp := defExpiry
		if v, ok := c.Params.Get("expires"); ok {
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				exp = n
			}
		}
		if c.Address.Wildcard {
			if exp == 0 {
				list = nil
			}
			continue
		}
		uri, ok := cleanContact(c.Address)
		if !ok {
			continue
		}
		key := uri.String()
		list = slices.DeleteFunc(list, func(b *binding) bool { return b.key == key })
		if exp == 0 {
			continue
		}
		exp = min(max(exp, minBinding), maxBinding)
		b := &binding{user: user, agent: agent, transport: transport, secure: transport == "TLS", expires: now.Add(time.Duration(exp) * time.Second), uri: uri, source: req.Source(), key: key}
		if len(list) >= maxBindings {
			slices.SortFunc(list, func(a, b *binding) int { return a.expires.Compare(b.expires) })
			list = list[1:]
		}
		list = append(list, b)
	}
	if len(list) == 0 {
		delete(e.bindings, user)
	} else {
		e.bindings[user] = list
	}
	res := sip.NewResponseFromRequest(req, sip.StatusOK, "OK", nil)
	for _, b := range list {
		c := &sip.ContactHeader{Address: *b.uri.Clone(), Params: sip.NewParams()}
		c.Params.Add("expires", strconv.Itoa(int(b.expires.Sub(now)/time.Second)))
		res.AppendHeader(c)
	}
	n := len(list)
	e.mu.Unlock()
	_ = tx.Respond(res)
	e.p.log.Info("sipua: endpoint registration", "bindings", n)
}

func cleanContact(u sip.Uri) (sip.Uri, bool) {
	if (u.Scheme != "sip" && u.Scheme != "sips") || !voice.ValidHost(strings.Trim(u.Host, "[]")) || u.Port < 0 || u.Port > 65535 {
		return sip.Uri{}, false
	}
	if u.User != "" && !voice.ValidToken(u.User, 128) {
		return sip.Uri{}, false
	}
	out := sip.Uri{Scheme: u.Scheme, User: u.User, Host: u.Host, Port: u.Port}
	if t, ok := u.UriParams.Get("transport"); ok && voice.ValidToken(t, 8) {
		out.UriParams = sip.NewParams()
		out.UriParams.Add("transport", strings.ToLower(t))
	}
	return out, true
}

func (e *endpoint) pruneLocked(user string, now time.Time) []*binding {
	list := slices.DeleteFunc(slices.Clone(e.bindings[user]), func(b *binding) bool { return !b.expires.After(now) })
	if len(list) == 0 {
		delete(e.bindings, user)
	} else {
		e.bindings[user] = list
	}
	return list
}

func (e *endpoint) contacts() []voice.Contact {
	now := e.p.now()
	e.mu.Lock()
	out := []voice.Contact{}
	for user := range e.bindings {
		for _, b := range e.pruneLocked(user, now) {
			out = append(out, voice.Contact{User: b.user, Agent: b.agent, Transport: voiceTransport(b.transport), Secure: b.secure, Expires: b.expires})
		}
	}
	e.mu.Unlock()
	slices.SortFunc(out, func(a, b voice.Contact) int {
		return cmp.Or(strings.Compare(a.User, b.User), a.Expires.Compare(b.Expires), strings.Compare(a.Agent, b.Agent), strings.Compare(string(a.Transport), string(b.Transport)))
	})
	return out
}

func (e *endpoint) routeFor(src, transport string) route {
	ip := localIPFor(hostAddr(src))
	rt := route{cli: e.st.cli, dest: src, transport: strings.ToUpper(transport)}
	u := sip.Uri{Scheme: "sip", User: endpointUser, Host: ip.String(), Port: e.port}
	if rt.transport == "UDP" {
		rt.viaHost, rt.viaPort = ip.String(), e.port
	} else {
		u.UriParams = sip.NewParams()
		u.UriParams.Add("transport", strings.ToLower(transport))
	}
	rt.contact = sip.ContactHeader{Address: u, Params: sip.NewParams()}
	return rt
}

func (e *endpoint) onInvite(req *sip.Request, tx sip.ServerTransaction) {
	if toTag(req) != "" {
		e.p.inDialog(req, tx)
		return
	}
	user, ok := e.authenticate(req, tx)
	if !ok {
		return
	}
	number, _ := splitUser(req.Recipient.User)
	if cleanNumber(number) == "" {
		reply(tx, req, sip.StatusAddressIncomplete, "Address Incomplete")
		return
	}
	src := req.Source()
	e.p.inbound(req, tx, inbound{
		account: voice.EndpointAccount,
		from:    voice.Party{Number: user, Name: user},
		to:      number,
		secure:  e.cfg.Secure,
		peer:    hostAddr(src),
		route:   e.routeFor(src, req.Transport()),
	})
}

type forkResult struct {
	leg  *leg
	code int
	err  error
}

func (e *endpoint) dial(ctx context.Context, user string) (*leg, error) {
	now := e.p.now()
	e.mu.Lock()
	bs := e.pruneLocked(user, now)
	e.mu.Unlock()
	if len(bs) == 0 {
		return nil, voice.ErrUnreachable
	}
	fctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan forkResult, len(bs))
	for _, b := range bs {
		rt := e.routeFor(b.source, b.transport)
		host := rt.contact.Address.Host
		t := target{
			route:  rt,
			ruri:   *b.uri.Clone(),
			from:   sip.Uri{Scheme: "sip", User: endpointUser, Host: host},
			to:     sip.Uri{Scheme: "sip", User: user, Host: host},
			secure: e.cfg.Secure,
			peer:   hostAddr(b.source),
		}
		go func() {
			defer func() {
				if recover() != nil {
					results <- forkResult{err: voice.ErrFailed}
				}
			}()
			l, code, err := e.p.invite(fctx, t)
			results <- forkResult{l, code, err}
		}()
	}
	var winner *leg
	var errs []error
	declined := false
	remaining := len(bs)
	for remaining > 0 && winner == nil && !declined {
		r := <-results
		remaining--
		switch {
		case r.leg != nil:
			winner = r.leg
		case r.code >= 600:
			declined = true
		default:
			errs = append(errs, r.err)
		}
	}
	if remaining > 0 {
		go func() {
			for range remaining {
				if r := <-results; r.leg != nil {
					r.leg.unslotted = true
					r.leg.end(context.Background(), true)
				}
			}
		}()
	}
	switch {
	case winner != nil:
		return winner, nil
	case declined:
		return nil, voice.ErrDeclined
	case ctx.Err() != nil:
		return nil, ctx.Err()
	}
	for _, want := range []error{voice.ErrBusy, voice.ErrNoAnswer, voice.ErrInsecure, voice.ErrCodec, voice.ErrUnreachable} {
		for _, err := range errs {
			if errors.Is(err, want) {
				return nil, want
			}
		}
	}
	return nil, voice.ErrFailed
}
