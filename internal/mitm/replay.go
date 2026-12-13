package mitm

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/popcan-app/popcan/internal/traffic"
)

// MaxReplayBody is how much of a replayed response is read; BodyCap of it is kept.
const MaxReplayBody = 4 << 20

// Replay sends req over raw, a connection to the server the app used, as the app sent it
// but for the URL: TLS to req.Host verified against roots, HTTP/1.1, one exchange. It
// fills f with the request and response and closes raw.
func Replay(ctx context.Context, raw net.Conn, roots *x509.CertPool, req traffic.ReplayRequest, f *traffic.Flow) {
	defer func() { _ = raw.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = raw.SetDeadline(time.Now()) })
	defer stop()
	if d, ok := ctx.Deadline(); ok {
		_ = raw.SetDeadline(d)
	}
	f.Method, f.URL = req.Method, req.URL
	us := tls.Client(raw, &tls.Config{ServerName: req.Host, RootCAs: roots, NextProtos: []string{"http/1.1"}, MinVersion: tls.VersionTLS12})
	if err := us.HandshakeContext(ctx); err != nil {
		f.Error = "upstream-handshake"
		return
	}
	hr, err := http.NewRequestWithContext(ctx, req.Method, req.URL, nil)
	if err != nil {
		f.Error = "request"
		return
	}
	for k, v := range req.Header {
		hr.Header.Set(k, v)
	}
	if hr.Header.Get("User-Agent") == "" {
		hr.Header["User-Agent"] = []string{""}
	}
	hr.Close = true
	f.ReqHead = req.Header
	if err := hr.Write(us); err != nil {
		f.Error = "upstream-write"
		return
	}
	uh := &headReader{r: us}
	uh.begin(0)
	resp, err := http.ReadResponse(bufio.NewReader(uh), hr)
	if err != nil {
		f.Error = uh.fail("upstream-read")
		return
	}
	uh.end()
	defer func() { _ = resp.Body.Close() }()
	f.Status, f.RespHead = resp.StatusCode, headers(resp.Header)
	var body capture
	n, err := io.Copy(&body, io.LimitReader(resp.Body, MaxReplayBody))
	f.RespBody, f.RespSize = body.buf.Bytes(), n
	if n >= MaxReplayBody {
		f.Truncated = true
	}
	if err != nil {
		f.Error = "upstream-read"
	}
}
