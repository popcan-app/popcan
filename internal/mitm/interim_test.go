package mitm

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

// patient waits for the server's word before it sends a body, for longer than the test lasts.
func patient(c *http.Client) *http.Client {
	c.Transport.(*http.Transport).ExpectContinueTimeout = time.Minute
	return c
}

func asking(ctx context.Context, t *testing.T, body io.Reader) *http.Request {
	t.Helper()
	q, err := http.NewRequestWithContext(ctx, http.MethodPut, "https://shop.example.com/file", body)
	if err != nil {
		t.Fatal(err)
	}
	q.Header.Set("Expect", "100-continue")
	return q
}

func TestAnUploadThatAsksFirstArrives(t *testing.T) {
	big := strings.Repeat("a", 1<<20)
	for name, body := range map[string]io.Reader{
		"with a length": strings.NewReader(big),
		"in chunks":     struct{ io.Reader }{strings.NewReader(big)},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, true)
			cl := patient(r.client(r.pool))
			asked := 0
			ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{Got100Continue: func() { asked++ }})
			resp, err := cl.Do(asking(ctx, t, body))
			if err != nil {
				t.Fatal(err)
			}
			b, err := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if err != nil || string(b) != "hello "+big || asked != 1 {
				t.Fatalf("%d bytes, %d times told to go on, %v", len(b), asked, err)
			}
			if f := <-r.flows; f.Status != http.StatusOK || f.ReqSize != int64(len(big)) || f.Error != "" {
				t.Fatalf("status %d, %d bytes, %q", f.Status, f.ReqSize, f.Error)
			}
			again, err := cl.Get("https://shop.example.com/")
			if err != nil {
				t.Fatal(err)
			}
			_ = again.Body.Close()
		})
	}
}

func TestARefusedUploadIsNotSent(t *testing.T) {
	r := newRig(t, true)
	r.server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusExpectationFailed)
		_, _ = io.WriteString(w, "no")
	})
	resp, err := patient(r.client(r.pool)).Do(asking(t.Context(), t, strings.NewReader("a body")))
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusExpectationFailed || string(b) != "no" || !resp.Close {
		t.Fatalf("%d %q, close %v, %v", resp.StatusCode, b, resp.Close, err)
	}
	if f := <-r.flows; f.Status != http.StatusExpectationFailed || f.ReqSize != 0 {
		t.Fatalf("%+v", f)
	}
}

func TestHintsComeBeforeTheAnswer(t *testing.T) {
	r := newRig(t, true)
	seen := make(chan struct{})
	r.server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		w.Header().Set("Link", "</a.css>; rel=preload")
		w.WriteHeader(http.StatusEarlyHints)
		w.WriteHeader(http.StatusProcessing)
		select {
		case <-seen:
		case <-q.Context().Done():
		}
		_, _ = io.WriteString(w, "the page")
	})
	var codes []int
	ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{Got1xxResponse: func(code int, h textproto.MIMEHeader) error {
		if codes = append(codes, code); code == http.StatusEarlyHints && h.Get("Link") == "" {
			t.Error("a hint without its link")
		}
		if len(codes) == 2 {
			close(seen)
		}
		return nil
	}})
	cl := r.client(r.pool)
	for range 2 {
		q, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://shop.example.com/", nil)
		resp, err := cl.Do(q)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || string(b) != "the page" {
			t.Fatalf("%d %q", resp.StatusCode, b)
		}
		if f := <-r.flows; f.Status != http.StatusOK || string(f.RespBody) != "the page" {
			t.Fatalf("%+v", f)
		}
	}
	if len(codes) != 4 || codes[0] != http.StatusEarlyHints || codes[1] != http.StatusProcessing {
		t.Fatal(codes)
	}
}

func TestAnAnswerBeforeTheEndOfTheUpload(t *testing.T) {
	r := newRig(t, true)
	r.server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		_ = http.NewResponseController(w).EnableFullDuplex()
		b := make([]byte, 5)
		_, _ = io.ReadFull(q.Body, b)
		_, _ = w.Write(b)
		_ = http.NewResponseController(w).Flush()
		rest, _ := io.ReadAll(q.Body)
		_, _ = w.Write(rest)
	})
	body, w := io.Pipe()
	go func() { _, _ = io.WriteString(w, "first") }()
	q, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://shop.example.com/", body)
	resp, err := r.client(r.pool).Do(q)
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 5)
	if _, err := io.ReadFull(resp.Body, b); err != nil || string(b) != "first" {
		t.Fatalf("%q %v", b, err)
	}
	_, _ = io.WriteString(w, "second")
	_ = w.Close()
	rest, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil || string(rest) != "second" {
		t.Fatalf("%q %v", rest, err)
	}
	if f := <-r.flows; string(f.ReqBody) != "firstsecond" || string(f.RespBody) != "firstsecond" {
		t.Fatalf("%q %q", f.ReqBody, f.RespBody)
	}
}

func TestAnUploadTheAppGivesUpEnds(t *testing.T) {
	r := newRig(t, true)
	c, err := tls.Dial("tcp", r.addr, &tls.Config{RootCAs: r.pool, ServerName: "shop.example.com", MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(c, "POST / HTTP/1.1\r\nHost: shop.example.com\r\nContent-Length: 100\r\n\r\nhalf")
	_ = c.Close()
	select {
	case f := <-r.flows:
		if f.Error == "" {
			t.Fatalf("%+v", f)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the connection outlives the app's")
	}
}

func TestAnUploadOverHTTP2PassesThrough(t *testing.T) {
	r := newRig(t, true)
	srv := &http.Server{Handler: r.server.Config.Handler, ReadHeaderTimeout: time.Second}
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv.TLSConfig = &tls.Config{Certificates: r.server.TLS.Certificates, MinVersion: tls.VersionTLS12}
	go func() { _ = srv.ServeTLS(ln, "", "") }()
	t.Cleanup(func() { _ = srv.Close() })
	r.target.Store(ln.Addr().String())
	roots := x509.NewCertPool()
	roots.AddCert(r.server.Certificate())
	cl := patient(r.client(roots))
	tr := cl.Transport.(*http.Transport)
	tr.TLSClientConfig.ServerName = "example.com"
	tr.Protocols = new(http.Protocols)
	tr.Protocols.SetHTTP2(true)
	resp, err := cl.Do(asking(t.Context(), t, strings.NewReader("world")))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	cl.CloseIdleConnections()
	if string(b) != "hello world" || resp.ProtoMajor != 2 {
		t.Fatalf("%s %q", resp.Proto, b)
	}
	if f := <-r.flows; f.Decrypted || f.Reason != ReasonProtocol {
		t.Fatalf("%+v", f)
	}
}
