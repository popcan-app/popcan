package door

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
)

func (d *Door) Hurry(recheck, idle time.Duration, most int) {
	d.recheck, d.idle, d.most = recheck, idle, most
}

func ServeWith(ctx context.Context, ln net.Listener, h http.Handler, heads, idle time.Duration) error {
	return serve(ctx, ln, h, limits{heads: heads, idle: idle, most: 64})
}

func OpenPath(open []string, raw string) bool {
	u, err := url.ParseRequestURI(raw)
	return err == nil && openPath(open, u)
}

func OfApp(line string, secure bool) (name, value, out string, ok bool) {
	return ofApp(line, secure)
}

func NonceHash(nonce string) string { return nonceHash(nonce) }

func Insert(in io.Reader, tag string) string {
	b, _ := io.ReadAll(insert(in, tag))
	return string(b)
}

func ScriptNonce(policies []string) string { return scriptNonce(policies) }

func Scripted(from io.ReadCloser, packed bool, tag string) io.Reader {
	return &scripted{from: from, packed: packed, tag: tag}
}

func SignInPlace(u *url.URL) bool { return signInPlace(u) }
