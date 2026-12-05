package exits

import (
	"context"
	"errors"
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
)

const (
	KindWireGuard = "wireguard"
	MaxExits      = 32
	MaxReconnect  = 300 * time.Second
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
	Reconnect time.Duration
}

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

var idRe = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)

func ValidID(id string) bool {
	return idRe.MatchString(id) && id != routing.ExitDirect && id != routing.ExitBlock
}

func Check(specs []Spec) error {
	if len(specs) > MaxExits {
		return ErrSpec
	}
	seen := map[string]bool{}
	for _, s := range specs {
		if !ValidID(s.ID) || seen[s.ID] || s.Kind != KindWireGuard || s.Reconnect < 0 || s.Reconnect > MaxReconnect {
			return ErrSpec
		}
		seen[s.ID] = true
	}
	return nil
}
