package peers

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/popcan-app/contracts/id"
	"github.com/popcan-app/contracts/join"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	TokenTTL       = 10 * time.Minute
	decisionWait   = 5 * time.Minute
	handshakeLimit = 30 * time.Second
	RoleMain       = "main"
	RoleMember     = "member"
)

var (
	ErrNotFound = errors.New("peers: not found")
	ErrNoRoute  = errors.New("peers: no address to reach the main server")
	ErrState    = errors.New("peers: wrong state")
)

type Server struct {
	ID      string    `json:"id"`
	Short   string    `json:"short"`
	Name    string    `json:"name"`
	Role    string    `json:"role"`
	Epoch   int64     `json:"epoch"`
	Address string    `json:"address"`
	AddedAt time.Time `json:"addedAt"`
}

type Emoji struct {
	Char string `json:"char"`
	Name string `json:"name"`
}

type Pending struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Server      string    `json:"server"`
	Emoji       []Emoji   `json:"emoji"`
	Fingerprint string    `json:"fingerprint"`
	Since       time.Time `json:"since"`
	decide      chan bool
}

type Attempt struct {
	ID          string  `json:"id"`
	State       string  `json:"state"`
	Main        string  `json:"main"`
	MainName    string  `json:"mainName,omitempty"`
	Emoji       []Emoji `json:"emoji,omitempty"`
	Fingerprint string  `json:"fingerprint,omitempty"`
	Reason      string  `json:"reason,omitempty"`
}

type Options struct {
	Name    func(context.Context) string
	Listen  func(context.Context) string
	Dial    func(ctx context.Context, addr string) (net.Conn, error)
	Now     func() time.Time
	Log     *slog.Logger
	Address func(context.Context) []netip.AddrPort
}

type Service struct {
	q    *db.Queries
	opt  Options
	key  ed25519.PrivateKey
	cert tls.Certificate
	reg  *join.Registry

	mu       sync.Mutex
	ln       net.Listener
	pending  map[string]*Pending
	attempts map[string]*Attempt
	tokens   map[string]time.Time
	wg       sync.WaitGroup
}

func New(ctx context.Context, q *db.Queries, opt Options) (*Service, error) {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Log == nil {
		opt.Log = slog.New(slog.DiscardHandler)
	}
	if opt.Dial == nil {
		d := &net.Dialer{Timeout: 10 * time.Second}
		opt.Dial = func(ctx context.Context, addr string) (net.Conn, error) { return d.DialContext(ctx, "tcp", addr) }
	}
	seed, err := q.GetEndpoint(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		seed = make([]byte, ed25519.SeedSize)
		if _, err := rand.Read(seed); err != nil {
			return nil, err
		}
		if err := q.PutEndpoint(ctx, db.PutEndpointParams{Seed: seed, CreatedAt: opt.Now().Unix()}); err != nil {
			return nil, err
		}
		seed, err = q.GetEndpoint(ctx)
	}
	if err != nil {
		return nil, err
	}
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("peers: endpoint seed has %d bytes", len(seed))
	}
	key := ed25519.NewKeyFromSeed(seed)
	cert, err := selfCert(key, opt.Now())
	if err != nil {
		return nil, err
	}
	return &Service{
		q: q, opt: opt, key: key, cert: cert,
		reg:      join.NewRegistry(join.Config{}),
		pending:  map[string]*Pending{},
		attempts: map[string]*Attempt{},
		tokens:   map[string]time.Time{},
	}, nil
}

func (s *Service) PublicKey() ed25519.PublicKey { return s.key.Public().(ed25519.PublicKey) }

func (s *Service) EndpointKey() ed25519.PrivateKey { return slices.Clone(s.key) }

func (s *Service) Sign(msg []byte) []byte { return ed25519.Sign(s.key, msg) }

func (s *Service) ID() string {
	v, _ := id.EncodeID(s.PublicKey())
	return v
}

func toServer(r db.Server) Server {
	v, _ := id.EncodeID(r.PublicKey)
	return Server{ID: v, Short: id.Short(v), Name: r.Name, Role: r.Role, Epoch: r.Epoch, Address: r.Address, AddedAt: time.Unix(r.AddedAt, 0).UTC()}
}

