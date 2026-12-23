package gateway

import (
	"bufio"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func through(t *testing.T, proxy, target string) (net.Conn, int) {
	t.Helper()
	u, err := url.Parse(proxy)
	if err != nil {
		t.Fatal(err)
	}
	c, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(20 * time.Second))
	if _, err := io.WriteString(c, "CONNECT "+target+" HTTP/1.1\r\nHost: "+target+"\r\nProxy-Authorization: Basic "+base64.StdEncoding.EncodeToString([]byte(u.User.String()))+"\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	res, err := http.ReadResponse(bufio.NewReader(c), &http.Request{Method: http.MethodConnect})
	if err != nil {
		t.Fatal(err)
	}
	return c, res.StatusCode
}

// cdn answers for every name at one address, as the registry's does.
func cdn(t *testing.T) (*Server, *atomic.Int32) {
	t.Helper()
	site := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, r.TLS.ServerName) }))
	site.StartTLS()
	t.Cleanup(site.Close)
	var dialled atomic.Int32
	return start(t, Options{dial: func(ctx context.Context, _ string) (net.Conn, error) {
		dialled.Add(1)
		return (&net.Dialer{}).DialContext(ctx, "tcp", site.Listener.Addr().String())
	}}), &dialled
}

func asks(c net.Conn, conf *tls.Config) (string, error) {
	conf.InsecureSkipVerify = true
	tc := tls.Client(c, conf)
	if _, err := io.WriteString(tc, "GET / HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n"); err != nil {
		return "", err
	}
	res, err := http.ReadResponse(bufio.NewReader(tc), nil)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	return string(b), err
}

func TestAShellReachesOnlyTheHostItsHandshakeNames(t *testing.T) {
	s, dialled := cdn(t)
	proxy, end := s.ShellURL("npm.example.com")
	for _, target := range []string{"discord.example:443", "npm.example.com:80", "npm.example.com:8443", "203.0.113.1:443"} {
		if _, code := through(t, proxy, target); code != http.StatusForbidden {
			t.Errorf("%s: %d", target, code)
		}
	}
	for _, name := range []string{"discord.example", "x.npm.example.com", "", "npm.example.com.evil.test"} {
		c, _ := through(t, proxy, "npm.example.com:443")
		if got, err := asks(c, &tls.Config{ServerName: name}); err == nil {
			t.Errorf("%q answers %q", name, got)
		}
	}
	for _, text := range []string{"GET / HTTP/1.1\r\nHost: discord.example\r\n\r\n", "\x16\x03\x01\xff\xff" + strings.Repeat("\x01", 128<<10), "SSH-2.0-x\r\n"} {
		c, _ := through(t, proxy, "npm.example.com:443")
		_, _ = io.WriteString(c, text)
		if n, _ := c.Read(make([]byte, 1)); n != 0 {
			t.Errorf("%.10q gets an answer", text)
		}
	}
	if n := dialled.Load(); n != 0 {
		t.Fatal("it dialled before it knew the name", n)
	}
	for _, name := range []string{"npm.example.com", "NPM.example.com"} {
		c, code := through(t, proxy, "npm.example.com:443")
		if got, err := asks(c, &tls.Config{ServerName: name}); code != http.StatusOK || err != nil || !strings.EqualFold(got, "npm.example.com") {
			t.Errorf("%d %q %v", code, got, err)
		}
	}
	end()
	if _, code := through(t, proxy, "npm.example.com:443"); code != http.StatusProxyAuthRequired {
		t.Error("the door stays open", code)
	}
}

func TestAShellHidesNoName(t *testing.T) {
	s, dialled := cdn(t)
	proxy, _ := s.ShellURL("npm.example.com")
	c, _ := through(t, proxy, "npm.example.com:443")
	list := echConfigList(t, "npm.example.com")
	if _, err := asks(c, &tls.Config{ServerName: "discord.example", MinVersion: tls.VersionTLS13, EncryptedClientHelloConfigList: list}); err == nil || dialled.Load() != 0 {
		t.Fatal("an encrypted name passes", err, dialled.Load())
	}
}

func TestAShellWithAPortOrAnAddress(t *testing.T) {
	s, _ := cdn(t)
	for host, target := range map[string]string{"npm.example.com:8443": "npm.example.com:8443", "203.0.113.7": "203.0.113.7:443", "[2001:db8::7]:8443": "[2001:db8::7]:8443"} {
		proxy, _ := s.ShellURL(host)
		name, _, _ := net.SplitHostPort(target)
		c, code := through(t, proxy, target)
		if code != http.StatusOK {
			t.Error(host, code)
			continue
		}
		if _, err := asks(c, &tls.Config{ServerName: name}); err != nil {
			t.Error(host, err)
		}
	}
}

func TestAFullShellLeavesTheOthersTheirTunnels(t *testing.T) {
	s, _ := cdn(t)
	proxy, end := s.ShellURL("npm.example.com")
	var held []net.Conn
	for range ShellTunnels {
		c, code := through(t, proxy, "npm.example.com:443")
		if code != http.StatusOK {
			t.Fatal(len(held), code)
		}
		held = append(held, c)
	}
	if _, code := through(t, proxy, "npm.example.com:443"); code != http.StatusServiceUnavailable {
		t.Error("a shell has no limit", code)
	}
	if _, code := through(t, s.ProxyURL([]string{"api.example.com"}), "api.example.com:443"); code != http.StatusOK {
		t.Error("a CLI's model is cut off", code)
	}
	other, _ := s.ShellURL("npm.example.com")
	if _, code := through(t, other, "npm.example.com:443"); code != http.StatusOK {
		t.Error("another shell is cut off", code)
	}
	end()
}

func TestTheEndOfAShellEndsItsTunnels(t *testing.T) {
	s, _ := cdn(t)
	proxy, end := s.ShellURL("npm.example.com")
	c, _ := through(t, proxy, "npm.example.com:443")
	tc := tls.Client(c, &tls.Config{ServerName: "npm.example.com", InsecureSkipVerify: true})
	if err := tc.Handshake(); err != nil {
		t.Fatal(err)
	}
	end()
	end()
	began := time.Now()
	if _, err := tc.Read(make([]byte, 1)); err == nil || time.Since(began) > 10*time.Second {
		t.Fatal("the tunnel outlives its shell", err)
	}
}

func echConfigList(t *testing.T, public string) []byte {
	t.Helper()
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub := k.PublicKey().Bytes()
	body := []byte{1, 0, 0x20, 0, byte(len(pub))}
	body = append(body, pub...)
	body = append(body, 0, 4, 0, 1, 0, 1, 32, byte(len(public)))
	body = append(append(body, public...), 0, 0)
	conf := append([]byte{0xfe, 0x0d, 0, byte(len(body))}, body...)
	return append([]byte{0, byte(len(conf))}, conf...)
}
