package sipua

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"

	"github.com/popcan-app/popcan/internal/voice"
)

const (
	defaultExpiry   = 10 * time.Minute
	attemptTimeout  = 10 * time.Second
	unregisterLimit = 3 * time.Second
	minRefresh      = time.Second
	maxBindingsSeen = 32
	watchEvery      = time.Second
	lastingRetries  = 10
	// maxOldUDP keeps a registration under the 1300 bytes sipgo sends in one packet; the others end with the next one.
	maxOldUDP = 3
)

type trunk struct {
	p       *Phone
	acc     voice.Account
	token   string
	callID  string
	fromTag string
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan struct{}

	// age grows with every trunk: a trunk takes back contacts of the ones before it, never of one that replaces it.
	age uint64

	mu          sync.Mutex
	reg         voice.Registration
	st          *stack
	dest        string
	peer        netip.Addr
	laddr       sip.Addr
	viaHost     string
	viaPort     int
	contactHost string
	contactPort int
	cseq        uint32
	registered  bool
	// unseen means that the server did not say by which address it sees this line.
	unseen bool
	// conn is the TCP or TLS connection the server knows this line by.
	conn sip.Connection
	// contact is what this trunk asks to be called by, named also by the server's own forms of it.
	contact []string
	// apart keeps contacts of ours before this one out of the next registration, stuck also out of the attempt after it.
	apart, stuck bool
	// failed makes the next attempt look the server's address up again, silent take another one of several.
	failed, silent bool
	// refused is the certificate that was not accepted last.
	refused string
}

func startTrunk(p *Phone, a voice.Account) *trunk {
	ctx, cancel := context.WithCancel(context.Background())
	t := &trunk{
		p: p, acc: a, token: newToken(), callID: newID(), fromTag: newID(),
		ctx: ctx, cancel: cancel, done: make(chan struct{}),
		reg: voice.Registration{Account: a.ID, State: voice.RegRegistering, At: p.now()}, age: p.ages.Add(1),
	}
	go t.run()
	return t
}

func (t *trunk) domain() string {
	if t.acc.Domain != "" {
		return t.acc.Domain
	}
	return t.acc.Host
}

func (t *trunk) port() int {
	switch {
	case t.acc.Port != 0:
		return t.acc.Port
	case t.acc.Transport == voice.TLS:
		return 5061
	}
	return 5060
}

func (t *trunk) expiry() int {
	if t.acc.Expiry > 0 {
		return max(int(t.acc.Expiry/time.Second), 60)
	}
	return int(defaultExpiry / time.Second)
}

func (t *trunk) registration() voice.Registration {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.reg
}

func (t *trunk) set(state voice.RegState, code voice.RegError, expires time.Time) {
	t.mu.Lock()
	t.reg = voice.Registration{Account: t.acc.ID, State: state, Error: code, At: t.p.now(), Expires: expires}
	if code == voice.RegCertificate {
		t.reg.Certificate = t.refused
	}
	t.registered = state == voice.RegRegistered
	t.reg.Unseen = t.registered && t.unseen && t.acc.Transport != voice.UDP
	t.failed = state == voice.RegFailed
	t.silent = code == voice.RegTimeout || code == voice.RegConnect
	t.mu.Unlock()
}

func (t *trunk) run() {
	defer close(t.done)
	defer func() {
		if recover() != nil {
			t.p.log.Warn("sipua: trunk loop recovered", "account", t.acc.ID)
		}
	}()
	pause, steady := t.p.opts.RetryMin, false
	for {
		next, ok := t.attempt()
		began := time.Now()
		if !ok {
			next, pause, steady = pause, min(2*pause, t.p.opts.RetryMax), false
		}
		switch t.wait(next, ok && t.acc.Transport != voice.UDP) {
		case waitStopped:
			t.shutdown()
			return
		case waitClosed:
			t.lost()
			if steady || time.Since(began) >= min(lastingRetries*t.p.opts.RetryMin, t.p.opts.RetryMax) {
				pause, steady = t.p.opts.RetryMin, false
				continue
			}
			next, pause = pause, min(2*pause, t.p.opts.RetryMax)
			if t.wait(next, false) == waitStopped {
				t.shutdown()
				return
			}
		case waitOver:
			if ok {
				pause, steady = t.p.opts.RetryMin, true
			}
		}
	}
}

type waited int

