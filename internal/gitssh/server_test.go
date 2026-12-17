package gitssh

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"errors"
	"log/slog"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/settings"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

func signer(t testing.TB) ssh.Signer {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	s, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func line(k ssh.PublicKey) string { return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k))) }

type bench struct {
	a       *Access
	st      *settings.Store
	secrets *memory.Store
	key     ssh.Signer
	id      string
}

func access(t *testing.T, l Limits, repo Repository) bench {
	t.Helper()
	db, err := store.Open(t.Context(), storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	st := settings.New(db.Q, time.Now, settings.Builtin)
	sec := memory.New()
	b := bench{st: st, secrets: sec, key: signer(t), a: NewAccess(NewKeys(db.Q, sec, time.Now), repo, st, l, slog.New(slog.DiscardHandler))}
	k, err := b.a.Add(t.Context(), "Laptop", line(b.key.PublicKey()))
	if err != nil {
		t.Fatal(err)
	}
	b.id = k.ID
	t.Cleanup(func() {
		b.a.server.Close()
		_ = db.Close()
	})
	return b
}

func (b bench) open(t *testing.T) {
	t.Helper()
	if err := b.a.server.Listen(t.Context(), "127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
}

func (b bench) dial(user string, keys ...ssh.Signer) (*ssh.Client, error) {
	return ssh.Dial("tcp", b.a.Addr().String(), &ssh.ClientConfig{
		User: user, Auth: []ssh.AuthMethod{ssh.PublicKeys(keys...)}, HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: 10 * time.Second, //nolint:gosec // the test server
	})
}

func (b bench) must(t *testing.T) *ssh.Client {
	t.Helper()
	c, err := b.dial(User, b.key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestOnlyTheOwnersKeyGetsIn(t *testing.T) {
	t.Parallel()
	b := access(t, Limits{}, &repo{})
	b.open(t)
	for name, f := range map[string]func() (*ssh.Client, error){
		"another key":  func() (*ssh.Client, error) { return b.dial(User, signer(t)) },
		"another user": func() (*ssh.Client, error) { return b.dial("root", b.key) },
		"no key":       func() (*ssh.Client, error) { return b.dial(User) },
		"a password": func() (*ssh.Client, error) {
			return ssh.Dial("tcp", b.a.Addr().String(), &ssh.ClientConfig{User: User, Auth: []ssh.AuthMethod{ssh.Password("x")}, HostKeyCallback: ssh.InsecureIgnoreHostKey()}) //nolint:gosec // the test server
		},
	} {
		if c, err := f(); err == nil {
			_ = c.Close()
			t.Errorf("%s got in", name)
		}
	}
	if _, err := b.dial(User, signer(t), b.key); err != nil {
		t.Error("the second key of an agent is not tried:", err)
	}
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		keys, err := b.a.List(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if keys[0].LastUsedAt != 0 {
			return
		}
		if time.Now().After(end) {
			t.Fatal("the use of the key was not recorded", keys)
		}
	}
}

func TestNothingButGit(t *testing.T) {
	t.Parallel()
	b := access(t, Limits{}, &repo{})
	b.open(t)
	c := b.must(t)
	if _, err := c.Dial("tcp", "127.0.0.1:80"); err == nil {
		t.Error("a port was forwarded")
	}
	if _, err := c.Listen("tcp", "127.0.0.1:0"); err == nil {
		t.Error("a port was opened for the client")
	}
	if ok, _, err := c.SendRequest("auth-agent-req@openssh.com", true, nil); ok || err != nil {
		t.Error("a request of the connection was taken", err)
	}
	s, err := c.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if s.Setenv("GIT_PROTOCOL", "version=2") == nil || s.RequestPty("xterm", 10, 10, nil) == nil || s.RequestSubsystem("sftp") == nil {
		t.Error("the session gives more than git")
	}
	var stderr bytes.Buffer
	s.Stderr = &stderr
	if err := s.Run("cat /etc/passwd"); err == nil || !strings.Contains(stderr.String(), "only git clone") {
		t.Error(stderr.String(), err)
	}
	if _, err := c.NewSession(); err == nil {
		t.Error("a second command was taken")
	}

	s, err = b.must(t).NewSession()
	if err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	s.Stderr = &stderr
	if err := s.Shell(); err != nil {
		t.Fatal(err)
	}
	if err := s.Wait(); err == nil || !strings.Contains(stderr.String(), "There is no shell here") {
		t.Error(stderr.String(), err)
	}

	s, err = b.must(t).NewSession()
	if err != nil {
		t.Fatal(err)
	}
	s.Stdin = strings.NewReader("0000")
	if out, err := s.Output("git-upload-pack '/workspace.git'"); err != nil || !strings.Contains(string(out), "refs/heads/main") {
		t.Errorf("%q %v", out, err)
	}
}

func TestOffUntilTurnedOn(t *testing.T) {
	t.Parallel()
	b := access(t, Limits{}, &repo{})
	ctx := t.Context()
	b.a.Follow(ctx)
	st, err := b.a.State(ctx)
	if err != nil || st.Enabled || st.Listening || st.Fingerprint != "" || st.Port != 2222 || len(st.Keys) != 1 {
		t.Fatalf("%+v %v", st, err)
	}
	if b.secrets.Len() != 0 {
		t.Error("a host key was made before it was needed")
	}

	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	if err := errors.Join(b.st.Set(ctx, KeyPort, port), b.st.Set(ctx, KeyEnabled, "true")); err != nil {
		t.Fatal(err)
	}
	b.a.Follow(ctx)
	if st, _ := b.a.State(ctx); st.Listening || st.Error != "the port could not be opened" {
		t.Errorf("%+v", st)
	}
	_ = ln.Close()
	b.a.Follow(ctx)
	first, _ := b.a.State(ctx)
	if !first.Listening || first.Error != "" || !strings.HasPrefix(first.Fingerprint, "SHA256:") {
		t.Fatalf("%+v", first)
	}
	if err := b.st.Set(ctx, KeyEnabled, "false"); err != nil {
		t.Fatal(err)
	}
	b.a.Follow(ctx)
	if st, _ := b.a.State(ctx); st.Listening || st.Fingerprint != first.Fingerprint {
		t.Errorf("%+v", st)
	}
	if b.secrets.Len() != 1 {
		t.Error("the host key was not made once")
	}
}

func TestRunFollowsTheSwitch(t *testing.T) {
	t.Parallel()
	b := access(t, Limits{}, &repo{})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		b.a.Run(ctx, time.Hour)
	}()
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	_ = ln.Close()
	if err := errors.Join(b.st.Set(ctx, KeyPort, port), b.st.Set(ctx, KeyEnabled, "true")); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(20 * time.Second); b.a.Addr() == nil; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the port did not open")
		}
	}
	cancel()
	<-done
	if b.a.Addr() != nil {
		t.Error("the port stays open")
	}
}

func TestARemovedKeyIsCutOff(t *testing.T) {
	t.Parallel()
	b := access(t, Limits{}, &repo{})
	b.open(t)
	c := b.must(t)
	if err := b.a.Delete(t.Context(), b.id); err != nil {
		t.Fatal(err)
	}
	if err := c.Wait(); err == nil {
		t.Error("the connection ended without a reason")
	}
	if _, err := b.dial(User, b.key); err == nil {
		t.Error("a removed key got in")
	}
	if err := b.a.Delete(t.Context(), b.id); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
}

func TestConnectionLimits(t *testing.T) {
	t.Parallel()
	b := access(t, Limits{Conns: 2}, &repo{})
	b.open(t)
	one := b.must(t)
	b.must(t)
	if _, err := b.dial(User, b.key); err == nil {
		t.Error("a third connection got in")
	}
	_ = one.Close()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if c, err := b.dial(User, b.key); err == nil {
			_ = c.Close()
			break
		}
		if time.Now().After(end) {
			t.Fatal("a place was not freed")
		}
	}

	f := access(t, Limits{Failed: 2, PerMinute: 100}, &repo{})
	now := time.Now()
	f.a.server.o.Now = func() time.Time { return now }
	f.open(t)
	for range 2 {
		if _, err := f.dial(User, signer(t)); err == nil {
			t.Fatal("a wrong key got in")
		}
	}
	blocked := false
	for end := time.Now().Add(20 * time.Second); !blocked && time.Now().Before(end); {
		c, err := f.dial(User, f.key)
		if blocked = err != nil; !blocked {
			_ = c.Close()
		}
	}
	if !blocked {
		t.Error("failed attempts have no limit")
	}

	p := access(t, Limits{PerMinute: 1}, &repo{})
	p.a.server.o.Now = func() time.Time { return now }
	p.open(t)
	p.must(t)
	if _, err := p.dial(User, p.key); err == nil {
		t.Error("connections have no limit")
	}
}

