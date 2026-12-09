package peers

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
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
	"strings"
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
	maxSessions    = 16
	RoleMain       = "main"
	RoleMember     = "member"
)

var (
	ErrNotFound = errors.New("peers: not found")
	ErrNoRoute  = errors.New("peers: no address to reach the main server")
	ErrState    = errors.New("peers: wrong state")
	ErrRelayOff = errors.New("peers: the token needs the relay, which is off on this server")
	ErrCodes    = errors.New("peers: the confirmed codes are not the ones of this join")
	ErrRole     = errors.New("peers: a server has at most one main server, and a main server joins no other")
	ErrExpired  = errors.New("peers: the sync token expired before the approval")
	ErrGone     = errors.New("peers: the joining server left before the approval")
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
	result      chan error
	done        chan struct{}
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
	q        *db.Queries
	opt      Options
	keyMu    sync.RWMutex
	key      ed25519.PrivateKey
	cert     tls.Certificate
	reg      *join.Registry
	sessions chan struct{}
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup

	doorMu   sync.Mutex
	rosterMu sync.Mutex
	ln       net.Listener
	relayLn  net.Listener

	mu       sync.Mutex
	relay    Relay
	mesh     func(net.Conn, ed25519.PublicKey) bool
	changed  []func()
	rekeyed  []func(ed25519.PrivateKey)
	next     *nextKey
	pending  map[string]*Pending
	attempts map[string]*Attempt
	tokens   map[string]time.Time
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
	run, cancel := context.WithCancel(context.Background())
	return &Service{
		q: q, opt: opt, key: key, cert: cert, ctx: run, cancel: cancel,
		sessions: make(chan struct{}, maxSessions),
		reg:      join.NewRegistry(join.Config{}),
		pending:  map[string]*Pending{},
		attempts: map[string]*Attempt{},
		tokens:   map[string]time.Time{},
	}, nil
}

func (s *Service) private() ed25519.PrivateKey {
	s.keyMu.RLock()
	defer s.keyMu.RUnlock()
	return s.key
}

func (s *Service) certificate() tls.Certificate {
	s.keyMu.RLock()
	defer s.keyMu.RUnlock()
	return s.cert
}

func (s *Service) serverConfig() *tls.Config {
	c := serverTLS(tls.Certificate{})
	c.Certificates = nil
	c.GetCertificate = func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		cert := s.certificate()
		return &cert, nil
	}
	return c
}

func (s *Service) PublicKey() ed25519.PublicKey { return s.private().Public().(ed25519.PublicKey) }

func (s *Service) EndpointKey() ed25519.PrivateKey { return slices.Clone(s.private()) }

func (s *Service) Sign(msg []byte) []byte { return ed25519.Sign(s.private(), msg) }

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
	s.notify()
	return nil
}

func (s *Service) roles(ctx context.Context) (main ed25519.PublicKey, members int, err error) {
	rows, err := s.q.ListServers(ctx)
	if err != nil {
		return nil, 0, err
	}
	for _, r := range rows {
		if r.Role == RoleMain {
			main = r.PublicKey
		} else {
			members++
		}
	}
	return main, members, nil
}

func (s *Service) canAdmit(ctx context.Context, joiner ed25519.PublicKey) error {
	main, _, err := s.roles(ctx)
	if err != nil {
		return err
	}
	if main != nil || joiner.Equal(s.PublicKey()) {
		return ErrRole
	}
	return nil
}

func (s *Service) canJoin(ctx context.Context, target ed25519.PublicKey) error {
	main, members, err := s.roles(ctx)
	if err != nil {
		return err
	}
	if members > 0 || main != nil && !main.Equal(target) {
		return ErrRole
	}
	return nil
}

func (s *Service) putServer(ctx context.Context, p db.PutServerParams) error {
	n, err := s.q.PutServer(ctx, p)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrRole
	}
	return nil
}

type Token struct {
	ID        string    `json:"id"`
	Text      string    `json:"text"`
	Expires   time.Time `json:"expires"`
	Relay     bool      `json:"relay" doc:"The token leads through the popcan.app relay"`
	Addresses int       `json:"addresses" doc:"Addresses in the token; with none and no relay the other server needs one typed in"`
}

func (s *Service) hints(ctx context.Context) []join.Hint {
	var out []join.Hint
	if r := s.relayOn(ctx); r != nil {
		if home := r.Home(ctx); strings.HasPrefix(home, "https://") {
			out = append(out, join.Hint{Relay: home})
		}
	}
	if s.opt.Address != nil {
		for _, a := range s.opt.Address(ctx) {
			if len(out) < join.MaxHints {
				out = append(out, join.Hint{Addr: a})
			}
		}
	}
	return out
}

func (s *Service) NewToken(ctx context.Context) (Token, error) {
	if main, _, err := s.roles(ctx); err != nil {
		return Token{}, err
	} else if main != nil {
		return Token{}, ErrRole
	}
	s.doorMu.Lock()
	defer s.doorMu.Unlock()
	if err := s.open(ctx); err != nil {
		return Token{}, err
	}
	defer s.closeIdle()
	now := s.opt.Now()
	hints := s.hints(ctx)
	t, err := join.NewToken(s.PublicKey(), rand.Reader, now, TokenTTL, hints)
	for err != nil && len(hints) > 0 && (errors.Is(err, join.ErrHint) || errors.Is(err, join.ErrToken)) {
		hints = hints[:len(hints)-1]
		t, err = join.NewToken(s.PublicKey(), rand.Reader, now, TokenTTL, hints)
	}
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
	out := Token{ID: t.ID().String(), Text: text, Expires: t.ExpiresAt()}
	for _, h := range t.Hints {
		if h.Relay != "" {
			out.Relay = true
		} else {
			out.Addresses++
		}
	}
	s.mu.Lock()
	s.tokens[out.ID] = t.ExpiresAt()
	s.mu.Unlock()
	return out, nil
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
	s.spend(tokenID)
	s.Sweep()
	return nil
}

