package netplan

import (
	"context"
	"errors"
	"io"

	"github.com/popcan-app/popcan/internal/traffic"
)

var ErrStale = errors.New("netplan: generation is older than the applied one")

type State struct {
	Generation uint64         `json:"generation"`
	Listeners  Listeners      `json:"listeners"`
	Blocklists []BlocklistRef `json:"blocklists"`
}

const (
	PartTCP      = "tcp"
	PartDNS      = "dns"
	PartRouteDNS = "dns-route"
	PartMitm     = "mitm"
)

var ListenerParts = []string{PartTCP, PartRouteDNS, PartDNS, PartMitm}

type Applied struct {
	Generation uint64 `json:"generation"`
}

type Client interface {
	PutNet(ctx context.Context, s Sidecar) (Applied, error)
	PutBlocklist(ctx context.Context, ref BlocklistRef, body io.Reader) error
	NetState(ctx context.Context) (State, error)
	NetEvents(ctx context.Context, fn func(traffic.Event)) error
}