func (s *Service) Servers(ctx context.Context) ([]Server, error) {
	rows, err := s.q.ListServers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Server, 0, len(rows))
	for _, r := range rows {
		out = append(out, toServer(r))
	}
	return out, nil
}

func (s *Service) Remove(ctx context.Context, serverID string) error {
	pub, err := id.DecodeID(serverID)
	if err != nil {
		return ErrNotFound
	}
	n, err := s.q.DeleteServer(ctx, pub)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

type Token struct {
	ID      string    `json:"id"`
	Text    string    `json:"text"`
	Expires time.Time `json:"expires"`
}

func (s *Service) NewToken(ctx context.Context) (Token, error) {
	if err := s.listen(ctx); err != nil {
		return Token{}, err
	}
	var hints []join.Hint
	if s.opt.Address != nil {
		for _, a := range s.opt.Address(ctx) {
			if len(hints) < join.MaxHints {
				hints = append(hints, join.Hint{Addr: a})
			}
		}
	}
	now := s.opt.Now()
	t, err := join.NewToken(s.PublicKey(), rand.Reader, now, TokenTTL, hints)
	if err != nil {
		return Token{}, err
	}
	if err := s.reg.Add(t, now); err != nil {
		return Token{}, err
	}
	text, err := join.EncodeToken(t)
	if err != nil {
		return Token{}, err
	}
	tid := t.ID().String()
	s.mu.Lock()
	s.tokens[tid] = t.ExpiresAt()
	s.mu.Unlock()
	return Token{ID: tid, Text: text, Expires: t.ExpiresAt()}, nil
}

func (s *Service) RevokeToken(tokenID string) error {
	raw, err := hex.DecodeString(tokenID)
	if err != nil || len(raw) != 8 {
		return ErrNotFound
	}
	var tid join.TokenID
	copy(tid[:], raw)
	if !s.reg.Revoke(tid) {
		return ErrNotFound
	}
	s.mu.Lock()
	delete(s.tokens, tokenID)
	s.mu.Unlock()
	return nil
}

func (s *Service) listen(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln != nil {
		return nil
	}
	addr := ":7443"
	if s.opt.Listen != nil {
		addr = s.opt.Listen(ctx)
	}
	lc := net.ListenConfig{}
	raw, err := lc.Listen(context.WithoutCancel(ctx), "tcp", addr)
	if err != nil {
		return err
	}
	ln := tls.NewListener(raw, serverTLS(s.cert))
	s.ln = ln
	s.wg.Go(func() { s.accept(ln) })
	return nil
}

func (s *Service) Addr() net.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln == nil {
		return nil
	}
	return s.ln.Addr()
}

func (s *Service) Sweep() {
	now := s.opt.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, exp := range s.tokens {
		if !now.Before(exp) {
			delete(s.tokens, k)
		}
	}
	if s.ln != nil && len(s.tokens) == 0 && len(s.pending) == 0 {
		_ = s.ln.Close()
		s.ln = nil
	}
}

func (s *Service) Close() error {
	s.mu.Lock()
	if s.ln != nil {
		_ = s.ln.Close()
		s.ln = nil
	}
	for _, p := range s.pending {
		select {
		case p.decide <- false:
		default:
		}
	}
	s.mu.Unlock()
	s.wg.Wait()
	return nil
}

func (s *Service) accept(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		s.wg.Go(func() { s.serve(c.(*tls.Conn)) })
	}
}

func emojiOf(sas join.SAS) []Emoji {
	out := make([]Emoji, 0, 4)
	for _, e := range sas.Emoji() {
		out = append(out, Emoji{Char: e.Char, Name: e.Name})
	}
	return out
}

func reasonFor(err error) join.Reason {
	switch {
	case errors.Is(err, join.ErrExpired):
		return join.ReasonExpired
	case errors.Is(err, join.ErrBusy), errors.Is(err, join.ErrAttempts):
		return join.ReasonBusy
	}
	return join.ReasonInvalid
}

