package fetch

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
)

func TestLegacyRSAKeyExchange(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "old shop") }))
	srv.TLS = &tls.Config{MaxVersion: tls.VersionTLS12, CipherSuites: []uint16{tls.TLS_RSA_WITH_AES_256_GCM_SHA384}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	c := New(func(context.Context) Policy { return Policy{Allow: []string{"*"}, AllowPrivate: true} })
	c.roots = srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	res, err := c.Do(t.Context(), Request{URL: srv.URL})
	if err != nil || res.Body != "old shop" {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestUntrustedCertificateSaysSo(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(srv.Close)
	c := New(func(context.Context) Policy { return Policy{Allow: []string{"*"}, AllowPrivate: true} })
	_, err := c.Do(t.Context(), Request{URL: srv.URL})
	if err == nil || !strings.Contains(err.Error(), "certificate of 127.0.0.1 is not trusted") {
		t.Fatalf("%v", err)
	}
}

func TestDNSErrors(t *testing.T) {
	u, _ := url.Parse("https://shop.example/x")
	for _, c := range []struct {
		err  error
		want error
		text string
	}{
		{&net.DNSError{Err: "no such host", IsNotFound: true}, agenttools.ErrNotFound, "shop.example has no DNS record"},
		{&net.DNSError{Err: "i/o timeout", IsTimeout: true}, agenttools.ErrUnavailable, "DNS lookup of shop.example timed out"},
		{&url.Error{Op: "Get", URL: u.String(), Err: io.ErrUnexpectedEOF}, agenttools.ErrUnavailable, "closed the connection"},
	} {
		err := mapErr(c.err, u)
		if !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.text) {
			t.Errorf("%v", err)
		}
	}
}

func TestErrorsNameTheRedirectHost(t *testing.T) {
	u, _ := url.Parse("https://www.shop.example/")
	err := mapErr(&url.Error{Op: "Get", URL: "https://shop.example/x", Err: &net.DNSError{IsNotFound: true}}, u)
	if !strings.Contains(err.Error(), "shop.example has no DNS record") || strings.Contains(err.Error(), "www.") {
		t.Fatal(err)
	}
	if err := mapErr(&url.Error{Op: "Get", URL: u.String(), Err: context.Canceled}, u); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