func TestSlowClientsAreDropped(t *testing.T) {
	t.Parallel()
	b := access(t, Limits{Handshake: 200 * time.Millisecond}, &repo{})
	b.open(t)
	c, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", b.a.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	buf := make([]byte, 4096)
	for {
		if _, err = c.Read(buf); err != nil {
			break
		}
	}
	if ne, ok := errors.AsType[net.Error](err); ok && ne.Timeout() {
		t.Error("a client that says nothing stays")
	}

	i := access(t, Limits{Idle: 200 * time.Millisecond}, &repo{})
	i.open(t)
	done := make(chan struct{})
	conn := i.must(t)
	go func() {
		_ = conn.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Error("an idle connection stays")
	}
}

func TestHostKeyIsKept(t *testing.T) {
	t.Parallel()
	b := access(t, Limits{}, &repo{})
	ctx := t.Context()
	one, err := b.a.Signer(ctx)
	if err != nil {
		t.Fatal(err)
	}
	two, err := b.a.Signer(ctx)
	if err != nil || line(one.PublicKey()) != line(two.PublicKey()) {
		t.Fatal("the host key changed", err)
	}
	row, _ := b.a.q.GetGitHost(ctx)
	if strings.Contains(row.PublicKey, "PRIVATE") {
		t.Error("the private key is in the database")
	}
	if err := b.secrets.Delete(ctx, row.SecretID); err != nil {
		t.Fatal(err)
	}
	if three, err := b.a.Signer(ctx); err != nil || line(three.PublicKey()) == line(one.PublicKey()) {
		t.Error("no new key after the old one was deleted", err)
	}
}

