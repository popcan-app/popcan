package mitm

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/traffic"
)

type countingConn struct {
	net.Conn
	writes int
}

func (c *countingConn) Write(b []byte) (int, error) {
	c.writes++
	return c.Conn.Write(b)
}

func answer(t *testing.T, server func(io.Writer), read func(*http.Response)) int {
	t.Helper()
	app, client := net.Pipe()
	up, far := net.Pipe()
	t.Cleanup(func() { _, _, _, _ = app.Close(), client.Close(), up.Close(), far.Close() })
	c := &countingConn{Conn: client}
	p := &Proxy{Record: func(traffic.Flow) {}}
	done := make(chan struct{})
	go func() { defer close(done); defer client.Close(); p.http(c, up, Conn{}, traffic.Flow{}) }()
	go func() {
		if _, err := http.ReadRequest(bufio.NewReader(far)); err == nil {
			server(far)
		}
	}()
	_ = app.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(app, "GET / HTTP/1.1\r\nHost: a.example\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(app), nil)
	if err != nil {
		t.Fatal(err)
	}
	read(resp)
	_ = app.Close()
	<-done
	return c.writes
}

const manyHeaders = "Content-Type: text/plain\r\nDate: x\r\nServer: x\r\nEtag: x\r\nVary: x\r\nAge: 1\r\nX-A: 1\r\nX-B: 2\r\n"

func TestAnAnswerTakesFewWrites(t *testing.T) {
	small := strings.Repeat("a", 2000)
	big := strings.Repeat("b", 256<<10)
	for _, c := range []struct {
		name, head, body, want string
		most                   int
	}{
		{"a small answer", "HTTP/1.1 200 OK\r\nContent-Length: 2000\r\n" + manyHeaders + "\r\n", small, small, 2},
		{"small chunks", "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n" + manyHeaders + "\r\n", strings.Repeat("5\r\nhello\r\n", 100) + "0\r\n\r\n", strings.Repeat("hello", 100), 2},
		{"a big answer", "HTTP/1.1 200 OK\r\nContent-Length: 262144\r\n" + manyHeaders + "\r\n", big, big, 80},
	} {
		t.Run(c.name, func(t *testing.T) {
			n := answer(t, func(w io.Writer) { _, _ = io.WriteString(w, c.head+c.body) }, func(r *http.Response) {
				if b, err := io.ReadAll(r.Body); err != nil || string(b) != c.want || r.Header.Get("X-B") != "2" {
					t.Errorf("%d bytes, %v", len(b), err)
				}
			})
			t.Logf("%d writes", n)
			if n > c.most {
				t.Errorf("%d writes, at most %d", n, c.most)
			}
		})
	}
}

func TestAStreamIsNotHeldBack(t *testing.T) {
	for _, head := range []string{"Transfer-Encoding: chunked\r\n", "Connection: close\r\n"} {
		next := make(chan struct{})
		chunked := strings.HasPrefix(head, "Transfer")
		frame := func(s string) string {
			if chunked {
				return "6\r\n" + s + "\r\n"
			}
			return s
		}
		answer(t, func(w io.Writer) {
			_, _ = io.WriteString(w, "HTTP/1.1 200 OK\r\n"+head+"\r\n")
			for _, s := range []string{"first\n", "secon\n", "third\n"} {
				<-next
				_, _ = io.WriteString(w, frame(s))
			}
			<-next
			if chunked {
				_, _ = io.WriteString(w, "0\r\n\r\n")
			}
			_ = w.(net.Conn).Close()
		}, func(r *http.Response) {
			b := make([]byte, 6)
			for _, want := range []string{"first\n", "secon\n", "third\n"} {
				next <- struct{}{}
				if _, err := io.ReadFull(r.Body, b); err != nil || string(b) != want {
					t.Fatalf("%q, %v", b, err)
				}
			}
			next <- struct{}{}
			if rest, err := io.ReadAll(r.Body); err != nil || len(rest) != 0 {
				t.Errorf("%q, %v", rest, err)
			}
		})
	}
}

func TestAPieceOfTheNextChunkHoldsNothingBack(t *testing.T) {
	seen := make(chan struct{})
	answer(t, func(w io.Writer) {
		_, _ = io.WriteString(w, "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n5\r\nfirst\r\n6")
		select {
		case <-seen:
		case <-time.After(5 * time.Second):
			t.Error("the first chunk waits for the second")
		}
		_, _ = io.WriteString(w, "\r\nsecond\r\n0\r\n\r\n")
	}, func(r *http.Response) {
		b := make([]byte, 5)
		if _, err := io.ReadFull(r.Body, b); err != nil || string(b) != "first" {
			t.Errorf("%q, %v", b, err)
		}
		close(seen)
		if rest, err := io.ReadAll(r.Body); err != nil || string(rest) != "second" {
			t.Errorf("%q, %v", rest, err)
		}
	})
}
