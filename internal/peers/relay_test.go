package peers

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/contracts/join"
	"github.com/popcan-app/contracts/relay"
)

type fabric struct {
	mu   sync.Mutex
	open map[relay.EndpointID]*fakeListener
}

type fakeRelay struct {
	f    *fabric
	self relay.EndpointID
	home string

	mu    sync.Mutex
	off   bool
	dials []string
}

type fakeConn struct {
	net.Conn
	remote relay.EndpointID
}

func (c fakeConn) RemoteID() relay.EndpointID { return c.remote }

type fakeListener struct {
	conns chan net.Conn
	done  chan struct{}
	close func()
}

func (l *fakeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}
func (l *fakeListener) Close() error   { l.close(); return nil }
func (l *fakeListener) Addr() net.Addr { return &net.UnixAddr{} }

func (r *fakeRelay) On(context.Context) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return !r.off
}

func (r *fakeRelay) Home(context.Context) string { return r.home }

func (r *fakeRelay) Listen() (net.Listener, error) {
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	l := &fakeListener{conns: make(chan net.Conn), done: make(chan struct{})}
	l.close = sync.OnceFunc(func() {
		close(l.done)
		r.f.mu.Lock()
		defer r.f.mu.Unlock()
		delete(r.f.open, r.self)
	})
	r.f.open[r.self] = l
	return l, nil
}

func (r *fakeRelay) Dial(_ context.Context, main ed25519.PublicKey, url string) (net.Conn, error) {
	r.mu.Lock()
	r.dials = append(r.dials, url)
	r.mu.Unlock()
	if strings.Contains(url, "forged") {
		return nil, errors.New("not in the signed map")
	}
	r.f.mu.Lock()
	l := r.f.open[relay.EndpointID(main)]
	r.f.mu.Unlock()
	if l == nil {
		return nil, errors.New("unreachable")
	}
	a, b := net.Pipe()
	select {
	case l.conns <- fakeConn{b, r.self}:
		return a, nil
	case <-l.done:
		return nil, errors.New("unreachable")
	}
}

func (f *fabric) listening(s *Service) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.open[relay.EndpointID(s.PublicKey())] != nil
}

func (f *fabric) join(s *Service) *fakeRelay {
	r := &fakeRelay{f: f, self: relay.EndpointID(s.PublicKey()), home: "https://relay.example.test/"}
	s.SetRelay(r)
	return r
}

func TestJoinOverRelay(t *testing.T) {
	ctx := context.Background()
	f := &fabric{open: map[relay.EndpointID]*fakeListener{}}
	main, member := newService(t, "Home"), newService(t, "Office")
	f.join(main)
	mr := f.join(member)
	var changes sync.WaitGroup
	changes.Add(2)
	main.OnChange(changes.Done)
	member.OnChange(changes.Done)
	if f.listening(main) || main.RelayState(ctx) != RelayOn {
		t.Fatal("listening without a token")
	}
	tok, err := main.NewToken(ctx)
	if err != nil || !tok.Relay || tok.Addresses != 0 || !f.listening(main) {
		t.Fatalf("%v %v", err, tok.Relay)
	}
	a, err := member.Join(ctx, tok.Text, "")
	if err != nil {
		t.Fatal(err)
	}
	cmp := waitState(t, member, a.ID, "compare", "failed")
	p := waitPending(t, main)
	if cmp.Fingerprint != p.Fingerprint || !slices.Equal(cmp.Emoji, p.Emoji) || p.Server != member.ID() {
		t.Fatal("different codes")
	}
	for _, wrong := range []string{"", "0000-0000", strings.ToLower(p.Fingerprint) + " "} {
		if err := main.Decide(context.Background(), p.ID, true, wrong); !errors.Is(err, ErrCodes) {
			t.Fatalf("approved with %q: %v", wrong, err)
		}
	}
	if err := main.Decide(context.Background(), p.ID, true, p.Fingerprint); err != nil {
		t.Fatal(err)
	}
	waitState(t, member, a.ID, "joined")
	changes.Wait()
	if !slices.Equal(mr.dials, []string{"https://relay.example.test/"}) {
		t.Fatalf("dials %v", mr.dials)
	}
	for _, s := range []*Service{main, member} {
		if l, _ := s.Servers(ctx); len(l) != 1 || l[0].Address != "" {
			t.Fatalf("%+v", l)
		}
	}
	waitClosed(t, main)
	if f.listening(main) {
		t.Fatal("the relay still accepts joins")
	}
	again, err := member.Join(ctx, tok.Text, "")
	if err != nil {
		t.Fatal(err)
	}
	if v := waitState(t, member, again.ID, "failed", "compare"); v.Reason != "unreachable" {
		t.Fatalf("a spent token: %+v", v)
	}
	_, _ = main.NewToken(ctx)
	again, _ = member.Join(ctx, tok.Text, "")
	if v := waitState(t, member, again.ID, "failed", "compare"); v.Reason != "invalid" {
		t.Fatalf("a replayed token: %+v", v)
	}
}

