package sftp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/sftp/sftptest"
)

func echo(rw io.ReadWriter) { _, _ = io.Copy(rw, rw) }

func connectProxy(t *testing.T, asked *atomic.Value) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Store(r.Method + " " + r.Host)
		to, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", r.Host)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		c, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n")
		go func() { _, _ = io.Copy(to, c); _ = to.Close() }()
		_, _ = io.Copy(c, to)
		_ = c.Close()
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func TestItCarriesBothStreams(t *testing.T) {
	t.Parallel()
	var asked atomic.Value
	proxy := connectProxy(t, &asked)
	data := strings.Repeat("sftp", 1<<18)
	for name, s := range map[string]engine.SFTP{"password": sftptest.Serve(t, "127.0.0.1", echo), "key": sftptest.ServeKey(t, "127.0.0.1", echo)} {
		for _, p := range []string{"", proxy} {
			var out bytes.Buffer
			if err := Carry(t.Context(), s, p, strings.NewReader(data), &out); err != nil || out.String() != data {
				t.Errorf("%s, proxy %q: %d bytes, %v", name, p, out.Len(), err)
			}
		}
	}
	if at, _ := asked.Load().(string); !strings.HasPrefix(at, "CONNECT 127.0.0.1:") {
		t.Error(at)
	}
}

func TestAHostThatTalksDoesNotStopTheWork(t *testing.T) {
	t.Parallel()
	s := sftptest.Serve(t, "127.0.0.1", func(rw io.ReadWriter) {
		said := rw.(ssh.Channel).Stderr()
		for range 8 {
			if _, err := said.Write(make([]byte, 1<<20)); err != nil {
				return
			}
		}
		_, _ = io.Copy(rw, rw)
	})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var out bytes.Buffer
	if err := Carry(ctx, s, "", strings.NewReader("sftp"), &out); err != nil || out.String() != "sftp" {
		t.Fatal(out.Len(), err)
	}
}

func TestAnotherHostGetsNothing(t *testing.T) {
	t.Parallel()
	s := sftptest.Serve(t, "127.0.0.1", func(io.ReadWriter) { t.Error("signed in") })
	other, _ := sftptest.NewKey(t)
	s.HostKey = string(ssh.MarshalAuthorizedKey(other.PublicKey()))
	if err := Carry(t.Context(), s, "", strings.NewReader("x"), io.Discard); !errors.Is(err, engine.ErrHostKey) {
		t.Fatal(err)
	}
	old, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	kind, err := ssh.NewPublicKey(old.Public())
	if err != nil {
		t.Fatal(err)
	}
	s.HostKey = string(ssh.MarshalAuthorizedKey(kind))
	if err := Carry(t.Context(), s, "", strings.NewReader("x"), io.Discard); !errors.Is(err, engine.ErrHostKey) {
		t.Fatal("a key of another kind: ", err)
	}
}

func TestWhatFailsHasAName(t *testing.T) {
	t.Parallel()
	good := sftptest.Serve(t, "127.0.0.1", func(io.ReadWriter) {})
	wrong, gone, bad := good, good, good
	wrong.Password = engine.NewSecret("another")
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gone.Port = ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	bad.Password, bad.Key = engine.Secret{}, engine.NewSecret("no key")
	hang, stop := io.Pipe()
	defer stop.Close()
	for name, c := range map[string]struct {
		s    engine.SFTP
		want error
	}{"password": {wrong, engine.ErrRefused}, "address": {gone, engine.ErrPlaceGone}, "key": {bad, engine.ErrInvalid}, "ended by the host": {good, engine.ErrPlaceGone}} {
		err := Carry(t.Context(), c.s, "", hang, io.Discard)
		if !errors.Is(err, c.want) || strings.Contains(err.Error(), "127.0.0.1") {
			t.Errorf("%s: %v", name, err)
		}
	}
	stay := sftptest.Serve(t, "127.0.0.1", func(rw io.ReadWriter) { _, _ = io.ReadAll(rw) })
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- Carry(ctx, stay, "", hang, io.Discard) }()
	cancel()
	if err := <-ended; err == nil {
		t.Fatal("goes on after its end")
	}
}