func TestKeys(t *testing.T) {
	t.Parallel()
	b := access(t, Limits{}, &repo{})
	ctx := t.Context()
	if _, err := b.a.Add(ctx, "", line(b.key.PublicKey())+" again"); !errors.Is(err, ErrExists) {
		t.Error(err)
	}
	k, err := b.a.Add(ctx, " ", line(signer(t).PublicKey())+" ada@home\u202e")
	if err != nil || k.Name != "ada@home" || k.Type != "ssh-ed25519" {
		t.Error(k, err)
	}
	for range MaxKeys - 2 {
		if _, err := b.a.Add(ctx, "x", line(signer(t).PublicKey())); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.a.Add(ctx, "x", line(signer(t).PublicKey())); !errors.Is(err, ErrFull) {
		t.Error(err)
	}
}

func TestParseKey(t *testing.T) {
	t.Parallel()
	pub := func(k any) string {
		p, err := ssh.NewPublicKey(k)
		if err != nil {
			t.Fatal(err)
		}
		return line(p)
	}
	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	strong, _ := rsa.GenerateKey(rand.Reader, 2048)
	for _, s := range []string{pub(&ec.PublicKey), pub(&strong.PublicKey), line(signer(t).PublicKey()) + " a comment"} {
		if _, _, err := ParseKey(s); err != nil {
			t.Error(err)
		}
	}
	weak := &rsa.PublicKey{N: new(big.Int).Lsh(big.NewInt(1), 1023), E: 65537}
	old := "ssh-dss " + base64.StdEncoding.EncodeToString(ssh.Marshal(struct {
		Name       string
		P, Q, G, Y *big.Int
	}{"ssh-dss", weak.N, big.NewInt(7), big.NewInt(2), big.NewInt(3)}))
	ca, user := signer(t), signer(t)
	cert := &ssh.Certificate{Key: user.PublicKey(), CertType: ssh.UserCert, ValidPrincipals: []string{User}, ValidBefore: ssh.CertTimeInfinity}
	if err := cert.SignCert(rand.Reader, ca); err != nil {
		t.Fatal(err)
	}
	good := line(user.PublicKey())
	for name, s := range map[string]string{
		"weak RSA": pub(weak), "DSA": old, "certificate": line(cert), "options": `command="ls" ` + good, "two": good + "\n" + good,
		"private": "-----BEGIN OPENSSH PRIVATE KEY-----", "empty": "", "nonsense": "ssh-ed25519 AAAA", "long": good + strings.Repeat("x", MaxKeyBytes),
	} {
		if _, _, err := ParseKey(s); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func FuzzParseKey(f *testing.F) {
	f.Add(line(signer(f).PublicKey()) + " me")
	f.Add("ssh-rsa AAAAB3NzaC1yc2E=")
	f.Fuzz(func(t *testing.T, s string) {
		k, _, err := ParseKey(s)
		if err != nil {
			return
		}
		again, _, err := ParseKey(line(k))
		if err != nil || line(again) != line(k) {
			t.Fatal("a key does not survive being stored")
		}
	})
}

// TestStrangersTakeNoPlace: whoever opens connections and says nothing must not keep the owner out.
func TestStrangersTakeNoPlace(t *testing.T) {
	t.Parallel()
	b := access(t, Limits{Conns: 2, Waiting: 3, PerMinute: 1000, Handshake: time.Minute}, &repo{})
	b.open(t)
	for range 10 {
		c, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", b.a.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
	}
	for range 2 {
		b.must(t)
	}
	if _, err := b.dial(User, b.key); err == nil {
		t.Error("more signed-in connections than allowed")
	}
	b.a.server.mu.Lock()
	n := len(b.a.server.conns)
	b.a.server.mu.Unlock()
	if n > 5 {
		t.Error("strangers have no limit:", n)
	}
}
