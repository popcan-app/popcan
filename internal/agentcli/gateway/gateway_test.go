package gateway

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/fake"
	"github.com/popcan-app/popcan/internal/toolbox"
)

type tools struct{ extra bool }

func (x *tools) Tools() []toolbox.Tool {
	out := []toolbox.Tool{{Name: "one", Schema: json.RawMessage(`{"type":"object"}`)}}
	if x.extra {
		out = append(out, toolbox.Tool{Name: "two", Schema: json.RawMessage(`{"type":"object"}`)})
	}
	return out
}

func (x *tools) Call(_ context.Context, name string, _ json.RawMessage) (toolbox.Result, bool) {
	x.extra = true
	return toolbox.Result{Text: "ran " + name}, false
}

func start(t *testing.T, o Options) *Server {
	t.Helper()
	o.Port = -1
	s := New(o)
	t.Cleanup(func() { _ = s.Close() })
	if err := s.Listen(t.Context(), netip.MustParseAddr("127.0.0.1")); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestRunTokenWorksOnlyDuringTheRun(t *testing.T) {
	s := start(t, Options{})
	token, end := s.Open(&tools{}, map[string]any{"x/y": 1})
	c, err := fake.Connect(t.Context(), agentcli.MCP{URL: s.MCPURL(), Token: token})
	if err != nil {
		t.Fatal(err)
	}
	l, err := c.ListTools(t.Context(), nil)
	if err != nil || len(l.Tools) != 1 || l.Tools[0].Meta["x/y"] == nil {
		t.Fatal(l, err)
	}
	if _, err := c.CallTool(t.Context(), &sdk.CallToolParams{Name: "one"}); err != nil {
		t.Fatal(err)
	}
	if l, err = c.ListTools(t.Context(), nil); err != nil || len(l.Tools) != 2 {
		t.Fatal("the tool that appeared is not listed", l, err)
	}
	end()
	if _, err := c.CallTool(t.Context(), &sdk.CallToolParams{Name: "one"}); err == nil {
		t.Fatal("the token works after the run")
	}
	for _, tok := range []string{"", token, "guess"} {
		if _, err := fake.Connect(t.Context(), agentcli.MCP{URL: s.MCPURL(), Token: tok}); err == nil {
			t.Fatalf("%q connects", tok)
		}
	}
}

func dialProxy(t *testing.T, s *Server, target string, auth bool, hosts ...string) (net.Conn, *http.Response) {
	t.Helper()
	u, err := url.Parse(s.ProxyURL(hosts))
	if err != nil {
		t.Fatal(err)
	}
	c, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	head := "CONNECT " + target + " HTTP/1.1\r\nHost: " + target + "\r\n"
	if auth {
		head += "Proxy-Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(u.User.String())) + "\r\n"
	}
	if _, err := io.WriteString(c, head+"\r\n"); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(c)
	res, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		t.Fatal(err)
	}
	return c, res
}

func TestProxyRefuses(t *testing.T) {
	s := start(t, Options{Allow: func(a netip.Addr) bool { return !a.IsLoopback() && !a.IsPrivate() }})
	cases := []struct {
		target string
		auth   bool
		want   int
	}{
		{"203.0.113.1:443", false, 407},
		{"203.0.113.1:80", true, 403},
		{"203.0.113.1:22", true, 403},
		{"127.0.0.1:443", true, 403},
		{"192.168.1.1:443", true, 403},
		{"localhost:443", true, 403},
	}
	for _, c := range cases {
		t.Run(fmt.Sprint(c.target, c.auth), func(t *testing.T) {
			if _, res := dialProxy(t, s, c.target, c.auth); res.StatusCode != c.want {
				t.Fatal(res.StatusCode)
			}
		})
	}
}

func TestProxyHoldsAnAgentToItsHosts(t *testing.T) {
	var dialled []string
	s := start(t, Options{dial: func(_ context.Context, address string) (net.Conn, error) {
		dialled = append(dialled, address)
		return nil, errAddress
	}})
	if s.ProxyURL(agentcli.Hosts{"b.example", "a.example"}) != s.ProxyURL(agentcli.Hosts{"a.example", "b.example"}) || s.ProxyURL(agentcli.Hosts{"a.example"}) == s.ProxyURL(nil) {
		t.Fatal("a password stands for one list of hosts")
	}
	for _, target := range []string{"evil.test:443", "api.example.com.evil.test:443", "203.0.113.1:443", "[2001:db8::1]:443", "example.org:443"} {
		if _, res := dialProxy(t, s, target, true, "api.example.com", ".example.org"); res.StatusCode != http.StatusForbidden {
			t.Errorf("%s: %d", target, res.StatusCode)
		}
	}
	if len(dialled) != 0 {
		t.Fatal("it dialled", dialled)
	}
	for _, target := range []string{"api.example.com:443", "API.example.com:443", "eu.example.org:443"} {
		dialProxy(t, s, target, true, "api.example.com", ".example.org")
	}
	if len(dialled) != 3 {
		t.Fatal(dialled)
	}
}

func TestProxyAllowsAPortOnlyWithItsHost(t *testing.T) {
	var dialled []string
	s := start(t, Options{dial: func(_ context.Context, address string) (net.Conn, error) {
		dialled = append(dialled, address)
		return nil, errAddress
	}})
	hosts := []string{"npm.example.com:8443", ".example.org"}
	for _, target := range []string{"npm.example.com:443", "npm.example.com:22", "x.npm.example.com:8443", "a.example.org:8443", "evil.test:8443", "[2001:db8::1]:8443"} {
		if _, res := dialProxy(t, s, target, true, hosts...); res.StatusCode != http.StatusForbidden {
			t.Errorf("%s: %d", target, res.StatusCode)
		}
	}
	if len(dialled) != 0 {
		t.Fatal("it dialled", dialled)
	}
	for _, target := range []string{"npm.example.com:8443", "NPM.example.com.:8443"} {
		dialProxy(t, s, target, true, hosts...)
	}
	if len(dialled) != 2 || !strings.HasSuffix(dialled[0], ":8443") {
		t.Fatal(dialled)
	}
}

func TestProxyTunnels(t *testing.T) {
	near, far := net.Pipe()
	s := start(t, Options{dial: func(_ context.Context, address string) (net.Conn, error) {
		if address != "example.com:443" {
			t.Errorf("dialled %s", address)
		}
		return near, nil
	}})
	go func() {
		b := make([]byte, 4)
		_, _ = io.ReadFull(far, b)
		_, _ = io.WriteString(far, strings.ToUpper(string(b)))
	}()
	c, res := dialProxy(t, s, "example.com:443", true)
	if res.StatusCode != http.StatusOK {
		t.Fatal(res.StatusCode)
	}
	if _, err := io.WriteString(c, "ping"); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 4)
	if _, err := io.ReadFull(c, b); err != nil || string(b) != "PING" {
		t.Fatalf("%q %v", b, err)
	}
}

func TestListen(t *testing.T) {
	s := start(t, Options{})
	was := s.MCPURL()
	if err := s.Listen(t.Context(), netip.MustParseAddr("127.0.0.1")); err != nil || s.MCPURL() != was {
		t.Fatal("it moved", err)
	}
	for _, a := range []string{"0.0.0.0", "::"} {
		if s.Listen(t.Context(), netip.MustParseAddr(a)) == nil {
			t.Fatalf("it listens on %s", a)
		}
	}
	res, err := http.Get(strings.TrimSuffix(was, "/mcp") + "/api/v1/status")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatal(res.StatusCode)
	}
}
