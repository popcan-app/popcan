package places

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/dialguard"
)

const (
	knockLimit = 10 * time.Second
	// doorLimit leaves time for a new access token and a second try.
	doorLimit  = 40 * time.Second
	maxHostKey = 16 << 10
	keyComment = "popcan-backup"
)

var (
	// ErrAddress is a name that leads to this server or to an address no place may have.
	ErrAddress = errors.New("places: this address is not allowed for a place")
	// ErrProtocol is an address where something else answers.
	ErrProtocol    = errors.New("places: something else answers at this address")
	ErrCertificate = errors.New("places: the certificate of this address is not trusted")
	// ErrSignIn is a user, key or password the SFTP server does not take.
	ErrSignIn = errors.New("places: the server did not accept the sign-in")
	// ErrNoSFTP is a server that lets the user in and gives no files.
	ErrNoSFTP = errors.New("places: the server offers no SFTP")
)

// plainKeys leaves out certificates: they change when renewed, and no server prints their fingerprint.
var plainKeys = []string{
	ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256,
}

type HostKey struct {
	// Line goes into Place.HostKey when the owner accepts it.
	Line        string `json:"line"`
	Fingerprint string `json:"fingerprint"`
}

func newKey() (engine.Secret, error) {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return engine.Secret{}, err
	}
	block, err := ssh.MarshalPrivateKey(private, keyComment)
	if err != nil {
		return engine.Secret{}, err
	}
	return engine.NewSecret(string(pem.EncodeToMemory(block))), nil
}

func publicLine(key engine.Secret) (string, error) {
	s, err := ssh.ParsePrivateKey([]byte(key.Open()))
	if err != nil {
		return "", ErrInvalid
	}
	return line(s.PublicKey()) + " " + keyComment, nil
}

func line(k ssh.PublicKey) string { return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k))) }

func hostPort(h string, port int) string { return net.JoinHostPort(h, strconv.Itoa(port)) }

// Look asks an SFTP server for its key, for the owner to compare. It sends nothing secret.
func (b *Book) Look(ctx context.Context, name string, port int) (HostKey, error) {
	h, ok := host(name)
	if !ok {
		return HostKey{}, wrong("host")
	}
	if port == 0 {
		port = 22
	}
	if port < 1 || port > 65535 {
		return HostKey{}, wrong("port")
	}
	if err := (Place{Kind: KindSFTP, Host: h}).allowed(b.o.Allow); err != nil {
		return HostKey{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, knockLimit)
	defer cancel()
	var seen ssh.PublicKey
	enough := errors.New("seen")
	_, err := b.ssh(ctx, h, port, &ssh.ClientConfig{HostKeyAlgorithms: plainKeys, HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
		seen = k
		return enough
	}})
	if seen == nil {
		return HostKey{}, err
	}
	return HostKey{Line: line(seen), Fingerprint: ssh.FingerprintSHA256(seen)}, nil
}

// ssh opens a connection that ends with ctx.
func (b *Book) ssh(ctx context.Context, h string, port int, c *ssh.ClientConfig) (*ssh.Client, error) {
	raw, err := b.dial(ctx, h, port)
	if err != nil {
		return nil, err
	}
	context.AfterFunc(ctx, func() { _ = raw.Close() })
	conn, chans, reqs, err := ssh.NewClientConn(raw, hostPort(h, port), c)
	if err != nil {
		_ = raw.Close()
		if ctx.Err() != nil {
			return nil, engine.ErrPlaceGone
		}
		if algo, ok := errors.AsType[*ssh.AlgorithmNegotiationError](err); ok && strings.Contains(algo.What, "host key") {
			return nil, engine.ErrHostKey
		}
		return nil, ErrProtocol
	}
	return ssh.NewClient(conn, chans, reqs), nil
}

