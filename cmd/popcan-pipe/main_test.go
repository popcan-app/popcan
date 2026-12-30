package main

import (
	"bufio"
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/pipe"
)

func TestThePipeLeadsToTheApp(t *testing.T) {
	t.Parallel()
	app, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app.Close() }()
	go func() {
		if c, err := app.Accept(); err == nil {
			_, _ = io.WriteString(c, "hello\n")
			_ = c.Close()
		}
	}()
	dir, err := os.MkdirTemp("", "pipe")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	at := filepath.Join(dir, "pipe")
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- run(ctx, []string{at, app.Addr().String()}) }()
	var c net.Conn
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		if c, err = (&net.Dialer{}).DialContext(ctx, "unix", at); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal(err)
		}
	}
	defer func() { _ = c.Close() }()
	if err := pipe.Ask(ctx, c, app.Addr().String()); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(c).ReadString('\n'); line != "hello\n" {
		t.Fatal(line, err)
	}
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestThePipeLeadsToPopcan(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp("", "way")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	free, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(free.Addr().String())
	_ = free.Close()
	at := filepath.Join(dir, "in")
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", at)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- run(ctx, []string{"-to", at, "-way", "storage=" + port}) }()
	var c net.Conn
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		if c, err = (&net.Dialer{}).DialContext(ctx, "tcp4", "127.0.0.1:"+port); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal(err)
		}
	}
	defer func() { _ = c.Close() }()
	in, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	if name, ok := pipe.Answer(in, []string{"storage"}); !ok || name != "storage" {
		t.Fatal(name, ok)
	}
	_ = in.Close()
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestThePipeNeedsATarget(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{nil, {"socket"}, {"-to", "in"}, {"-way", "storage=9000"}, {"-to", "in", "-way", "storage=0"}, {"-to", "in", "-way", "=1"}} {
		if err := run(t.Context(), args); err == nil {
			t.Error("it began with", args)
		}
	}
}
