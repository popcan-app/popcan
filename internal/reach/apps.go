package reach

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

// Apps is the port for the pages of server apps, and the start of the kind of a check of one of them.
const (
	Apps   = "apps"
	OneApp = "app:"
)

// How server apps get their names.
const (
	WayCloudflare = "cloudflare"
	WayOwn        = "own"
	WayHere       = "here"
	WayNone       = "none"
)

// What keeps apps from being opened, beside the codes of the tunnel.
const (
	NoPort   = "port"
	NoPanel  = "panel"
	NoTunnel = "tunnel"
)

// The states of an app's name.
const (
	NameReady  = "ready"
	NameMaking = "making"
	NameTaken  = "taken"
	NameNone   = "none"
)

type OneAppAddress struct {
	App     string       `json:"app"`
	Title   string       `json:"title"`
	State   string       `json:"state" enum:"ready,making,taken,none" doc:"making: its record at Cloudflare is not there yet. taken: the owner uses the name for something else. none: apps have no names"`
	Address string       `json:"address,omitempty" doc:"Where its page opens"`
	Taken   string       `json:"taken,omitempty" doc:"The host name it would have, if the owner did not use it for something else"`
	Check   *CheckBefore `json:"check,omitempty" doc:"The last check of this address; absent when it was not checked since"`
}

type AppsNow struct {
	Way      string          `json:"way" enum:"cloudflare,own,here,none" doc:"here: apps open on the computer Popcan runs on alone. none: apps with a page cannot be opened"`
	Below    string          `json:"below,omitempty" doc:"The host name every app has its own name below"`
	Zone     string          `json:"zone,omitempty" doc:"The domain of the tunnel at Cloudflare, when one is there that can carry apps"`
	Leaving  bool            `json:"leaving,omitempty" doc:"Names at Cloudflare are still being taken back"`
	Port     int             `json:"port,omitempty" doc:"The port of the machine for the pages of apps; absent while it is closed or not known"`
	Problems []string        `json:"problems" enum:"port,panel,tunnel,token,rights,busy,unreachable,cloudflare,failed" doc:"port: the machine keeps the port for apps closed. panel: the panel has no address, so nobody can sign in. tunnel: the tunnel is not connected. The others are what Cloudflare said about names"`
	Apps     []OneAppAddress `json:"apps"`
}

// RegisterApps adds what says how to reach the apps on the server.
func RegisterApps(s *api.Server, on func(context.Context) bool, now func(context.Context) (AppsNow, error)) {
	op := huma.Operation{OperationID: "address-apps", Method: http.MethodGet, Path: "/api/v1/address/apps", Summary: "How the apps on the server are reached and what is missing (owner only)", Tags: []string{"Settings"}}
	api.Register(s, api.Switched(op, on), func(ctx context.Context, _ *struct{}) (*struct{ Body AppsNow }, error) {
		n, err := now(ctx)
		return &struct{ Body AppsNow }{n}, api.Err(err)
	})
}

// portOf is the port an address of this kind belongs to.
func portOf(kind string) string {
	if len(kind) > len(OneApp) && kind[:len(OneApp)] == OneApp {
		return Apps
	}
	return kind
}
