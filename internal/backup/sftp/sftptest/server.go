// Package sftptest is an SSH server with the one subsystem sftp, for tests.
package sftptest

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"io"
	"net"
	"strconv"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

// Password opens every server.
const Password = "a-test-password"

// Serve listens at host and gives each session to handle. The answer signs in with the password.
func Serve(t *testing.T, host string, handle func(io.ReadWriter)) engine.SFTP {
	t.Helper()
	key, _ := NewKey(t)
	return serve(t, host, key, nil, handle)
}

// ServeKey is Serve for a server that takes a key and no password.
func ServeKey(t *testing.T, host string, handle func(io.ReadWriter)) engine.SFTP {
	t.Helper()
	key, _ := NewKey(t)
	login, text := NewKey(t)
	s := serve(t, host, key, login.PublicKey(), handle)
	s.Password, s.Key = engine.Secret{}, engine.NewSecret(text)
	return s
}

// NewKey makes a key and its PEM form.
func NewKey(t *testing.T) (ssh.Signer, string) {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(private, "")
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return signer, string(pem.EncodeToMemory(block))
}

func serve(t *testing.T, host string, key ssh.Signer, login ssh.PublicKey, handle func(io.ReadWriter)) engine.SFTP {
	t.Helper()
	conf := &ssh.ServerConfig{}
	conf.AddHostKey(key)
	if login == nil {
		conf.PasswordCallback = func(_ ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			if string(p) != Password {
				return nil, io.EOF
			}
			return nil, nil
		}
	} else {
		conf.PublicKeyCallback = func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if string(k.Marshal()) != string(login.Marshal()) {
				return nil, io.EOF
			}
			return nil, nil
		}
	}
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go talk(c, conf, handle)
		}
	}()
	at, port, _ := net.SplitHostPort(ln.Addr().String())
	n, _ := strconv.Atoi(port)
	return engine.SFTP{Host: at, Port: n, User: "popcan", HostKey: string(ssh.MarshalAuthorizedKey(key.PublicKey())), Password: engine.NewSecret(Password)}
}

func talk(c net.Conn, conf *ssh.ServerConfig, handle func(io.ReadWriter)) {
	defer func() { _ = c.Close() }()
	conn, chans, reqs, err := ssh.NewServerConn(c, conf)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	go ssh.DiscardRequests(reqs)
	for n := range chans {
		ch, asked, err := n.Accept()
		if err != nil {
			return
		}
		go func() {
			for r := range asked {
				ok := r.Type == "subsystem" && string(r.Payload[4:]) == "sftp"
				_ = r.Reply(ok, nil)
				if ok {
					go func() {
						handle(ch)
						_ = ch.Close()
					}()
				}
			}
		}()
	}
}