func connKey(c *tls.Conn) (ed25519.PublicKey, error) {
	certs := c.ConnectionState().PeerCertificates
	raw := make([][]byte, 0, len(certs))
	for _, x := range certs {
		raw = append(raw, x.Raw)
	}
	return peerKey(raw)
}

func (s *Service) serve(c *tls.Conn) {
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(s.opt.Now().Add(handshakeLimit))
	hctx, cancel := context.WithTimeout(context.Background(), handshakeLimit)
	err := c.HandshakeContext(hctx)
	cancel()
	if err != nil {
		return
	}
	jk, err := connKey(c)
	if err != nil {
		return
	}
	ms, err := join.NewMainSession(s.reg, s.key, jk, rand.Reader)
	if err != nil {
		return
	}
	defer ms.Close()
	refuse := func(err error) {
		if msg, e := join.EncodeReject(reasonFor(err)); e == nil {
			_ = writeMsg(c, msg)
		}
	}
	raw, err := readMsg(c)
	if err != nil {
		return
	}
	challenge, err := ms.Hello(raw, s.opt.Now())
	if err != nil {
		refuse(err)
		return
	}
	if writeMsg(c, challenge) != nil {
		return
	}
	if raw, err = readMsg(c); err != nil {
		return
	}
	sas, err := ms.Reveal(raw, s.opt.Now())
	if err != nil {
		refuse(err)
		return
	}
	server, _ := id.EncodeID(jk)
	h := sha256.Sum256(append([]byte(ms.TokenID().String()), jk...))
	p := &Pending{
		ID: hex.EncodeToString(h[:8]), Name: ms.JoinerName(), Server: server,
		Emoji: emojiOf(sas), Fingerprint: sas.Fingerprint(), Since: s.opt.Now(), decide: make(chan bool, 1),
	}
	s.mu.Lock()
	s.pending[p.ID] = p
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.pending, p.ID)
		s.mu.Unlock()
	}()
	_ = c.SetDeadline(s.opt.Now().Add(decisionWait + handshakeLimit))
	gone := make(chan struct{})
	go func() {
		var b [1]byte
		_, _ = c.Read(b[:])
		close(gone)
	}()
	var ok bool
	select {
	case ok = <-p.decide:
	case <-gone:
		return
	case <-time.After(decisionWait):
		if msg, e := ms.Reject(join.ReasonTimeout); e == nil {
			_ = writeMsg(c, msg)
		}
		return
	}
	if !ok {
		if msg, e := ms.Reject(join.ReasonDeclined); e == nil {
			_ = writeMsg(c, msg)
		}
		return
	}
	ctx := context.Background()
	epoch, err := s.q.MaxServerEpoch(ctx)
	if err != nil {
		return
	}
	epoch++
	name := s.name(ctx)
	msg, err := ms.Accept(epoch, name, s.opt.Now())
	if err != nil {
		refuse(err)
		return
	}
	if err := s.q.PutServer(ctx, db.PutServerParams{PublicKey: jk, Name: p.Name, Role: RoleMember, Epoch: epoch, Address: c.RemoteAddr().String(), AddedAt: s.opt.Now().Unix()}); err != nil {
		return
	}
	_ = writeMsg(c, msg)
	s.opt.Log.Info("server joined", "server", id.Short(server), "epoch", epoch)
}

func (s *Service) name(ctx context.Context) string {
	n := ""
	if s.opt.Name != nil {
		n = s.opt.Name(ctx)
	}
	if join.CheckName(n) != nil {
		n = "Popcan"
	}
	return n
}

func (s *Service) Pending() []Pending {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Pending, 0, len(s.pending))
	for _, p := range s.pending {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Since.Before(out[j].Since) })
	return out
}

func (s *Service) Decide(pendingID string, accept bool) error {
	s.mu.Lock()
	p, ok := s.pending[pendingID]
	s.mu.Unlock()
	if !ok {
		return ErrNotFound
	}
	select {
	case p.decide <- accept:
		return nil
	default:
		return ErrState
	}
}

