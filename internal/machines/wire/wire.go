// Package wire is what the machines of one Popcan say to each other: messages, codes, limits and the interfaces they meet at.
package wire

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/ids"
)

// Protocol changes with every change to a message here.
const Protocol = 14

const (
	MaxMachines = 16
	MaxMessage  = 1 << 20
	// MaxOrder has room for the largest plan of an app and its secrets.
	MaxOrder     = 6 << 20
	MaxAnswer    = 4 << 20
	MaxAddresses = 8
	// MTU leaves room for WireGuard, UDP and IPv6 in a packet of 1280 bytes, the smallest every line carries.
	MTU        = 1200
	SpeedBytes = 64 << 20
)

// Ports in the tunnel. Every port but these is closed.
const (
	PortOrders  = 7400
	PortPhone   = 7300
	PortApps    = 7410
	PortPublic  = 7330
	PortEgress  = 7320
	PortBackups = 7420
	PortCopies  = 7430
	// PortShelf is where a machine keeps backups of the main one.
	PortShelf = 7450
)

// Paths. HelloPath, LinkPath and RemovedPath are at the panel's address, all others are at PortOrders in the tunnel.
const (
	HelloPath = "/api/v1/machines/hello"
	LinkPath  = "/machines/link"
	// RemovedPath takes an AskRemoved. A machine that was removed no longer gets into the tunnel to be told there.
	RemovedPath = "/machines/removed"
	JoinPath    = "/v1/join"
	OrdersPath  = "/v1/orders"
	AskPath     = "/v1/ask"
	FactsPath   = "/v1/facts"
	EventsPath  = "/v1/events"
	// SpeedPath sends SpeedBytes at most that mean nothing, for as long as somebody reads.
	SpeedPath = "/v1/speed"
)

var (
	// Range holds every address in the tunnel. Main is the machine with the panel, helpers begin right after it.
	Range = netip.MustParsePrefix("10.77.0.0/16")
	Main  = netip.MustParseAddr("10.77.0.1")

	helpers = netip.MustParsePrefix("10.77.0.0/24")
	joining = netip.MustParsePrefix("10.77.128.0/17")
)

// Names is where a machine that is an exit answers names, over TCP. No machine has this address: only PortPublic knows it.
var Names = netip.MustParseAddrPort("10.77.1.53:53")

var ErrMessage = errors.New("wire: not a message")

// Net is one end of the tunnel. wgnet.Tun is one.
type Net interface {
	Dial(ctx context.Context, to netip.AddrPort) (net.Conn, error)
	Listen(at netip.AddrPort) (net.Listener, error)
}

// Ids are made with ids.New and these.
const (
	MachineID = "m_"
	OrderID   = "o_"
	RunID     = "r_"
)

func ValidMachine(id string) bool { return ids.Valid(id, MachineID) }

// Helper says that a is an address a machine keeps, and not that of the main machine.
func Helper(a netip.Addr) bool {
	return helpers.Contains(a) && a != Main && a != helpers.Addr() && a.As4()[3] != 255
}

func Joining(a netip.Addr) bool { return joining.Contains(a) }

type Message interface{ Check() error }

// Decode reads one message of at most limit bytes. It refuses fields it does not know and anything behind it. What it
// cannot read is ErrProtocol when the message names another version, else ErrMessage.
func Decode(r io.Reader, limit int64, into Message) error {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || int64(len(b)) > limit {
		return ErrMessage
	}
	err = strict(b, into)
	if err == nil {
		err = into.Check()
	}
	if err != nil && otherProtocol(b) {
		return ErrProtocol
	}
	return err
}

func otherProtocol(b []byte) bool {
	var m struct {
		Protocol int `json:"protocol"`
	}
	return json.Unmarshal(b, &m) == nil && m.Protocol > 0 && m.Protocol != Protocol
}

func strict(b []byte, into any) error {
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	if d.Decode(into) != nil {
		return ErrMessage
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return ErrMessage
	}
	return nil
}

func word(s string, most int) bool {
	return len(s) <= most && utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
	})
}
