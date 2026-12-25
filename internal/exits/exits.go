package exits

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"regexp"
	"time"

	"github.com/popcan-app/popcan/internal/routing"
)

var (
	ErrUnknown = errors.New("exits: unknown exit")
	ErrDown    = errors.New("exits: exit is down")
	ErrSpec    = errors.New("exits: invalid exit")
	ErrClosed  = errors.New("exits: pool closed")
	ErrNoProbe = errors.New("exits: nothing to probe through the exit")
)

const ReasonDenied = "exit-denied"

const (
	KindWireGuard = "wireguard"
	KindOpenVPN   = "openvpn"
	// KindMachine is another machine of the owner. It has no key, only an id.
	KindMachine  = "machine"
	MaxExits     = 48
	MaxReconnect = 300 * time.Second
)

type State string

const (
	Off        State = "off"
	Connecting State = "connecting"
	Up         State = "up"
	Down       State = "down"
)

type Spec struct {
	ID        string
	Kind      string
	WireGuard routing.WireGuard
	OpenVPN   routing.OpenVPN
	// Machine is the id of the machine for KindMachine.
	Machine   string
	Login     Login
	Reconnect time.Duration
}

type Login struct {
	Username string
	Password string
}

func ValidKind(k string) bool { return k == KindWireGuard || k == KindOpenVPN || k == KindMachine }

type Health struct {
	ID            string
	State         State
	LastHandshake time.Time
	RX            uint64
	TX            uint64
	Latency       time.Duration
	Error         string
}

type Pool interface {
	Apply(ctx context.Context, specs []Spec) error
	Dial(ctx context.Context, exit, network, addr string) (net.Conn, error)
	Health() []Health
	Probe(ctx context.Context, exit string) (time.Duration, error)
	Close() error
}

type Tokens interface {
	Device(token string) (device string, ok bool)
	Allowed(device, exit string) bool
}

type Meter interface {
	Add(device, exit string, n uint64)
}

func (s Spec) String() string { return fmt.Sprintf("exits.Spec{id:%s kind:%s}", s.ID, s.Kind) }

func (s Spec) GoString() string { return s.String() }

func (s Spec) LogValue() slog.Value {
	return slog.GroupValue(slog.String("id", s.ID), slog.String("kind", s.Kind))
}

var idRe = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)

func ValidID(id string) bool {
	return idRe.MatchString(id) && id != routing.ExitDirect && id != routing.ExitBlock
}

func Check(specs []Spec) error {
	if len(specs) > MaxExits {
		return ErrSpec
	}
	seen := map[string]bool{}
	keys := map[string]bool{}
	for _, s := range specs {
		if !ValidID(s.ID) || seen[s.ID] || !ValidKind(s.Kind) || s.Reconnect < 0 || s.Reconnect > MaxReconnect {
			return ErrSpec
		}
		if k := s.WireGuard.PrivateKey; k != "" {
			if keys[k] {
				return ErrSpec
			}
			keys[k] = true
		}
		if (s.Machine != "") != (s.Kind == KindMachine) {
			return ErrSpec
		}
		seen[s.ID] = true
	}
	return nil
}