func (s *Service) Join(ctx context.Context, text, address string) (Attempt, error) {
	t, err := join.ParseToken(text)
	if err != nil {
		return Attempt{}, err
	}
	var addrs []string
	if address != "" {
		if _, _, err := net.SplitHostPort(address); err != nil {
			return Attempt{}, ErrNoRoute
		}
		addrs = append(addrs, address)
	}
	for _, h := range t.Hints {
		if h.Addr.IsValid() {
			addrs = append(addrs, h.Addr.String())
		}
	}
	if len(addrs) == 0 {
		return Attempt{}, ErrNoRoute
	}
	main, _ := id.EncodeID(t.Main)
	var rb [8]byte
	_, _ = rand.Read(rb[:])
	a := &Attempt{ID: hex.EncodeToString(rb[:]), State: "connecting", Main: main}
	s.mu.Lock()
	if len(s.attempts) >= 32 {
		for k, old := range s.attempts {
			if old.State == "failed" || old.State == "joined" {
				delete(s.attempts, k)
			}
		}
	}
	if len(s.attempts) >= 32 {
		s.mu.Unlock()
		return Attempt{}, ErrState
	}
	s.attempts[a.ID] = a
	s.mu.Unlock()
	name := s.name(ctx)
	s.wg.Go(func() { s.run(context.WithoutCancel(ctx), a, t, addrs, name) })
	return *a, nil
}

func (s *Service) Attempt(attemptID string) (Attempt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.attempts[attemptID]
	if !ok {
		return Attempt{}, ErrNotFound
	}
	return *a, nil
}

func (s *Service) update(a *Attempt, f func(*Attempt)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(a)
}

func (s *Service) run(ctx context.Context, a *Attempt, t join.Token, addrs []string, name string) {
	fail := func(reason string) { s.update(a, func(a *Attempt) { a.State, a.Reason = "failed", reason }) }
	var c *tls.Conn
	for _, addr := range addrs {
		raw, err := s.opt.Dial(ctx, addr)
		if err != nil {
			continue
		}
		tc := tls.Client(raw, clientTLS(s.cert, t.Main))
		_ = tc.SetDeadline(s.opt.Now().Add(handshakeLimit))
		if err := tc.HandshakeContext(ctx); err != nil {
			_ = tc.Close()
			continue
		}
		c = tc
		break
	}
	if c == nil {
		fail("unreachable")
		return
	}
	defer func() { _ = c.Close() }()
	js, hello, err := join.NewJoinerSession(t, t.Main, s.PublicKey(), name, rand.Reader, s.opt.Now())
	if err != nil {
		fail(rejectReason(err))
		return
	}
	if writeMsg(c, hello) != nil {
		fail("unreachable")
		return
	}
	raw, err := readMsg(c)
	if err != nil {
		fail("unreachable")
		return
	}
	reveal, err := js.Challenge(raw)
	if err != nil {
		fail(rejectReason(err))
		return
	}
	if writeMsg(c, reveal) != nil {
		fail("unreachable")
		return
	}
	sas, _ := js.SAS()
	s.update(a, func(a *Attempt) { a.State, a.Emoji, a.Fingerprint = "compare", emojiOf(sas), sas.Fingerprint() })
	_ = c.SetDeadline(s.opt.Now().Add(decisionWait + handshakeLimit))
	if raw, err = readMsg(c); err != nil {
		fail("timeout")
		return
	}
	res, err := js.Result(raw)
	if err != nil {
		fail(rejectReason(err))
		return
	}
	if err := s.q.PutServer(ctx, db.PutServerParams{PublicKey: t.Main, Name: res.MainName, Role: RoleMain, Epoch: res.Epoch, Address: c.RemoteAddr().String(), AddedAt: s.opt.Now().Unix()}); err != nil {
		fail("storage")
		return
	}
	s.update(a, func(a *Attempt) { a.State, a.MainName = "joined", res.MainName })
}

func rejectReason(err error) string {
	if re, ok := errors.AsType[*join.RejectError](err); ok {
		return string(re.Reason)
	}
	if errors.Is(err, join.ErrExpired) {
		return string(join.ReasonExpired)
	}
	return string(join.ReasonInvalid)
}