func (s *Service) spend(tokenID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.tokens, tokenID)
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

func (s *Service) serve(c net.Conn, jk ed25519.PublicKey, address string) {
	stop := context.AfterFunc(s.ctx, func() { _ = c.Close() })
	defer stop()
	ms, err := join.NewMainSession(s.reg, s.private(), jk, rand.Reader)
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
	if err := s.canAdmit(context.Background(), jk); err != nil {
		refuse(err)
		return
	}
	server, _ := id.EncodeID(jk)
	tokenID := ms.TokenID().String()
	h := sha256.Sum256(append([]byte(tokenID+sas.Fingerprint()), jk...))
	p := &Pending{
		ID: hex.EncodeToString(h[:8]), Name: ms.JoinerName(), Server: server,
		Emoji: emojiOf(sas), Fingerprint: sas.Fingerprint(), Since: s.opt.Now(), decide: make(chan bool, 1),
		result: make(chan error, 1), done: make(chan struct{}),
	}
	s.mu.Lock()
	s.pending[p.ID] = p
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.pending, p.ID)
		s.mu.Unlock()
		close(p.done)
		s.Sweep()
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
	case <-s.ctx.Done():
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
		p.result <- nil
		return
	}
	msg, epoch, err := s.admit(ms, jk, p.Name, address, tokenID)
	if err != nil {
		refuse(err)
		if errors.Is(err, join.ErrExpired) {
			err = ErrExpired
		}
		p.result <- err
		return
	}
	p.result <- nil
	_ = writeMsg(c, msg)
	s.opt.Log.Info("server joined", "server", id.Short(server), "epoch", epoch)
	s.notify()
}

func (s *Service) admit(ms *join.MainSession, jk ed25519.PublicKey, name, address, tokenID string) ([]byte, int64, error) {
	ctx := context.Background()
	s.rosterMu.Lock()
	defer s.rosterMu.Unlock()
	if err := s.canAdmit(ctx, jk); err != nil {
		return nil, 0, err
	}
	epoch, err := s.q.MaxServerEpoch(ctx)
	if err != nil {
		return nil, 0, err
	}
	epoch++
	msg, err := ms.Accept(epoch, s.name(ctx), s.opt.Now())
	if err != nil {
		return nil, 0, err
	}
	s.spend(tokenID)
	if err := s.putServer(ctx, db.PutServerParams{PublicKey: jk, Name: name, Role: RoleMember, Epoch: epoch, Address: address, AddedAt: s.opt.Now().Unix()}); err != nil {
		return nil, 0, err
	}
	return msg, epoch, nil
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

func (s *Service) Decide(ctx context.Context, pendingID string, accept bool, fingerprint string) error {
	s.mu.Lock()
	p, ok := s.pending[pendingID]
	s.mu.Unlock()
	if !ok {
		return ErrNotFound
	}
	if accept && subtle.ConstantTimeCompare([]byte(fingerprint), []byte(p.Fingerprint)) != 1 {
		return ErrCodes
	}
	select {
	case p.decide <- accept:
	default:
		return ErrState
	}
	select {
	case err := <-p.result:
		return err
	case <-p.done:
		select {
		case err := <-p.result:
			return err
		default:
			return ErrGone
		}
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) Join(ctx context.Context, text, address string) (Attempt, error) {
	t, err := join.ParseToken(text)
	if err != nil {
		return Attempt{}, err
	}
	ways, err := s.ways(ctx, t, address)
	if err != nil {
		return Attempt{}, err
	}
	if err := s.canJoin(ctx, t.Main); err != nil {
		return Attempt{}, err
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
	snap := *a
	s.mu.Unlock()
	name := s.name(ctx)
	s.wg.Go(func() { s.run(s.ctx, a, t, ways, name) })
	return snap, nil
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

func (s *Service) run(ctx context.Context, a *Attempt, t join.Token, ways []way, name string) {
	fail := func(reason string) { s.update(a, func(a *Attempt) { a.State, a.Reason = "failed", reason }) }
	c, address, err := s.reach(ctx, t, ways)
	if err != nil {
		if errors.Is(err, ErrRelayOff) {
			fail("relay")
		} else {
			fail("unreachable")
		}
		return
	}
	defer func() { _ = c.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	_ = c.SetDeadline(s.opt.Now().Add(handshakeLimit))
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
	if err := s.storeMain(ctx, t.Main, res, address); err != nil {
		if errors.Is(err, ErrRole) {
			fail("role")
		} else {
			fail("storage")
		}
		return
	}
	s.update(a, func(a *Attempt) { a.State, a.MainName = "joined", res.MainName })
	s.notify()
}

func (s *Service) storeMain(ctx context.Context, main ed25519.PublicKey, res join.Accepted, address string) error {
	s.rosterMu.Lock()
	defer s.rosterMu.Unlock()
	if err := s.canJoin(ctx, main); err != nil {
		return err
	}
	return s.putServer(ctx, db.PutServerParams{PublicKey: main, Name: res.MainName, Role: RoleMain, Epoch: res.Epoch, Address: address, AddedAt: s.opt.Now().Unix()})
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