const (
	waitOver waited = iota
	waitClosed
	waitStopped
)

// wait looks from time to time at the connection, because sipgo does not say when one ends, and at the wall clock,
// because the timer stands still while the machine sleeps.
func (t *trunk) wait(d time.Duration, watch bool) waited {
	over := time.NewTimer(d)
	defer over.Stop()
	awake := time.NewTicker(t.p.opts.Awake)
	defer awake.Stop()
	tick := time.NewTicker(max(min(t.p.opts.RetryMin/2, watchEvery), time.Millisecond))
	defer tick.Stop()
	until := t.p.now().Round(0).Add(d)
	for {
		select {
		case <-t.ctx.Done():
			return waitStopped
		case <-over.C:
			return waitOver
		case <-awake.C:
			t.keepAwake()
		case <-tick.C:
			if watch && t.closed() {
				return waitClosed
			}
			if t.p.now().Round(0).After(until) {
				return waitOver
			}
		}
	}
}

// keepAwake sends what every server takes for nothing (RFC 5626, 3.5.1) while a router stands between.
func (t *trunk) keepAwake() {
	t.mu.Lock()
	st, peer, over := t.st, netip.AddrPortFrom(t.peer, uint16(t.port())), t.registered && t.translatedLocked()
	t.mu.Unlock()
	if over && st.packets != nil {
		_, _ = st.packets.WriteTo([]byte("\r\n\r\n"), net.UDPAddrFromAddrPort(peer))
	}
}

func (t *trunk) translatedLocked() bool {
	return t.contactHost != t.viaHost || t.contactPort != t.viaPort
}

// soundLocked is the address of this line in the network of its server when a router of the home stands between. A
// server in the internet that sees a private one names a machine of its own, not this line. An address of the internet is left out: servers there take a private one as the sign to answer where the sound comes from.
func (t *trunk) soundLocked() netip.Addr {
	at, err := netip.ParseAddr(t.contactHost)
	if err != nil || !t.registered || t.unseen || !at.IsPrivate() || !t.peer.IsPrivate() {
		return netip.Addr{}
	}
	return at
}

func (t *trunk) closed() bool {
	t.mu.Lock()
	st, conn, dest := t.st, t.conn, t.dest
	t.mu.Unlock()
	now := st.ua.TransportLayer().Pool(string(t.acc.Transport)).Get(dest)
	if now != nil {
		_, _ = now.TryClose()
	}
	return now != conn
}

// lost says that the server cannot reach this line any more; its address is looked up again before the next attempt.
func (t *trunk) lost() {
	t.set(voice.RegFailed, voice.RegConnect, time.Time{})
	t.mu.Lock()
	t.silent = false
	t.mu.Unlock()
	t.p.log.Info("sipua: connection to the server closed", "account", t.acc.ID)
}

func (t *trunk) attempt() (time.Duration, bool) {
	if err := t.ensureStack(); err != nil {
		if t.ctx.Err() == nil {
			code := connectError(err)
			t.set(voice.RegFailed, code, time.Time{})
			t.p.log.Info("sipua: registration failed", "account", t.acc.ID, "error", string(code))
		}
		return 0, false
	}
	t.apart, t.stuck = t.stuck, false
	for range 6 {
		granted, code, again := t.register(t.ctx, t.expiry())
		if t.ctx.Err() != nil {
			return 0, false
		}
		if again {
			continue
		}
		if code != "" {
			t.set(voice.RegFailed, code, time.Time{})
			t.p.log.Info("sipua: registration failed", "account", t.acc.ID, "error", string(code))
			return 0, false
		}
		g := time.Duration(granted) * time.Second
		t.set(voice.RegRegistered, "", t.p.now().Add(g))
		t.p.log.Info("sipua: registered", "account", t.acc.ID, "expires", granted)
		return max(g/2, minRefresh), true
	}
	t.set(voice.RegFailed, voice.RegRefused, time.Time{})
	return 0, false
}

