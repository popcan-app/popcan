package pipe

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func led(t *testing.T) (dial func() net.Conn, socket string) {
	t.Helper()
	umask.Lock()
	dir, err := os.MkdirTemp("", "way")
	umask.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket = filepath.Join(dir, "in")
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- Lead(ctx, l, socket, "storage") }()
	t.Cleanup(func() {
		stop()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	})
	return func() net.Conn {
		c, err := net.Dial("tcp4", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		return c
	}, socket
}

func TestAnAppReachesPopcanByTheNameOfTheService(t *testing.T) {
	t.Parallel()
	dial, socket := led(t)
	if got, err := io.ReadAll(dial()); len(got) > 0 || err != nil && !errors.Is(err, net.ErrClosed) && !cut(err) {
		t.Fatalf("Popcan is away: %q, %v", got, err)
	}
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	sent := bytes.Repeat([]byte("line\n\x00+-"), 100_000)
	c := dial()
	go func() {
		_, _ = c.Write(sent)
		_ = c.(*net.TCPConn).CloseWrite()
	}()
	in, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if name, ok := Answer(in, []string{"mail", "storage"}); !ok || name != "storage" {
		t.Fatal(name, ok)
	}
	got, err := io.ReadAll(in)
	if err != nil || !bytes.Equal(got, sent) {
		t.Fatal(len(got), err)
	}
	if _, err := io.WriteString(in, "after the end"); err != nil {
		t.Fatal(err)
	}
	_ = in.Close()
	if back, err := io.ReadAll(c); err != nil || string(back) != "after the end" {
		t.Fatalf("%q %v", back, err)
	}

	again := dial()
	if in, err = l.Accept(); err != nil {
		t.Fatal(err)
	}
	if _, ok := Answer(in, []string{"mail"}); ok {
		t.Fatal("a service nobody gave the app")
	}
	if got, _ := io.ReadAll(again); len(got) > 0 {
		t.Fatalf("%q", got)
	}
}

func cut(err error) bool {
	_, ok := errors.AsType[*net.OpError](err)
	return ok
}
