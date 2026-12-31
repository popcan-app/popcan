package api_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

type pipes chan net.Conn

func (p pipes) Accept() (net.Conn, error) {
	c, ok := <-p
	if !ok {
		return nil, net.ErrClosed
	}
	return c, nil
}

func (p pipes) Close() error {
	close(p)
	return nil
}

func (pipes) Addr() net.Addr { return &net.TCPAddr{} }

type slow struct{ left, second int }

func (s *slow) Read(b []byte) (int, error) {
	if s.left == 0 {
		return 0, io.EOF
	}
	n := min(len(b), s.second, s.left)
	time.Sleep(time.Duration(n) * time.Second / time.Duration(s.second))
	s.left -= n
	return n, nil
}

func TestALargeBodyHasTimeForASlowLine(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		name         string
		limit        int64
		size, second int
		want         int
	}{
		{"16 MiB", 16 << 20, 16 << 20, 40 << 10, http.StatusNoContent},
		{"3 MiB", 3 << 20, 3 << 20, 40 << 10, http.StatusNoContent},
		{"a line that stands still", 3 << 20, 3 << 20, 1 << 10, http.StatusRequestTimeout},
		{"no limit of its own", 0, 1 << 20, 40 << 10, http.StatusRequestTimeout},
	} {
		t.Run(x.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, got := api.New(nil), 0
				op := huma.Operation{OperationID: "put", Method: http.MethodPut, Path: "/put", MaxBodyBytes: x.limit}
				api.Register(s, api.Public(op), func(_ context.Context, in *struct{ RawBody []byte }) (*struct{}, error) {
					got = len(in.RawBody)
					return nil, nil
				})
				line := make(pipes)
				srv := &http.Server{Handler: s.Mux, ReadHeaderTimeout: time.Second}
				go func() { _ = srv.Serve(line) }()
				client := &http.Transport{WriteBufferSize: 64 << 10, DialContext: func(context.Context, string, string) (net.Conn, error) {
					a, b := net.Pipe()
					line <- b
					return a, nil
				}}
				req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, "http://popcan/put", &slow{x.size, x.second})
				if err != nil {
					t.Fatal(err)
				}
				req.ContentLength = int64(x.size)
				res, err := client.RoundTrip(req)
				if err != nil {
					t.Fatal(err)
				}
				_ = res.Body.Close()
				if res.StatusCode != x.want || x.want == http.StatusNoContent && got != x.size {
					t.Error(res.StatusCode, got)
				}
				client.CloseIdleConnections()
				_ = srv.Close()
				time.Sleep(time.Second)
			})
		})
	}
}