func (t *trunk) ensureStack() error {
	t.mu.Lock()
	old, failed, silent, was, bound := t.st, t.failed, t.silent, t.peer, t.laddr.IP
	t.mu.Unlock()
	if old != nil && !failed {
		return nil
	}
	ctx, cancel := context.WithTimeout(t.ctx, attemptTimeout)
	defer cancel()
	peer, err := netip.ParseAddr(t.acc.Host)
	if err != nil {
		ips, err := t.p.opts.Lookup(ctx, t.acc.Host)
		switch {
		case old != nil && (err != nil || len(ips) == 0):
			peer = was
		case err != nil:
			return err
		case len(ips) == 0:
			return voice.ErrUnreachable
		default:
			peer = pickAddr(ips, was, silent)
		}
	}
	peer = peer.Unmap()
	local := localIPFor(peer)
	if old != nil && (bound == nil || bound.Equal(local.AsSlice()) || local.IsLoopback() && !peer.IsLoopback()) {
		t.mu.Lock()
		t.peer, t.dest = peer, net.JoinHostPort(peer.String(), strconv.Itoa(t.port()))
		t.mu.Unlock()
		return nil
	}
	var tlsConf *tls.Config
	if t.acc.Transport == voice.TLS {
		tlsConf = &tls.Config{MinVersion: tls.VersionTLS12}
		if t.p.opts.TLS != nil {
			tlsConf = t.p.opts.TLS.Clone()
		}
		if _, err := netip.ParseAddr(t.acc.Host); err != nil && tlsConf.ServerName == "" {
			tlsConf.ServerName = t.acc.Host
		}
		if t.acc.Certificate != "" {
			onlyCertificate(tlsConf, t.acc.Certificate)
		}
	}
	var pc net.PacketConn
	var opts []sipgo.ClientOption
	var laddr sip.Addr
	if t.acc.Transport == voice.UDP {
		var lc net.ListenConfig
		pc, err = lc.ListenPacket(ctx, "udp", net.JoinHostPort(local.String(), "0"))
		if err != nil {
			return voice.ErrUnreachable
		}
		ap, _ := netip.ParseAddrPort(pc.LocalAddr().String())
		laddr = sip.Addr{IP: net.IP(ap.Addr().AsSlice()), Port: int(ap.Port())}
		opts = append(opts, sipgo.WithClientHostname(ap.Addr().String()), sipgo.WithClientPort(int(ap.Port())))
	}
	st, err := newStack(tlsConf, opts...)
	if err != nil {
		if pc != nil {
			_ = pc.Close()
		}
		return voice.ErrFailed
	}
	st.handle(map[sip.RequestMethod]sipgo.RequestHandler{
		sip.INVITE:  t.onInvite,
		sip.ACK:     t.p.inDialog,
		sip.BYE:     t.p.inDialog,
		sip.INFO:    t.p.inDialog,
		sip.UPDATE:  t.p.inDialog,
		sip.CANCEL:  noTransaction,
		sip.OPTIONS: options,
	}, t.p.guard)
	if pc != nil {
		st.serveUDP(pc)
	}
	t.mu.Lock()
	t.st, t.peer, t.laddr = st, peer, laddr
	t.dest = net.JoinHostPort(peer.String(), strconv.Itoa(t.port()))
	if laddr.IP != nil {
		t.viaHost, t.viaPort = laddr.IP.String(), laddr.Port
		t.contactHost, t.contactPort = t.viaHost, t.viaPort
	}
	t.mu.Unlock()
	if old != nil {
		old.close()
	}
	return nil
}

// pickAddr takes IPv4 first and stays with the address in use, or goes on to the next one when nothing answers there.
func pickAddr(ips []netip.Addr, was netip.Addr, silent bool) netip.Addr {
	at := make([]netip.Addr, len(ips))
	for i, ip := range ips {
		at[i] = ip.Unmap()
	}
	slices.SortStableFunc(at, func(a, b netip.Addr) int { return a.BitLen() - b.BitLen() })
	i := slices.Index(at, was)
	switch {
	case i < 0:
		return at[0]
	case silent:
		return at[(i+1)%len(at)]
	}
	return was
}

func noTransaction(req *sip.Request, tx sip.ServerTransaction) {
	reply(tx, req, sip.StatusCallTransactionDoesNotExists, "Call Does Not Exist")
}

func options(req *sip.Request, tx sip.ServerTransaction) {
	reply(tx, req, sip.StatusOK, "OK", sip.NewHeader("Allow", allowMethods))
}

func (t *trunk) contactLocked() sip.ContactHeader {
	u := sip.Uri{Scheme: "sip", User: t.token, Host: t.contactHost, Port: t.contactPort}
	if t.acc.Transport != voice.UDP {
		u.UriParams = sip.NewParams()
		u.UriParams.Add("transport", string(t.acc.Transport))
	}
	return sip.ContactHeader{Address: u, Params: sip.NewParams()}
}

