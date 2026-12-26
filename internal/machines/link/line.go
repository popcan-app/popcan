// Package link is both ends of the tunnel between the machines of one Popcan: WireGuard over UDP or a WebSocket.
package link

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"

	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/wgnet"
)

// Away is how long a machine may be silent before it counts as away.
const Away = 30 * time.Second

// CopyStreams is how many connections a large copy should use at once: on a line that loses packets each has a speed of
// its own.
const CopyStreams = 16

const dialIn = 20 * time.Second

var (
	ErrRefused = errors.New("link: nobody listens there")
	ErrOptions = errors.New("link: the key or an address is missing")
)

// Way is what carries the packets.
type Way string

const (
	None Way = ""
	UDP  Way = "udp"
	Web  Way = "web"
)

// line is WireGuard with the stack behind it.
type line struct {
	tun *wgnet.Tun
	dev *device.Device
}

func newLine(key wire.PrivateKey, address netip.Addr, bind conn.Bind, port uint16) (*line, error) {
	tun, err := wgnet.New([]netip.Addr{address}, wire.MTU)
	if err != nil {
		return nil, err
	}
	dev := device.NewDevice(tun, bind, device.NewLogger(device.LogLevelSilent, ""))
	l := &line{tun: tun, dev: dev}
	if err := errors.Join(tun.Steady(), dev.IpcSet("private_key="+key.OpenHex()+"\nlisten_port="+strconv.Itoa(int(port))+"\n")); err != nil {
		dev.Close()
		return nil, errors.New("link: the tunnel cannot be set up")
	}
	return l, nil
}

type heard struct {
	in, out   uint64
	handshake time.Time
	way       Way
	from      netip.Addr
}

func (l *line) peers() map[wire.Key]heard {
	text, err := l.dev.IpcGet()
	if err != nil {
		return nil
	}
	out := map[wire.Key]heard{}
	var key wire.Key
	var h heard
	var seconds int64
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		k, v, _ := strings.Cut(sc.Text(), "=")
		switch k {
		case "public_key":
			b, err := hex.DecodeString(v)
			if err != nil || len(b) != len(key) {
				return nil
			}
			key, h = wire.Key(b), heard{}
		case "endpoint":
			h.way = UDP
			if from, ok := strings.CutPrefix(v, string(Web)); ok {
				h.way = Web
				h.from, _ = netip.ParseAddr(strings.TrimSpace(from))
			} else if at, err := netip.ParseAddrPort(v); err == nil {
				h.from = at.Addr().Unmap()
			}
		case "last_handshake_time_sec":
			seconds, _ = strconv.ParseInt(v, 10, 64)
		case "last_handshake_time_nsec":
			if n, _ := strconv.ParseInt(v, 10, 64); seconds != 0 || n != 0 {
				h.handshake = time.Unix(seconds, n)
			}
		case "tx_bytes":
			h.out, _ = strconv.ParseUint(v, 10, 64)
		case "rx_bytes":
			h.in, _ = strconv.ParseUint(v, 10, 64)
		default:
			continue
		}
		if !key.IsZero() {
			out[key] = h
		}
	}
	return out
}

func (l *line) peer(k wire.Key) *device.Peer { return l.dev.LookupPeer(device.NoisePublicKey(k)) }

// dial asks anew when the line is new, because what was lost before is sent again only after 1, 2 and 4 seconds.
func (l *line) dial(ctx context.Context, to netip.AddrPort, renewed func() <-chan struct{}) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, dialIn)
	defer cancel()
	for {
		again := renewed()
		once, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer stop()
			select {
			case <-again:
			case <-done:
			}
		}()
		c, err := l.tun.Dial(once, to)
		close(done)
		if err == nil {
			return c, nil
		}
		select {
		case <-again:
			if ctx.Err() == nil && !errors.Is(err, wgnet.ErrRefused) {
				continue
			}
		default:
		}
		return nil, dialError(err)
	}
}

func dialError(err error) error {
	if errors.Is(err, wgnet.ErrRefused) {
		return ErrRefused
	}
	return errors.Join(wire.ErrAway, err)
}

// duplex is what the stack's connections can do besides net.Conn.
type duplex interface {
	net.Conn
	CloseRead() error
	CloseWrite() error
}
