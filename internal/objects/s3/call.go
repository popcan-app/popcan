package s3

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
)

// Options of a client of one storage. Dial is a Dialer bound to it; TLS is made here when Address begins with https. An
// empty Address is a storage on a server of the owner.
type Options struct {
	Address string
	Region  string
	Key     string
	Secret  objects.Secret
	Dial    func(ctx context.Context) (net.Conn, error)
	Log     *slog.Logger
	Now     func() time.Time
}

const (
	dialTime = 15 * time.Second
	readTime = time.Minute
	// writeTime is how long a storage may think after it has the whole request: it copies the parts of a large file then.
	writeTime = 30 * time.Minute
	// stillTime is how long a body may stand still.
	stillTime = 2 * time.Minute
	idleTime  = 15 * time.Second
)

// Caller sends signed requests to one storage. It repeats no change and follows no redirect.
type Caller struct {
	o     Options
	base  *url.URL
	http  *http.Transport
	clock atomic.Int64
}

func Open(o Options) *Caller {
	o.Region = cmp.Or(o.Region, objects.Region)
	o.Address = cmp.Or(o.Address, "http://storage")
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	c := &Caller{o: o}
	if u, err := url.Parse(o.Address); err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https") && o.Dial != nil {
		c.base = u
	}
	c.http = &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			conn, err := o.Dial(ctx)
			if err != nil {
				return nil, err
			}
			return &moving{Conn: conn}, nil
		},
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:    dialTime,
		ResponseHeaderTimeout:  writeTime,
		IdleConnTimeout:        idleTime,
		MaxIdleConnsPerHost:    64,
		DisableCompression:     true,
		WriteBufferSize:        16 << 10,
		ReadBufferSize:         16 << 10,
		MaxResponseHeaderBytes: 64 << 10,
	}
	return c
}

// Close ends connections nobody uses.
func (c *Caller) Close() { c.http.CloseIdleConnections() }

func (c *Caller) Clock() time.Time {
	if at := c.clock.Load(); at != 0 {
		return time.Unix(at, 0)
	}
	return time.Time{}
}

// moving gives every write its own time, so a storage that takes nothing ends the request.
type moving struct{ net.Conn }

func (m *moving) Write(p []byte) (int, error) {
	_ = m.SetWriteDeadline(time.Now().Add(stillTime))
	return m.Conn.Write(p)
}

// Ask is one request. Body has Size bytes and is sent unsigned, Text is sent with its hash. Change says that it may change
// something, so no answer is ErrUnclear.
type Ask struct {
	Method      string
	Bucket, Key string
	Query       url.Values
	Header      http.Header
	Body        io.Reader
	Size        int64
	Text        []byte
	Change      bool
}

// Do sends it. An answer that is not 2xx is a *Refusal; one of 304 is given as it is. The caller closes the body.
func (c *Caller) Do(ctx context.Context, a Ask) (*http.Response, error) {
	if c.base == nil {
		return nil, objects.ErrInvalid
	}
	if a.Bucket != "" && (strings.ContainsAny(a.Bucket, "/\\\x00") || strings.Trim(a.Bucket, ".") == "") || a.Key != "" && !Name(a.Key) {
		return nil, objects.ErrInvalid
	}
	path := strings.TrimSuffix(c.base.Path, "/") + "/" + a.Bucket
	if a.Key != "" {
		path += "/" + a.Key
	}
	u := *c.base
	u.Path, u.RawPath, u.RawQuery = path, Encode(path, true), Query(a.Query)
	ctx, stop := context.WithCancel(ctx)
	r, err := http.NewRequestWithContext(ctx, a.Method, u.String(), nil)
	if err != nil {
		stop()
		return nil, objects.ErrInvalid
	}
	r.URL = &u
	if a.Header != nil {
		r.Header = a.Header.Clone()
	}
	r.Header.Set("User-Agent", "popcan")
	payload, src := EmptySHA256, (*exact)(nil)
	switch {
	case a.Text != nil:
		payload = Hash(a.Text)
		r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(a.Text)), int64(len(a.Text))
	case a.Body != nil:
		if src, err = newExact(a.Body, a.Size); err != nil {
			stop()
			return nil, err
		}
		payload = Unsigned
		r.Body, r.ContentLength = src, a.Size
		if a.Size == 0 {
			r.Body = http.NoBody
		}
	}
	sign(r, path, a.Query, payload, c.o.Key, c.o.Secret.Open(), c.o.Region, c.o.Now())

	var sent atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { sent.Store(true) }})
	r = r.WithContext(ctx)
	if !a.Change {
		late := time.AfterFunc(readTime, stop)
		defer late.Stop()
	}
	res, err := c.http.RoundTrip(r)
	if err != nil {
		stop()
		if src != nil {
			if cut := src.failed(); cut != nil {
				return nil, &Cut{cut}
			}
		}
		c.o.Log.Debug("s3: no answer", "method", a.Method, "sent", sent.Load())
		if a.Change && sent.Load() {
			return nil, objects.ErrUnclear
		}
		return nil, objects.ErrAway
	}
	if at, err := http.ParseTime(res.Header.Get("Date")); err == nil {
		c.clock.Store(at.Unix())
	}
	res.Body = &answer{body: res.Body, stop: stop}
	if res.StatusCode/100 == 2 || res.StatusCode == http.StatusNotModified {
		return res, nil
	}
	defer res.Body.Close()
	code := ""
	if a.Method != http.MethodHead {
		code = readError(res.Body)
	}
	no := refusal(res.StatusCode, code, a.Change)
	c.o.Log.Debug("s3: refused", "method", a.Method, "status", res.StatusCode, "code", no.Code)
	return nil, no
}

// answer is a body that ends its request when it is closed or stands still.
type answer struct {
	body io.ReadCloser
	stop context.CancelFunc
}

func (a *answer) Read(p []byte) (int, error) {
	late := time.AfterFunc(stillTime, a.stop)
	defer late.Stop()
	n, err := a.body.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = objects.ErrAway
	}
	return n, err
}

func (a *answer) Close() error {
	a.stop()
	return a.body.Close()
}
