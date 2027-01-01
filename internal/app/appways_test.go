package app

import (
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/appposts/apppoststest"
	"github.com/popcan-app/popcan/internal/serverapps/pipe"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestAppsWriteThroughTheirWays(t *testing.T) {
	t.Parallel()
	a := &App{Log: slog.New(slog.DiscardHandler)}
	a.openPostWays()
	t.Cleanup(func() {
		for _, end := range a.closers {
			if err := end(); err != nil {
				t.Error(err)
			}
		}
	})
	for _, w := range spec.AllWays() {
		if w.Name != spec.WayStorage && w.Name != spec.WaySignIn && a.inwards()[w.Name] == nil {
			t.Errorf("nobody takes what comes at %+v", w)
		}
	}
	gate := gateOf(t, a, "shelf")
	dial := func(way string) *textproto.Conn {
		c, err := (&net.Dialer{}).DialContext(t.Context(), "tcp4", gate[way])
		if err != nil {
			t.Fatal(err)
		}
		out := textproto.NewConn(c)
		t.Cleanup(func() { _ = out.Close() })
		return out
	}
	write := func(wantMessage, wantMail int) {
		t.Helper()
		m := dial(spec.WayMessages)
		if err := m.PrintfLine("POST /message HTTP/1.1\r\nHost: a\r\nContent-Length: 15\r\n\r\n%s", `{"message":"a"}`); err != nil {
			t.Fatal(err)
		}
		if line, err := m.ReadLine(); err != nil || !strings.HasSuffix(line, http.StatusText(wantMessage)) {
			t.Error(line, err)
		}
		s := dial(spec.WayMail)
		hear := func(code int) {
			t.Helper()
			if got, words, err := s.ReadResponse(0); got != code {
				t.Fatal(got, words, err)
			}
		}
		hear(220)
		for _, l := range []string{"EHLO a", "MAIL FROM:<shelf@popcan.internal>", "RCPT TO:<owner@popcan.internal>"} {
			_ = s.PrintfLine("%s", l)
			hear(250)
		}
		_ = s.PrintfLine("DATA")
		hear(354)
		w := s.DotWriter()
		_, _ = io.WriteString(w, "Subject: Hello\r\n\r\na\r\n")
		_ = w.Close()
		hear(wantMail)
	}
	write(http.StatusServiceUnavailable, 451)
	to := &apppoststest.Taker{}
	a.serverSide.posts.keepWith(to)
	write(http.StatusOK, 250)
	got := to.Posts()
	if len(got) != 2 || got[0].Kind != appposts.Message || got[1].Kind != appposts.Mail || got[0].App != "shelf" || got[1].App != "shelf" {
		t.Errorf("%+v", got)
	}
}

// gateOf is the gate of one app, with the pipe of its network and the socket of Popcan, and says where each way begins.
func gateOf(t *testing.T, a *App, app string) map[string]string {
	t.Helper()
	dir, err := os.MkdirTemp("", "way")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	at := filepath.Join(dir, "in")
	in, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", at)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = in.Close() })
	names, out := []string{spec.WayMessages, spec.WayMail}, map[string]string{}
	go func() {
		for {
			c, err := in.Accept()
			if err != nil {
				return
			}
			go func() {
				if way, ok := pipe.Answer(c, names); ok {
					a.inwards().Take(t.Context(), app, way, c)
				}
			}()
		}
	}()
	for _, name := range names {
		l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		out[name] = l.Addr().String()
		go func() { _ = pipe.Lead(t.Context(), l, at, name) }()
	}
	return out
}
