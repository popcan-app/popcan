// Package pipe joins one unix socket with named ports of one server app, and ports of its own with a socket of Popcan. It
// runs in the app's network.
package pipe

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	MaxTargets = 16
	maxLine    = 300
	greet      = 10 * time.Second
	reach      = 10 * time.Second
	// most is for each direction.
	most = 256
	// buffer bounds what the kernel holds for each direction of a socket. It counts against the memory of the container,
	// and left alone it grows to megabytes for every connection whose reader is slow.
	buffer = 64 << 10

	Yes = '+'
	No  = '-'
)

var ErrRefused = errors.New("pipe: the app does not take the connection")

// Serve answers on l until ctx ends. Each connection names a target of the list in its first line.
func Serve(ctx context.Context, l net.Listener, targets []string) error {
	if len(targets) == 0 || len(targets) > MaxTargets {
		return errors.New("pipe: no targets")
	}
	return each(ctx, l, func(c net.Conn) { serve(ctx, c, targets) })
}

func each(ctx context.Context, l net.Listener, do func(c net.Conn)) error {
	defer context.AfterFunc(ctx, func() { _ = l.Close() })()
	places := make(chan struct{}, most)
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case places <- struct{}{}:
			go func() {
				defer func() { <-places }()
				do(c)
			}()
		default:
			_ = c.Close()
		}
	}
}

// Lead takes what the app opens on l to the socket of Popcan and names the service there. While Popcan is away the app is
// connected and cut.
func Lead(ctx context.Context, l net.Listener, socket, service string) error {
	return each(ctx, l, func(c net.Conn) {
		defer c.Close()
		Bound(c)
		d := net.Dialer{Timeout: reach}
		to, err := d.DialContext(ctx, "unix", socket)
		if err != nil {
			return
		}
		defer to.Close()
		Bound(to)
		if Ask(ctx, to, service) != nil {
			return
		}
		defer context.AfterFunc(ctx, func() { _ = c.Close(); _ = to.Close() })()
		join(c, to)
	})
}

func serve(ctx context.Context, c net.Conn, targets []string) {
	defer c.Close()
	Bound(c)
	_ = c.SetDeadline(time.Now().Add(greet))
	target, err := Line(c)
	if err != nil || !slices.Contains(targets, target) {
		_, _ = c.Write([]byte{No})
		return
	}
	d := net.Dialer{Timeout: reach}
	app, err := d.DialContext(ctx, "tcp4", target)
	if err != nil {
		_ = c.SetDeadline(time.Now().Add(greet))
		_, _ = c.Write([]byte{No})
		return
	}
	defer app.Close()
	Bound(app)
	_ = c.SetDeadline(time.Now().Add(greet))
	if _, err := c.Write([]byte{Yes}); err != nil {
		return
	}
	_ = c.SetDeadline(time.Time{})
	defer context.AfterFunc(ctx, func() { _ = c.Close(); _ = app.Close() })()
	join(c, app)
}

// Bound keeps the kernel from holding more than buffer for each direction of c.
func Bound(c net.Conn) {
	if b, ok := c.(interface {
		SetReadBuffer(bytes int) error
		SetWriteBuffer(bytes int) error
	}); ok {
		_, _ = b.SetReadBuffer(buffer), b.SetWriteBuffer(buffer)
	}
}

// Answer reads the first line of a connection to a socket of Ask and says whether it is one of names. The connection is
// closed when it is not.
func Answer(c net.Conn, names []string) (string, bool) {
	_ = c.SetDeadline(time.Now().Add(greet))
	name, err := Line(c)
	if err != nil || !slices.Contains(names, name) {
		_, _ = c.Write([]byte{No})
		_ = c.Close()
		return "", false
	}
	if _, err := c.Write([]byte{Yes}); err != nil {
		_ = c.Close()
		return "", false
	}
	return name, c.SetDeadline(time.Time{}) == nil
}

// Line reads the first line of a connection byte by byte, so that nothing after it is lost.
func Line(c net.Conn) (string, error) {
	var b strings.Builder
	one := make([]byte, 1)
	for b.Len() <= maxLine {
		if _, err := io.ReadFull(c, one); err != nil {
			return "", err
		}
		if one[0] == '\n' {
			return b.String(), nil
		}
		b.WriteByte(one[0])
	}
	return "", ErrRefused
}

func join(a, b net.Conn) {
	var wg sync.WaitGroup
	for _, x := range [][2]net.Conn{{a, b}, {b, a}} {
		wg.Go(func() {
			if _, err := io.Copy(x[0], x[1]); err != nil {
				_ = a.Close()
				_ = b.Close()
				return
			}
			if h, ok := x[0].(interface{ CloseWrite() error }); ok {
				_ = h.CloseWrite()
			}
		})
	}
	wg.Wait()
}

// Ask names the target on a new connection to a pipe. After it the connection is the app's.
func Ask(ctx context.Context, c net.Conn, target string) error {
	defer context.AfterFunc(ctx, func() { _ = c.SetDeadline(time.Unix(1, 0)) })()
	_ = c.SetDeadline(time.Now().Add(greet + reach))
	if _, err := io.WriteString(c, target+"\n"); err != nil {
		return ErrRefused
	}
	answer := make([]byte, 1)
	if _, err := io.ReadFull(c, answer); err != nil || answer[0] != Yes {
		return ErrRefused
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return c.SetDeadline(time.Time{})
}

// Listen makes the socket for the group of its folder alone. The folder gives the group, which this process cannot.
func Listen(ctx context.Context, path string) (net.Listener, error) {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	defer syscall.Umask(syscall.Umask(0o117))
	var l net.ListenConfig
	return l.Listen(ctx, "unix", path)
}
