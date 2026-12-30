package mitm

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

var errCut = errors.New("mitm: the request was cut off")

// upload is a request on its way to the server while the answer is read: a server may answer first, or ask for the body.
type upload struct {
	body   io.ReadCloser
	out    *bufio.Writer
	kept   capture
	moved  atomic.Int64
	broken bool
	done   chan error
}

func (u *upload) Read(b []byte) (int, error) {
	if err := u.out.Flush(); err != nil {
		return 0, err
	}
	n, err := u.body.Read(b)
	_, _ = u.kept.Write(b[:n])
	u.moved.Add(int64(n))
	if err != nil && !errors.Is(err, io.EOF) {
		u.broken = true
	}
	return n, err
}

func (u *upload) Close() error { return u.body.Close() }

func (p *Proxy) send(req *http.Request, up net.Conn) *upload {
	u := &upload{out: bufio.NewWriter(up), done: make(chan error, 1)}
	if req.Body != nil && req.Body != http.NoBody {
		u.body, req.Body = req.Body, u
	}
	go func() {
		err := errCut
		defer func() {
			if u.broken || errors.Is(err, errCut) {
				_ = up.SetReadDeadline(time.Now())
			}
			u.done <- err
		}()
		defer p.survive()
		err = errors.Join(req.Write(struct {
			io.Writer
			io.ByteWriter
		}{u.out, u.out}), u.out.Flush())
	}()
	return u
}

// asked says whether the app still holds the body back until the server wants it.
func (u *upload) asked(req *http.Request) bool {
	return u.body != nil && u.moved.Load() == 0 && strings.EqualFold(req.Header.Get("Expect"), "100-continue")
}

// end returns once nothing reads the request any more. The rest of it may come for as long as it moves, or is cut off at once.
func (u *upload) end(client, up net.Conn, cut bool, idle time.Duration) error {
	for last := int64(-1); !cut; {
		select {
		case err := <-u.done:
			return err
		case <-time.After(idle):
			n := u.moved.Load()
			cut, last = n == last, n
		}
	}
	select {
	case err := <-u.done:
		return err
	default:
	}
	_, _ = client.SetReadDeadline(time.Now()), up.SetWriteDeadline(time.Now())
	<-u.done
	return errCut
}

// response reads up to the final answer and passes on what the server says before it. All of these heads share one limit.
func response(out io.Writer, ur *bufio.Reader, req *http.Request) (resp *http.Response, wanted bool, err error) {
	for {
		resp, err = http.ReadResponse(ur, req)
		if err != nil || resp.StatusCode < 100 || resp.StatusCode > 199 || resp.StatusCode == http.StatusSwitchingProtocols {
			return resp, wanted, err
		}
		wanted = wanted || resp.StatusCode == http.StatusContinue
		if !req.ProtoAtLeast(1, 1) {
			continue
		}
		_, _ = fmt.Fprintf(out, "HTTP/1.1 %s\r\n", resp.Status)
		_ = resp.Header.Write(out)
		_, _ = io.WriteString(out, "\r\n")
	}
}
