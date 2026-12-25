package public

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"strings"
	"time"
)

const (
	resolvConf   = "/etc/resolv.conf"
	maxConf      = 64 << 10
	maxResolvers = 3
	maxQuery     = 4 << 10
	header       = 12
	nameWait     = 3 * time.Second
	idle         = 30 * time.Second
)

var errNoAnswer = errors.New("public: no resolver answered")

func resolvers(path string) []netip.AddrPort {
	f, err := os.Open(path) //nolint:gosec // a constant, or a file of a test
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	b, _ := io.ReadAll(io.LimitReader(f, maxConf))
	var out []netip.AddrPort
	for line := range strings.Lines(string(b)) {
		w := strings.Fields(line)
		if len(w) < 2 || w[0] != "nameserver" || len(out) == maxResolvers {
			continue
		}
		if a, err := netip.ParseAddr(w[1]); err == nil && !a.IsUnspecified() {
			out = append(out, netip.AddrPortFrom(a.Unmap(), 53))
		}
	}
	return out
}

// answer hands the questions on c to the machine's own resolvers as they are. Whoever asked reads the answers.
func (w *Way) answer(c net.Conn) {
	defer func() { _ = c.Close() }()
	for {
		_ = c.SetDeadline(time.Now().Add(idle))
		q, err := readFrame(c)
		if err != nil || len(q) < header || len(q) > maxQuery {
			return
		}
		a, err := w.ask(q)
		if err != nil || writeFrame(c, a) != nil {
			return
		}
	}
}

func (w *Way) ask(q []byte) ([]byte, error) {
	for _, at := range w.o.Resolvers() {
		if a, err := exchange("udp", at, q); err == nil {
			return a, nil
		}
	}
	return nil, errNoAnswer
}

func exchange(network string, at netip.AddrPort, q []byte) ([]byte, error) {
	c, err := (&net.Dialer{Timeout: nameWait}).DialContext(context.Background(), network, at.String())
	if err != nil {
		return nil, err
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(nameWait))
	if network == "tcp" {
		if err := writeFrame(c, q); err != nil {
			return nil, err
		}
		return readFrame(c)
	}
	if _, err := c.Write(q); err != nil {
		return nil, err
	}
	b := make([]byte, 1<<16)
	for {
		n, err := c.Read(b)
		if err != nil {
			return nil, err
		}
		if n < header || b[0] != q[0] || b[1] != q[1] {
			continue
		}
		if cut := b[2]&2 != 0; cut {
			return exchange("tcp", at, q)
		}
		return b[:n], nil
	}
}

func readFrame(c net.Conn) ([]byte, error) {
	var size [2]byte
	if _, err := io.ReadFull(c, size[:]); err != nil {
		return nil, err
	}
	b := make([]byte, binary.BigEndian.Uint16(size[:]))
	_, err := io.ReadFull(c, b)
	return b, err
}

func writeFrame(c net.Conn, b []byte) error {
	if len(b) > 1<<16-1 {
		return errNoAnswer
	}
	_, err := c.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(b))), b...)) //nolint:gosec // checked above
	return err
}