func (t *trunk) routeLocked(dest string) route {
	return route{
		cli: t.st.cli, dest: dest, transport: transportName(t.acc.Transport), laddr: t.laddr,
		viaHost: t.viaHost, viaPort: t.viaPort, contact: t.contactLocked(),
	}
}

func (t *trunk) aor(user string) sip.Uri {
	return sip.Uri{Scheme: "sip", User: user, Host: t.domain()}
}

// line names the account at its server, whatever way leads there.
func (t *trunk) line() string {
	return t.acc.ID + " " + t.acc.Username + "@" + t.domain()
}

func (t *trunk) request(expires int) (*sip.Request, route, *stack) {
	t.mu.Lock()
	st := t.st
	t.cseq++
	seq := t.cseq
	rt := t.routeLocked(t.dest)
	t.mu.Unlock()

	req := sip.NewRequest(sip.REGISTER, sip.Uri{Scheme: "sip", Host: t.domain()})
	req.AppendHeader(rt.via())
	from := &sip.FromHeader{Address: t.aor(t.acc.Username), Params: sip.NewParams()}
	from.Params.Add("tag", t.fromTag)
	cid := sip.CallIDHeader(t.callID)
	mf := sip.MaxForwardsHeader(70)
	exp := sip.ExpiresHeader(uint32(expires))
	req.AppendHeader(from)
	req.AppendHeader(&sip.ToHeader{Address: t.aor(t.acc.Username), Params: sip.NewParams()})
	req.AppendHeader(&cid)
	req.AppendHeader(&sip.CSeqHeader{SeqNo: seq, MethodName: sip.REGISTER})
	req.AppendHeader(&mf)
	req.AppendHeader(&exp)
	req.AppendHeader(sip.NewHeader("User-Agent", userAgent))
	req.AppendHeader(sip.NewHeader("Allow", allowMethods))
	req.SetBody(nil)
	rt.prepare(req)
	return req, rt, st
}

func (t *trunk) register(ctx context.Context, expires int) (int, voice.RegError, bool) {
	ctx, cancel := context.WithTimeout(ctx, attemptTimeout)
	defer cancel()
	req, rt, st := t.request(expires)

	hangUp := func(error) {}
	if t.acc.Transport != voice.UDP {
		conn, err := st.ua.TransportLayer().ClientRequestConnection(ctx, req)
		if err != nil {
			t.refusedCertificate(err)
			return 0, connectError(err), false
		}
		ap, err := netip.ParseAddrPort(conn.LocalAddr().String())
		_, _ = conn.TryClose()
		if err != nil {
			return 0, voice.RegConnect, false
		}
		t.mu.Lock()
		if expires > 0 && (t.conn != conn || t.contactHost == "") {
			t.conn = conn
			t.contactHost, t.contactPort = ap.Addr().Unmap().String(), int(ap.Port())
		}
		rt.contact = t.contactLocked()
		t.mu.Unlock()
		hangUp = func(err error) {
			if connectError(err) == voice.RegTimeout {
				_ = conn.Close()
			}
		}
	}
	contact := rt.contact
	uri := contact.Address.String()
	req.AppendHeader(&contact)
	var old []string
	known := false
	if expires > 0 {
		have := t.p.bindings.list(t.line(), t.age)
		known = slices.Contains(have, uri)
		if !slices.Contains(t.contact, uri) {
			t.contact = []string{uri}
		}
		old = slices.DeleteFunc(have, func(u string) bool { return slices.Contains(t.contact, u) })
		if t.acc.Transport == voice.UDP {
			old = old[:min(len(old), maxOldUDP)]
		}
		// The server may take it and the answer get lost.
		t.p.bindings.change(t.line(), t.age, nil, []string{uri}, t.p.now().Add(time.Duration(expires)*time.Second))
		if !t.apart {
			endContacts(req, old)
		}
	}

	res, authed, code := t.send(ctx, st, req, hangUp)
	if code != "" {
		return 0, code, false
	}
	if !res.IsSuccess() {
		if expires > 0 && !known {
			t.p.bindings.change(t.line(), t.age, []string{uri}, nil, time.Time{})
		}
		if len(old) > 0 && !t.apart && mayMindOld(res.StatusCode) {
			t.apart = true
			t.takeBack(ctx, old)
			return 0, "", true
		}
		return 0, refusal(res.StatusCode, authed), false
	}
	if expires == 0 {
		t.p.bindings.change(t.line(), t.age, t.contact, nil, time.Time{})
		return 0, "", false
	}
	granted := grantedExpiry(res, t.token, expires)
	named := contactsOf(res)
	for _, c := range named {
		if len(t.contact) < maxBindings && subtle.ConstantTimeCompare([]byte(c.User), []byte(t.token)) == 1 && !slices.Contains(old, c.String()) && !slices.Contains(t.contact, c.String()) {
			t.contact = append(t.contact, c.String())
		}
	}
	left := old
	if !t.apart {
		left = slices.DeleteFunc(slices.Clone(old), func(u string) bool {
			return !slices.ContainsFunc(named, func(c *sip.Uri) bool { return c.String() == u })
		})
	}
	t.apart = false
	gone := old
	if len(left) > 0 && !t.takeBack(ctx, left) {
		gone = slices.DeleteFunc(slices.Clone(old), func(u string) bool { return slices.Contains(left, u) })
	}
	t.stuck = false
	t.p.bindings.change(t.line(), t.age, gone, t.contact, t.p.now().Add(time.Duration(granted)*time.Second))
	if t.learnPublic(res) {
		return 0, "", true
	}
	return granted, "", false
}