func (b *Book) dial(ctx context.Context, h string, port int) (net.Conn, error) {
	d := net.Dialer{Timeout: knockLimit, Control: func(network, address string, c syscall.RawConn) error {
		return dialguard.Control(b.o.Allow, ErrAddress)(network, address, c)
	}}
	c, err := d.DialContext(ctx, "tcp", hostPort(h, port))
	if errors.Is(err, ErrAddress) {
		return nil, ErrAddress
	}
	if err != nil {
		return nil, engine.ErrPlaceGone
	}
	return c, nil
}

// knock finds within seconds, and by name, what the engine would only call a place that is away.
func (b *Book) knock(ctx context.Context, p Place) error {
	most := knockLimit
	if p.Kind.Door() {
		most = doorLimit
	}
	ctx, cancel := context.WithTimeout(ctx, most)
	defer cancel()
	switch p.Kind {
	case KindSFTP:
		return b.signIn(ctx, p)
	case KindS3:
		var err error
		for _, e := range p.ends() {
			if err = b.greet(ctx, e, strings.HasPrefix(p.Address, "https:")); err == nil {
				return nil
			}
		}
		return err
	}
	if p.Kind.Door() {
		return b.o.Doors.Knock(ctx, p)
	}
	return nil
}

func (b *Book) greet(ctx context.Context, e engine.End, secure bool) error {
	raw, err := b.dial(ctx, e.Host, e.Port)
	if err != nil {
		return err
	}
	defer raw.Close()
	if !secure {
		return nil
	}
	err = tls.Client(raw, &tls.Config{ServerName: e.Host, MinVersion: tls.VersionTLS12}).HandshakeContext(ctx)
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return ErrCertificate
	}
	if _, ok := errors.AsType[x509.HostnameError](err); ok {
		return ErrCertificate
	}
	if ctx.Err() != nil {
		return engine.ErrPlaceGone
	}
	return ErrProtocol
}

func (b *Book) signIn(ctx context.Context, p Place) error {
	want, _, _, _, err := ssh.ParseAuthorizedKey([]byte(p.HostKey))
	if err != nil {
		return wrong("hostKey")
	}
	auth := []ssh.AuthMethod{ssh.Password(p.Password.Open()), ssh.KeyboardInteractive(answer(p.Password))}
	if p.ByKey {
		s, err := ssh.ParsePrivateKey([]byte(p.Key.Open()))
		if err != nil {
			return wrong("byKey")
		}
		auth = []ssh.AuthMethod{ssh.PublicKeys(s)}
	}
	var asked, known bool
	c, err := b.ssh(ctx, p.Host, p.Port, &ssh.ClientConfig{
		User: p.User, Auth: auth, HostKeyAlgorithms: algorithms(want),
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
			asked = true
			if line(k) != line(want) {
				return engine.ErrHostKey
			}
			known = true
			return nil
		},
	})
	switch {
	case asked && !known:
		return engine.ErrHostKey
	case known && errors.Is(err, ErrProtocol):
		return ErrSignIn
	case err != nil:
		return err
	}
	defer c.Close()
	s, err := c.NewSession()
	if err == nil {
		err = s.RequestSubsystem("sftp")
	}
	if ctx.Err() != nil {
		return engine.ErrPlaceGone
	}
	if err != nil {
		return ErrNoSFTP
	}
	return nil
}

// answer is for servers that ask for the password as a question.
func answer(password engine.Secret) ssh.KeyboardInteractiveChallenge {
	return func(_, _ string, questions []string, echos []bool) ([]string, error) {
		if len(questions) == 0 {
			return nil, nil
		}
		if len(questions) > 1 || echos[0] {
			return nil, ErrSignIn
		}
		return []string{password.Open()}, nil
	}
}

// algorithms asks for the kind of key the owner accepted; a server with several could show another one first.
func algorithms(k ssh.PublicKey) []string {
	if k.Type() == ssh.KeyAlgoRSA {
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	}
	return []string{k.Type()}
}
