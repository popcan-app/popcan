// Package public opens public addresses from one machine for the apps of a phone on another.
package public

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/dialguard"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	dialWait = 10 * time.Second
	maxLine  = 80

	verb   = "CONNECT "
	opened = "OK"
	closed = "REFUSED"
	failed = "FAILED"
)

var (
	// ErrRefused: the address is not a public one.
	ErrRefused = errors.New("public: not a public address")
	ErrFailed  = errors.New("public: the address does not answer")
)

type Options struct {
	// Dial takes the place of the internet in tests.
	Dial func(ctx context.Context, to netip.AddrPort) (net.Conn, error)
	// Resolvers answer the names. Without them they are those of this machine.
	Resolvers func() []netip.AddrPort
	// Closed are the addresses of this machine itself: nothing leads to them from the inside.
	Closed func() []netip.Prefix
}

// Way is a machine as an exit.
type Way struct{ o Options }

func New(o Options) *Way {
	if o.Dial == nil {
		d := &net.Dialer{Timeout: dialWait, Control: dialguard.Public.Control(ErrRefused)}
		o.Dial = func(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
			return d.DialContext(ctx, "tcp", to.String())
		}
	}
	if o.Resolvers == nil {
		o.Resolvers = func() []netip.AddrPort { return resolvers(resolvConf) }
	}
	if o.Closed == nil {
		o.Closed = func() []netip.Prefix { return nil }
	}
	return &Way{o}
}

// Dial opens a public address from this machine. At wire.Names this machine answers names itself.
func (w *Way) Dial(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	if to == wire.Names {
		here, there := net.Pipe()
		go w.answer(there)
		return here, nil
	}
	to = netip.AddrPortFrom(to.Addr().Unmap(), to.Port())
	own := func(p netip.Prefix) bool { return p.Contains(to.Addr()) }
	if !to.IsValid() || to.Port() == 0 || !dialguard.Public.Allows(to.Addr()) || slices.ContainsFunc(w.o.Closed(), own) {
		return nil, ErrRefused
	}
	c, err := w.o.Dial(ctx, to)
	if err != nil && !errors.Is(err, ErrRefused) {
		err = ErrFailed
	}
	return c, err
}

// Open reads from c where it wants to go, says how that went and answers the connection there.
func (w *Way) Open(ctx context.Context, c net.Conn) (net.Conn, error) {
	ctx, stop := context.WithTimeout(ctx, dialWait)
	defer stop()
	_ = c.SetDeadline(time.Now().Add(dialWait))
	line, err := readLine(c)
	if err != nil {
		return nil, err
	}
	to, err := parse(line)
	var up net.Conn
	if err == nil {
		up, err = w.Dial(ctx, to)
	}
	word := opened
	switch {
	case errors.Is(err, ErrRefused):
		word = closed
	case err != nil:
		word = failed
	}
	_ = c.SetDeadline(time.Now().Add(dialWait))
	if _, werr := io.WriteString(c, word+"\n"); werr != nil && err == nil {
		_ = up.Close()
		return nil, werr
	}
	_ = c.SetDeadline(time.Time{})
	return up, err
}

// Through opens to from the machine at the address machine of the tunnel.
func Through(ctx context.Context, tun wire.Net, machine netip.Addr, to netip.AddrPort) (net.Conn, error) {
	ctx, stop := context.WithTimeout(ctx, dialWait)
	defer stop()
	c, err := tun.Dial(ctx, netip.AddrPortFrom(machine, wire.PortPublic))
	if err != nil {
		return nil, err
	}
	cut := context.AfterFunc(ctx, func() { _ = c.SetDeadline(time.Now()) })
	word := ""
	if _, err = io.WriteString(c, verb+to.String()+"\n"); err == nil {
		word, err = readLine(c)
	}
	if !cut() && err == nil {
		err = ctx.Err()
	}
	switch {
	case err == nil && word == closed:
		err = ErrRefused
	case err != nil || word != opened:
		// Not wire.ErrAway: a slow address or a full machine is no exit that is down, which may open the direct way.
		err = ErrFailed
	default:
		_ = c.SetDeadline(time.Time{})
		return c, nil
	}
	_ = c.Close()
	return nil, err
}

// From opens to from the machine at that address of the tunnel, or from this one when there is no address.
func (w *Way) From(ctx context.Context, tun wire.Net, machine netip.Addr, to netip.AddrPort) (net.Conn, error) {
	if !machine.IsValid() {
		return w.Dial(ctx, to)
	}
	return Through(ctx, tun, machine, to)
}

func parse(line string) (netip.AddrPort, error) {
	text, ok := strings.CutPrefix(line, verb)
	to, err := netip.ParseAddrPort(text)
	if !ok || err != nil || to.Port() == 0 || to.Addr().Zone() != "" {
		return netip.AddrPort{}, ErrRefused
	}
	return netip.AddrPortFrom(to.Addr().Unmap(), to.Port()), nil
}

// readLine takes nothing that comes after the line.
func readLine(c net.Conn) (string, error) {
	line, b := make([]byte, 0, maxLine), make([]byte, 1)
	for len(line) < maxLine {
		if _, err := io.ReadFull(c, b); err != nil {
			return "", err
		}
		if b[0] == '\n' {
			return string(line), nil
		}
		line = append(line, b[0])
	}
	return "", wire.ErrMessage
}