func (t *trunk) send(ctx context.Context, st *stack, req *sip.Request, hangUp func(error)) (*sip.Response, bool, voice.RegError) {
	res, err := st.cli.Do(ctx, req, keep)
	if err != nil {
		hangUp(err)
		return nil, false, connectError(err)
	}
	if res.StatusCode != sip.StatusUnauthorized && res.StatusCode != sip.StatusProxyAuthRequired {
		return res, false, ""
	}
	user := t.acc.AuthUser
	if user == "" {
		user = t.acc.Username
	}
	res, err = st.cli.DoDigestAuth(ctx, req, res, sipgo.DigestAuth{Username: user, Password: t.acc.Password})
	t.mu.Lock()
	t.cseq = max(t.cseq, req.CSeq().SeqNo)
	t.mu.Unlock()
	if err != nil {
		if req.GetHeader("Authorization") == nil && req.GetHeader("Proxy-Authorization") == nil {
			return nil, true, voice.RegRefused
		}
		hangUp(err)
		return nil, true, connectError(err)
	}
	return res, true, ""
}

// takeBack ends contacts of ours in a request without a new one and says whether the server answered. Only contacts this
// server made are named, never "*".
func (t *trunk) takeBack(ctx context.Context, old []string) bool {
	req, _, st := t.request(0)
	endContacts(req, old)
	res, _, code := t.send(ctx, st, req, func(error) {})
	switch {
	case code != "":
	case res.IsSuccess():
		t.p.bindings.change(t.line(), t.age, old, nil, time.Time{})
	case res.StatusCode == sip.StatusForbidden:
		t.stuck = true
	}
	return code == ""
}

// mayMindOld holds for answers that may be about the old contacts beside the new one and not about the account.
func mayMindOld(code int) bool {
	switch refusal(code, true) {
	case voice.RegAuth:
		return code == sip.StatusForbidden
	case voice.RegRefused:
		return true
	}
	return false
}

func contactsOf(res *sip.Response) []*sip.Uri {
	var out []*sip.Uri
	for i, h := range res.GetHeaders("Contact") {
		if i >= maxBindingsSeen {
			break
		}
		if c, ok := h.(*sip.ContactHeader); ok && !c.Address.Wildcard {
			out = append(out, &c.Address)
		}
	}
	return out
}

func refusal(code int, authed bool) voice.RegError {
	switch code {
	case sip.StatusUnauthorized, sip.StatusProxyAuthRequired, sip.StatusForbidden:
		if authed {
			return voice.RegAuth
		}
	case sip.StatusNotFound, sip.StatusGone, sip.StatusGlobalDoesNotExistAnywhere:
		return voice.RegUnknownUser
	case sip.StatusRequestTimeout, sip.StatusGatewayTimeout:
		return voice.RegTimeout
	}
	return voice.RegRefused
}

func connectError(err error) voice.RegError {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var network net.Error
	switch {
	case errors.As(err, &cert), errors.Is(err, errOtherCertificate):
		return voice.RegCertificate
	case errors.As(err, &dns) && dns.IsNotFound:
		return voice.RegNoHost
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, sip.ErrTransactionTimeout), errors.As(err, &network) && network.Timeout():
		return voice.RegTimeout
	}
	return voice.RegConnect
}

