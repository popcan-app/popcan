package pipe

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func echo(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(c, c); _ = c.Close() }()
		}
	}()
	return l.Addr().String()
}

// umask belongs to the whole process, and Listen changes it for a moment.
var umask sync.Mutex

func served(t *testing.T, targets ...string) func() net.Conn {
	t.Helper()
	umask.Lock()
	defer umask.Unlock()
	dir, err := os.MkdirTemp("", "pipe")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	at := filepath.Join(dir, "pipe")
	if err := os.WriteFile(at, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := Listen(t.Context(), at)
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(at); err != nil || fi.Mode().Perm() != 0o660 {
		t.Fatal(fi.Mode(), err)
	}
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- Serve(ctx, l, targets) }()
	t.Cleanup(func() {
		stop()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	})
	return func() net.Conn {
		c, err := net.Dial("unix", at)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		return c
	}
}

func TestBytesGoThroughUnchanged(t *testing.T) {
	t.Parallel()
	app := echo(t)
	c := served(t, app)()
	if err := Ask(t.Context(), c, app); err != nil {
		t.Fatal(err)
	}
	sent := bytes.Repeat([]byte("line\n\x00+-"), 100_000)
	go func() {
		_, _ = c.Write(sent)
		_ = c.(*net.UnixConn).CloseWrite()
	}()
	got, err := io.ReadAll(c)
	if err != nil || !bytes.Equal(got, sent) {
		t.Fatal(len(got), err)
	}
}

func TestOnlyWhatIsOnTheList(t *testing.T) {
	t.Parallel()
	app, other := echo(t), echo(t)
	gone, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_ = gone.Close()
	dial := served(t, app, gone.Addr().String())
	for _, target := range []string{other, "", app + " ", gone.Addr().String(), strings.Repeat("a", maxLine+10)} {
		if err := Ask(t.Context(), dial(), target); !errors.Is(err, ErrRefused) {
			t.Errorf("%.40q: %v", target, err)
		}
	}
	if err := Serve(t.Context(), gone, nil); err == nil {
		t.Error("a pipe to nowhere")
	}
}

func TestThereIsRoomForSoManyConnections(t *testing.T) {
	t.Parallel()
	app := echo(t)
	dial := served(t, app)
	var last net.Conn
	for range most {
		last = dial()
		if err := Ask(t.Context(), last, app); err != nil {
			t.Fatal(err)
		}
	}
	if err := Ask(t.Context(), dial(), app); !errors.Is(err, ErrRefused) {
		t.Fatalf("one more: %v", err)
	}
	_ = last.Close()
	for end := time.Now().Add(10 * time.Second); Ask(t.Context(), dial(), app) != nil; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("a place that is free again is not given")
		}
	}
}

func TestAnAppThatDoesNotAnswerIsNotWaitedForForever(t *testing.T) {
	t.Parallel()
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	ctx, stop := context.WithCancel(t.Context())
	go func() {
		_, _ = b.Read(make([]byte, 100))
		stop()
	}()
	if err := Ask(ctx, a, "web:80"); err == nil {
		t.Fatal("no answer, yet it is open")
	}
}
