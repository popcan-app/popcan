package sources

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
	"github.com/go-git/go-git/v5/plumbing/transport"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
	"golang.org/x/crypto/ssh"

	"github.com/popcan-app/popcan/internal/dialguard"
)

const (
	maxRefs   = 16 << 20
	maxStderr = 4 << 10
	dialWait  = 15 * time.Second
	idleWait  = 90 * time.Second

	uploadPack  = "git-upload-pack"
	receivePack = "git-receive-pack"
)

var errAddress = errors.New("sources: this address is not allowed")

// network opens connections. What the owner typed may be in the home network; wherever a redirect leads may not.
type network struct {
	allow func(typed bool, a netip.Addr) bool
	roots *x509.CertPool
	idle  time.Duration
}

func allowed(typed bool, a netip.Addr) bool {
	if typed {
		return dialguard.Network.Allows(a)
	}
	return dialguard.Public.Allows(a)
}

func (n network) dial(ctx context.Context, at, typed string) (net.Conn, error) {
	d := &net.Dialer{Timeout: dialWait, Control: dialguard.Control(func(a netip.Addr) bool { return n.allow(at == typed, a) }, errAddress)}
	c, err := d.DialContext(ctx, "tcp", at)
	if err != nil {
		return nil, err
	}
	return &idleConn{Conn: c, wait: n.idle}, nil
}

type idleConn struct {
	net.Conn
	wait time.Duration
}

func (c *idleConn) Read(p []byte) (int, error) {
	_ = c.SetReadDeadline(time.Now().Add(c.wait))
	return c.Conn.Read(p)
}

func (c *idleConn) Write(p []byte) (int, error) {
	_ = c.SetWriteDeadline(time.Now().Add(c.wait))
	return c.Conn.Write(p)
}

// session is one conversation with a repository: what it has, then at most one fetch.
type session struct {
	refs  *packp.AdvRefs
	fetch func(ctx context.Context, req *packp.UploadPackRequest) (io.ReadCloser, error)
	close func()
}

func (n network) open(ctx context.Context, a address, key []byte, host *hostKey) (*session, error) {
	if a.web {
		return n.overHTTPS(ctx, a)
	}
	c, err := n.overSSH(ctx, a, key, host, uploadPack)
	if err != nil {
		return nil, err
	}
	refs := packp.NewAdvRefs()
	if err := refs.Decode(io.LimitReader(c, maxRefs)); err != nil {
		err = c.explain(err)
		_ = c.Close()
		return nil, err
	}
	asked := false
	return &session{
		refs: refs,
		fetch: func(_ context.Context, req *packp.UploadPackRequest) (io.ReadCloser, error) {
			asked = true
			w := bufio.NewWriter(c)
			if err := errors.Join(req.UploadRequest.Encode(w), pktline.NewEncoder(w).EncodeString("done\n"), w.Flush(), c.stdin.Close()); err != nil {
				return nil, err
			}
			res := packp.NewUploadPackResponse(req)
			if err := res.Decode(c); err != nil {
				return nil, c.explain(err)
			}
			return res, nil
		},
		close: func() {
			if !asked {
				_, _ = c.Write(pktline.FlushPkt)
			}
			_ = c.Close()
		},
	}, nil
}

func (n network) overHTTPS(ctx context.Context, a address) (*session, error) {
	tr := &http.Transport{
		DialContext:            func(ctx context.Context, _, at string) (net.Conn, error) { return n.dial(ctx, at, a.dial()) },
		TLSClientConfig:        &tls.Config{RootCAs: n.roots},
		TLSHandshakeTimeout:    dialWait,
		ResponseHeaderTimeout:  n.idle,
		MaxResponseHeaderBytes: 64 << 10,
		ForceAttemptHTTP2:      true,
	}
	client := &http.Client{Transport: capped{tr}}
	ep, err := transport.NewEndpoint(a.text)
	if err != nil {
		return nil, ErrInvalid
	}
	s, err := githttp.NewClient(client).NewUploadPackSession(ep, nil)
	if err != nil {
		return nil, err
	}
	refs, err := s.AdvertisedReferencesContext(ctx)
	if err != nil {
		tr.CloseIdleConnections()
		return nil, webError(err)
	}
	return &session{
		refs: refs,
		fetch: func(ctx context.Context, req *packp.UploadPackRequest) (io.ReadCloser, error) {
			return s.UploadPack(ctx, req)
		},
		close: tr.CloseIdleConnections,
	}, nil
}

// capped keeps an answer from being read into memory without end: the packs themselves are counted where they are stored.
type capped struct{ next http.RoundTripper }

func (c capped) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := c.next.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	limit := int64(maxRefs)
	switch {
	case res.StatusCode < 200 || res.StatusCode > 299:
		limit = 4 << 10
	case r.Method == http.MethodPost:
		limit = packLimits.wire + 1<<20
	}
	res.Body = struct {
		io.Reader
		io.Closer
	}{io.LimitReader(res.Body, limit), res.Body}
	return res, nil
}

// webError tells a host that does not answer from an address that is no repository.
func webError(err error) error {
	if errors.Is(err, transport.ErrEmptyRemoteRepository) {
		return ErrNoPacks
	}
	if odd, ok := errors.AsType[*plumbing.UnexpectedError](err); ok {
		err = odd.Err
	}
	if answer, ok := errors.AsType[*githttp.Err](err); ok {
		if s := answer.StatusCode(); s >= 500 || s == http.StatusTooManyRequests || s == http.StatusRequestTimeout {
			return ErrUnavailable
		}
		return ErrMissing
	}
	if errors.Is(err, transport.ErrAuthenticationRequired) || errors.Is(err, transport.ErrAuthorizationFailed) {
		return ErrDenied
	}
	if away(err) {
		return err
	}
	return ErrMissing
}

