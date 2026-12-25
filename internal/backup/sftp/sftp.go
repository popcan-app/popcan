// Package sftp carries the SFTP protocol over an SSH connection to a host whose key the owner accepted.
package sftp

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

const (
	wait       = 30 * time.Second
	aliveEvery = 30 * time.Second
)

// Carry signs in to s and copies in to its SFTP server and the answers to out until one side ends. With a proxy the
// connection goes through its CONNECT.
func Carry(ctx context.Context, s engine.SFTP, proxy string, in io.Reader, out io.Writer) error {
	want, _, _, _, err := ssh.ParseAuthorizedKey([]byte(s.HostKey))
	if err != nil {
		return engine.ErrInvalid
	}
	conf := &ssh.ClientConfig{User: s.User, HostKeyAlgorithms: algorithms(want.Type()), HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
		if !bytes.Equal(k.Marshal(), want.Marshal()) {
			return engine.ErrHostKey
		}
		return nil
	}}
	if s.Key.Empty() {
		conf.Auth = []ssh.AuthMethod{ssh.Password(s.Password.Open()), ssh.KeyboardInteractive(func(_, _ string, asked []string, _ []bool) ([]string, error) {
			answers := make([]string, len(asked))
			for i := range answers {
				answers[i] = s.Password.Open()
			}
			return answers, nil
		})}
	} else {
		signer, err := ssh.ParsePrivateKey([]byte(s.Key.Open()))
		if err != nil {
			return engine.ErrInvalid
		}
		conf.Auth = []ssh.AuthMethod{ssh.PublicKeys(signer)}
	}
	address := net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
	raw, err := dial(ctx, address, proxy)
	if err != nil {
		return engine.ErrPlaceGone
	}
	defer func() { _ = raw.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	defer stop()
	_ = raw.SetDeadline(time.Now().Add(wait))
	conn, chans, reqs, err := ssh.NewClientConn(raw, address, conf)
	if err != nil {
		return refused(err)
	}
	_ = raw.SetDeadline(time.Time{})
	client := ssh.NewClient(conn, chans, reqs)
	defer func() { _ = client.Close() }()
	go alive(client)
	return subsystem(client, in, out)
}

// refused tells another key from everything else that can fail before the sign-in is done. A host that has no key of the
// accepted kind any more has another key too.
func refused(err error) error {
	var none *ssh.AlgorithmNegotiationError
	if errors.Is(err, engine.ErrHostKey) || errors.As(err, &none) && none.What == "host key" {
		return engine.ErrHostKey
	}
	if n, ok := errors.AsType[net.Error](err); ok && n.Timeout() || errors.Is(err, io.EOF) {
		return engine.ErrPlaceGone
	}
	return engine.ErrRefused
}

func algorithms(kind string) []string {
	if kind == ssh.KeyAlgoRSA {
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	}
	return []string{kind}
}

// alive ends a connection whose host stopped answering.
func alive(client *ssh.Client) {
	t := time.NewTicker(aliveEvery)
	defer t.Stop()
	ended := make(chan struct{})
	go func() {
		_ = client.Wait()
		close(ended)
	}()
	for {
		select {
		case <-ended:
			return
		case <-t.C:
		}
		late := time.AfterFunc(aliveEvery, func() { _ = client.Close() })
		_, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
		late.Stop()
		if err != nil {
			return
		}
	}
}

func subsystem(client *ssh.Client, in io.Reader, out io.Writer) error {
	session, err := client.NewSession()
	if err != nil {
		return engine.ErrRefused
	}
	to, err := session.StdinPipe()
	if err != nil {
		return engine.ErrRefused
	}
	from, err := session.StdoutPipe()
	if err != nil {
		return engine.ErrRefused
	}
	said, err := session.StderrPipe()
	if err != nil {
		return engine.ErrRefused
	}
	if err := session.RequestSubsystem("sftp"); err != nil {
		return engine.ErrRefused
	}
	go func() { _, _ = io.Copy(io.Discard, said) }()
	given := make(chan struct{})
	go func() {
		_, _ = io.Copy(to, in)
		_ = to.Close()
		close(given)
	}()
	_, err = io.Copy(out, from)
	select {
	case <-given:
		return nil
	default:
	}
	if err != nil {
		return err
	}
	return engine.ErrPlaceGone
}

func dial(ctx context.Context, address, proxy string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	d := &net.Dialer{}
	if proxy == "" {
		return d.DialContext(ctx, "tcp", address)
	}
	u, err := url.Parse(proxy)
	if err != nil {
		return nil, err
	}
	c, err := d.DialContext(ctx, "tcp", u.Host)
	if err != nil {
		return nil, err
	}
	_ = c.SetDeadline(time.Now().Add(wait))
	req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: address}, Host: address, Header: http.Header{}}
	r := bufio.NewReader(c)
	if err = req.Write(c); err == nil {
		var res *http.Response
		if res, err = http.ReadResponse(r, req); err == nil && res.StatusCode != http.StatusOK { //nolint:bodyclose // what follows is the connection itself
			err = engine.ErrPlaceGone
		}
	}
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	_ = c.SetDeadline(time.Time{})
	return begun{c, r}, nil
}

// begun is a connection whose first bytes may already be read.
type begun struct {
	net.Conn
	r *bufio.Reader
}

func (b begun) Read(p []byte) (int, error) { return b.r.Read(p) }