// learnPublic takes the address the server sees this line at and says whether it is another one than the contact names.
// Over TCP and TLS it is the server's own name for the connection, by which it finds that connection for a call.
func (t *trunk) learnPublic(res *sip.Response) bool {
	ip, port, ok := seenAt(res.Via())
	t.mu.Lock()
	defer t.mu.Unlock()
	t.unseen = !ok
	if !ok || ip.String() == t.contactHost && port == t.contactPort {
		return false
	}
	t.contactHost, t.contactPort = ip.String(), port
	return true
}

func seenAt(via *sip.ViaHeader) (netip.Addr, int, bool) {
	if via == nil {
		return netip.Addr{}, 0, false
	}
	host, named := via.Params.Get("received")
	if !named {
		host = via.Host
	}
	portText, _ := via.Params.Get("rport")
	ip, err := netip.ParseAddr(host)
	port, perr := strconv.Atoi(portText)
	if err != nil || perr != nil || port <= 0 || port > 65535 || ip.IsUnspecified() {
		return netip.Addr{}, 0, false
	}
	return ip.Unmap(), port, true
}

func grantedExpiry(res *sip.Response, token string, asked int) int {
	for i, h := range res.GetHeaders("Contact") {
		if i >= maxBindingsSeen {
			break
		}
		c, ok := h.(*sip.ContactHeader)
		if !ok || subtle.ConstantTimeCompare([]byte(c.Address.User), []byte(token)) != 1 {
			continue
		}
		if v, ok := c.Params.Get("expires"); ok {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				return min(n, asked)
			}
		}
	}
	if h := res.GetHeader("Expires"); h != nil {
		if n, err := strconv.Atoi(h.Value()); err == nil && n > 0 {
			return min(n, asked)
		}
	}
	return asked
}

func (t *trunk) shutdown() {
	t.mu.Lock()
	st, registered := t.st, t.registered
	t.mu.Unlock()
	if st == nil {
		return
	}
	if registered {
		ctx, cancel := context.WithTimeout(context.Background(), unregisterLimit)
		_, _, _ = t.register(ctx, 0)
		cancel()
	}
	t.set(voice.RegOff, "", time.Time{})
	st.close()
}

func (t *trunk) stop() {
	t.cancel()
	<-t.done
}

func (t *trunk) onInvite(req *sip.Request, tx sip.ServerTransaction) {
	if toTag(req) != "" {
		t.p.inDialog(req, tx)
		return
	}
	if subtle.ConstantTimeCompare([]byte(req.Recipient.User), []byte(t.token)) != 1 {
		reply(tx, req, sip.StatusNotFound, "Not Found")
		t.p.log.Info("sipua: call refused", "account", t.acc.ID, "reason", "not addressed to a registration")
		return
	}
	src := req.Source()
	t.mu.Lock()
	rt, sound := t.routeLocked(src), t.soundLocked()
	t.mu.Unlock()
	number, _ := splitUser(req.To().Address.User)
	t.p.inbound(req, tx, inbound{
		account: t.acc.ID,
		from:    trunkParty(req),
		to:      cleanNumber(number),
		secure:  t.acc.Secure,
		peer:    hostAddr(src),
		sound:   sound,
		route:   rt,
	})
}

func (t *trunk) dial(ctx context.Context, r voice.DialRequest) (*leg, error) {
	t.mu.Lock()
	if t.st == nil {
		t.mu.Unlock()
		return nil, voice.ErrUnreachable
	}
	rt := t.routeLocked(t.dest)
	peer, sound := t.peer, t.soundLocked()
	t.mu.Unlock()
	from := r.From
	if from == "" {
		from = t.acc.Username
	}
	user := t.acc.AuthUser
	if user == "" {
		user = t.acc.Username
	}
	to := t.aor(strings.ReplaceAll(r.To, "#", "%23"))
	l, _, err := t.p.invite(ctx, target{
		route:  rt,
		ruri:   to,
		from:   t.aor(from),
		to:     to,
		auth:   &sipgo.DigestAuth{Username: user, Password: t.acc.Password},
		secure: t.acc.Secure,
		peer:   peer,
		sound:  sound,
	})
	return l, err
}