// cause is what went wrong in a word. The error itself has the address in it, and that of a private source stays out of the log.
func cause(err error) string {
	var dns *net.DNSError
	var number syscall.Errno
	var cert *tls.CertificateVerificationError
	var ne net.Error
	switch {
	case errors.As(err, &dns):
		return "its name is not known"
	case errors.As(err, &cert):
		return "its certificate is not valid"
	case errors.As(err, &number):
		return number.Error()
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return "it took too long"
	case away(err):
		return "the connection ended"
	}
	return fmt.Sprintf("%T", err)
}

func away(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) ||
		errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// hostKey is the key of an SSH host in the form of authorized_keys. The first one seen is trusted from then on.
type hostKey struct {
	mu      sync.Mutex
	trusted string
	refused string
}

func (h *hostKey) check(_ string, _ net.Addr, k ssh.PublicKey) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	seen := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))
	if h.trusted != "" && h.trusted != seen {
		h.refused = seen
		return ErrHostKey
	}
	h.trusted = seen
	return nil
}

func (h *hostKey) result() (trusted, refused string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.trusted, h.refused
}

// algorithms keeps a host with several keys from showing another one than last time.
func (h *hostKey) algorithms() []string {
	trusted, _ := h.result()
	kind, _, _ := strings.Cut(trusted, " ")
	switch kind {
	case "":
		return nil
	case ssh.KeyAlgoRSA:
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	}
	return []string{kind}
}

type sshConn struct {
	io.Reader
	stdin   io.WriteCloser
	raw     net.Conn
	release func() bool
	stderr  string
	done    chan struct{}
}

func (n network) overSSH(ctx context.Context, a address, key []byte, host *hostKey, service string) (*sshConn, error) {
	signer, err := ssh.ParsePrivateKey(key)
	if err != nil {
		return nil, ErrKey
	}
	raw, err := n.dial(ctx, a.dial(), a.dial())
	if err != nil {
		return nil, err
	}
	c := &sshConn{raw: raw, done: make(chan struct{})}
	c.release = context.AfterFunc(ctx, func() { _ = raw.Close() })
	if err := c.open(a, signer, host, service); err != nil {
		_ = c.Close()
		if _, refused := host.result(); refused != "" {
			return nil, ErrHostKey
		}
		if strings.Contains(err.Error(), "unable to authenticate") {
			return nil, ErrDenied
		}
		return nil, err
	}
	return c, nil
}

func (c *sshConn) open(a address, signer ssh.Signer, host *hostKey, service string) error {
	conn, chans, reqs, err := ssh.NewClientConn(c.raw, a.dial(), &ssh.ClientConfig{
		User:              a.ssh.User,
		Auth:              []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback:   host.check,
		HostKeyAlgorithms: host.algorithms(),
	})
	if err != nil {
		return err
	}
	s, err := ssh.NewClient(conn, chans, reqs).NewSession()
	if err != nil {
		return err
	}
	if c.stdin, err = s.StdinPipe(); err != nil {
		return err
	}
	if c.Reader, err = s.StdoutPipe(); err != nil {
		return err
	}
	stderr, err := s.StderrPipe()
	if err != nil {
		return err
	}
	// The path holds letters, digits and ._~/- only.
	if err := s.Start(service + " '" + a.ssh.Path + "'"); err != nil {
		return err
	}
	go func() {
		defer close(c.done)
		b, _ := io.ReadAll(io.LimitReader(stderr, maxStderr))
		c.stderr = string(b)
		_, _ = io.Copy(io.Discard, stderr)
	}()
	return nil
}

func (c *sshConn) Write(p []byte) (int, error) { return c.stdin.Write(p) }

func (c *sshConn) Close() error {
	c.release()
	return c.raw.Close()
}

// explain reads what the host wrote beside the protocol, as hosts of repositories say there why they refuse.
func (c *sshConn) explain(err error) error {
	if errors.Is(err, packp.ErrEmptyAdvRefs) {
		return ErrNoPacks
	}
	text := err.Error()
	if errors.Is(err, packp.ErrEmptyInput) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		select {
		case <-c.done:
			text += " " + c.stderr
		case <-time.After(5 * time.Second):
		}
	}
	text = strings.ToLower(text)
	for _, s := range []string{
		"not found", "does not appear to be a git repository", "does not exist", "no such repository", "could not be found", "cannot find repository",
	} {
		if strings.Contains(text, s) {
			return ErrMissing
		}
	}
	for _, s := range []string{"denied", "not allowed", "unauthorized", "forbidden", "do not have permission"} {
		if strings.Contains(text, s) {
			return ErrDenied
		}
	}
	return err
}

func newest(refs *packp.AdvRefs) (branch string, head plumbing.Hash) {
	for _, v := range refs.Capabilities.Get(capability.SymRef) {
		if to, ok := strings.CutPrefix(v, "HEAD:refs/heads/"); ok {
			branch = to
		}
	}
	if refs.Head != nil {
		head = *refs.Head
	}
	for _, name := range []string{branch, "main", "master"} {
		h, ok := refs.References["refs/heads/"+name]
		if ok && (head.IsZero() || h == head) {
			return name, h
		}
	}
	return branch, head
}

func (s *session) ask(ctx context.Context, h plumbing.Hash) (io.ReadCloser, error) {
	req := packp.NewUploadPackRequest()
	req.Wants = []plumbing.Hash{h}
	if s.refs.Capabilities.Supports(capability.OFSDelta) {
		_ = req.Capabilities.Set(capability.OFSDelta)
	}
	if s.refs.Capabilities.Supports(capability.Shallow) {
		_ = req.Capabilities.Set(capability.Shallow)
		req.Depth = packp.DepthCommits(1)
	}
	return s.fetch(ctx, req)
}
