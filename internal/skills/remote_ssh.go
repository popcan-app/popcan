package skills

import (
	"context"
	"io"
	"net"
	"strconv"

	"golang.org/x/crypto/ssh"
)

const maxRemoteStderr = 4 << 10

type HostKeyFunc func(key ssh.PublicKey) error

type Conn interface {
	io.ReadWriteCloser
	CloseWrite() error
	Stderr() string
}

type Transport interface {
	Dial(ctx context.Context, t Target, privateKey []byte, hostKey HostKeyFunc) (Conn, error)
}

type SSHTransport struct{}

func (SSHTransport) Dial(ctx context.Context, t Target, privateKey []byte, hostKey HostKeyFunc) (Conn, error) {
	signer, err := ssh.ParsePrivateKey(privateKey)
	if err != nil {
		return nil, ErrStorage
	}
	addr := net.JoinHostPort(t.Host, strconv.Itoa(t.Port))
	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	c := &sshConn{raw: raw, stderrDone: make(chan struct{})}
	c.release = context.AfterFunc(ctx, func() { _ = raw.Close() })
	if err := c.open(addr, t, signer, hostKey); err != nil {
		_ = c.Close()
		return nil, err
	}
	return c, nil
}

type sshConn struct {
	io.Reader
	stdin      io.WriteCloser
	raw        net.Conn
	release    func() bool
	stderr     string
	stderrDone chan struct{}
}

func (c *sshConn) open(addr string, t Target, signer ssh.Signer, hostKey HostKeyFunc) error {
	conn, chans, reqs, err := ssh.NewClientConn(c.raw, addr, &ssh.ClientConfig{
		User:            t.User,
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error { return hostKey(k) },
	})
	if err != nil {
		return err
	}
	session, err := ssh.NewClient(conn, chans, reqs).NewSession()
	if err != nil {
		return err
	}
	if c.stdin, err = session.StdinPipe(); err != nil {
		return err
	}
	if c.Reader, err = session.StdoutPipe(); err != nil {
		return err
	}
	stderr, err := session.StderrPipe()
	if err != nil {
		return err
	}
	if err := session.Start("git-receive-pack '" + t.Path + "'"); err != nil {
		return err
	}
	go func() {
		defer close(c.stderrDone)
		b, _ := io.ReadAll(io.LimitReader(stderr, maxRemoteStderr))
		c.stderr = string(b)
		_, _ = io.Copy(io.Discard, stderr)
	}()
	return nil
}

func (c *sshConn) Write(p []byte) (int, error) { return c.stdin.Write(p) }

func (c *sshConn) CloseWrite() error { return c.stdin.Close() }

func (c *sshConn) Stderr() string {
	<-c.stderrDone
	return c.stderr
}

func (c *sshConn) Close() error {
	c.release()
	return c.raw.Close()
}