func tokenFor(t *testing.T, s *Service, hints ...join.Hint) string {
	t.Helper()
	tok, err := join.NewToken(s.PublicKey(), bytes.NewReader(make([]byte, 64)), time.Now(), TokenTTL, hints)
	if err != nil {
		t.Fatal(err)
	}
	text, err := join.EncodeToken(tok)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestWays(t *testing.T) {
	ctx := context.Background()
	f := &fabric{open: map[relay.EndpointID]*fakeListener{}}
	main, member := newService(t, "Home"), newService(t, "Office")
	addr := netip.MustParseAddrPort("192.0.2.7:7443")
	both := tokenFor(t, main, join.Hint{Relay: "https://relay.example.test/"}, join.Hint{Addr: addr})
	onlyRelay := tokenFor(t, main, join.Hint{Relay: "https://relay.example.test/"})
	bare := tokenFor(t, main)
	ways := func(text, typed string) ([]way, error) {
		tok, err := join.ParseToken(text)
		if err != nil {
			t.Fatal(err)
		}
		return member.ways(ctx, tok, typed)
	}
	direct := way{address: addr.String()}
	if w, err := ways(both, ""); err != nil || !slices.Equal(w, []way{direct}) {
		t.Fatalf("relay off: %v %v", w, err)
	}
	if _, err := ways(onlyRelay, ""); !errors.Is(err, ErrRelayOff) {
		t.Fatal(err)
	}
	if _, err := ways(bare, ""); !errors.Is(err, ErrNoRoute) {
		t.Fatal(err)
	}
	r := f.join(member)
	hinted := way{relay: "https://relay.example.test/"}
	if w, err := ways(both, "box.example:7443"); err != nil || !slices.Equal(w, []way{{address: "box.example:7443"}, hinted, direct, {}}) {
		t.Fatalf("relay on: %v %v", w, err)
	}
	if w, err := ways(bare, ""); err != nil || !slices.Equal(w, []way{{}}) {
		t.Fatalf("no hints: %v %v", w, err)
	}
	if _, err := ways(bare, "no port"); !errors.Is(err, ErrNoRoute) {
		t.Fatal(err)
	}
	f.join(main)
	if _, err := main.NewToken(ctx); err != nil {
		t.Fatal(err)
	}
	a, err := member.Join(ctx, tokenFor(t, main, join.Hint{Relay: "https://forged.example.test/"}), "")
	if err != nil {
		t.Fatal(err)
	}
	if v := waitState(t, member, a.ID, "failed", "compare"); v.Reason != "invalid" || len(r.dials) != 2 {
		t.Fatalf("forged relay: %+v, dials %v", v, r.dials)
	}
}

func TestRelayOffDialsNothing(t *testing.T) {
	ctx := context.Background()
	f := &fabric{open: map[relay.EndpointID]*fakeListener{}}
	main, member := newService(t, "Home"), newService(t, "Office")
	r, mr := f.join(main), f.join(member)
	r.off, mr.off = true, true
	tok, err := main.NewToken(ctx)
	if err != nil || tok.Relay || f.listening(main) || main.RelayState(ctx) != RelayOff {
		t.Fatalf("%v %+v", err, tok.Relay)
	}
	a, err := member.Join(ctx, tok.Text, main.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, member, a.ID, "compare")
	if len(mr.dials) != 0 {
		t.Fatal("dialed through the relay")
	}
}

func TestHostileJoinFramesOverRelay(t *testing.T) {
	ctx := context.Background()
	f := &fabric{open: map[relay.EndpointID]*fakeListener{}}
	main, evil := newService(t, "Home"), newService(t, "Evil")
	f.join(main)
	er := f.join(evil)
	tok, err := main.NewToken(ctx)
	if err != nil {
		t.Fatal(err)
	}
	token, _ := join.ParseToken(tok.Text)
	hello := func(key ed25519.PublicKey) []byte {
		_, msg, err := join.NewJoinerSession(token, token.Main, key, "Office", rnd{}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return msg
	}
	frame := func(b []byte) []byte { return append(binary.BigEndian.AppendUint32(nil, uint32(len(b))), b...) }
	stolen := newService(t, "Office").PublicKey()
	own := frame(hello(evil.PublicKey()))
	for name, c := range map[string]struct {
		send   [][]byte
		reason string
	}{
		"another key's hello": {[][]byte{frame(hello(stolen))}, "invalid"},
		"reveal first":        {[][]byte{frame([]byte(`{"nonce":"` + strings.Repeat("A", 43) + `","type":"reveal","v":1}`))}, "invalid"},
		"hello twice":         {[][]byte{own, own}, "invalid"},
		"oversized":           {[][]byte{{0xff, 0xff, 0xff, 0xff}}, ""},
		"empty frame":         {[][]byte{{0, 0, 0, 0}}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			c2, err := er.Dial(ctx, main.PublicKey(), "")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = c2.Close() }()
			_ = c2.SetDeadline(time.Now().Add(5 * time.Second))
			var last []byte
			for _, b := range c.send {
				if _, err := c2.Write(b); err != nil {
					break
				}
				if last, err = readMsg(c2); err != nil {
					break
				}
			}
			if c.reason == "" {
				if len(last) != 0 {
					t.Fatalf("answered %s", last)
				}
			} else if !bytes.Contains(last, []byte(`"reason":"`+c.reason+`"`)) {
				t.Fatalf("answer %s", last)
			}
			if len(main.Pending()) != 0 {
				t.Fatal("the owner was asked")
			}
		})
	}
}

type rnd struct{}

func (rnd) Read(b []byte) (int, error) {
	for i := range b {
		b[i] = 7
	}
	return len(b), nil
}

func TestJoinSessionsAreBounded(t *testing.T) {
	ctx := context.Background()
	f := &fabric{open: map[relay.EndpointID]*fakeListener{}}
	main, evil := newService(t, "Home"), newService(t, "Evil")
	f.join(main)
	er := f.join(evil)
	if _, err := main.NewToken(ctx); err != nil {
		t.Fatal(err)
	}
	for range maxSessions {
		c, err := er.Dial(ctx, main.PublicKey(), "")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }()
	}
	c, err := er.Dial(ctx, main.PublicKey(), "")
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("one session too many stayed open: %v", err)
	}
	done := make(chan struct{})
	go func() { _ = main.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("closing waits for idle joiners")
	}
}
