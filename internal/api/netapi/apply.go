package netapi

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/exitspeed"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/network"
)

type TestResult struct {
	Exit   string `json:"exit"`
	Wanted string `json:"wanted"`
	Rule   string `json:"rule,omitempty"`
	Index  int    `json:"index"`
	Source string `json:"source" enum:"rule,app,default,uid,phone" doc:"phone: the phone's own app, which always goes directly"`
	Reason string `json:"reason,omitempty"`
}

type ApplyStatus struct {
	Generation uint64    `json:"generation" doc:"The plan the phone should follow. It is ahead of applied from the moment a change is saved until the phone follows it"`
	Applied    uint64    `json:"applied" doc:"The plan the phone followed last"`
	Error      string    `json:"error"`
	Held       []string  `json:"held" doc:"Apps whose choice the phone refused. One that has an exit or is blocked goes through Popcan's rules all the same, without UDP"`
	Features   []string  `json:"features"`
	Warnings   []string  `json:"warnings" doc:"no-dns-steering, routed-lookups-direct, udp-blocked-for-routed, blocklist-unavailable, exit-no-dns"`
	AppliedAt  time.Time `json:"appliedAt"`
	Waits      string    `json:"waits,omitempty" doc:"The id of the phone's machine while it is away: what was saved takes effect when it is back"`

	Downloads *netplan.Downloads `json:"downloads,omitempty" doc:"Why downloads of apps do not go on. Android's download manager fetches for every app, so it follows the strictest of their rules. Missing while downloads go on"`
}

type ExitView struct {
	network.Exit
	State       string              `json:"state" enum:"off,connecting,up,down"`
	HandshakeAt *time.Time          `json:"handshakeAt,omitempty"`
	RX          uint64              `json:"rx"`
	TX          uint64              `json:"tx"`
	LatencyMs   int64               `json:"latencyMs"`
	Error       string              `json:"error,omitempty"`
	Routes      []network.ExitRoute `json:"routes"`
}

func applyErr(err error) error {
	switch {
	case errors.Is(err, netapply.ErrNoPool), errors.Is(err, exits.ErrDown):
		return huma.Error503ServiceUnavailable("exit-unavailable")
	case errors.Is(err, exits.ErrNoProbe):
		return huma.Error409Conflict("no-probe-target")
	case errors.Is(err, exits.ErrUnknown):
		return huma.Error404NotFound("no such connection")
	case errors.Is(err, netplan.ErrConfig):
		return huma.Error422UnprocessableEntity("the network plan cannot be compiled")
	}
	return invalid(err)
}

func speedErr(err error) error {
	switch {
	case errors.Is(err, netapply.ErrBusy):
		return huma.Error409Conflict("speed-busy")
	case errors.Is(err, exitspeed.ErrTarget):
		return huma.Error422UnprocessableEntity("speed-target")
	case errors.Is(err, exitspeed.ErrResolve):
		return huma.Error502BadGateway("speed-resolve")
	case errors.Is(err, exitspeed.ErrFailed):
		return huma.Error502BadGateway("speed-failed")
	case errors.Is(err, context.Canceled):
		return huma.NewError(499, "canceled")
	}
	return applyErr(err)
}

func RegisterApply(s *api.Server, n *network.Service, a *netapply.Applier) {
	op := operation
	api.Register(s, op("net-rules-test", http.MethodPost, "/rules/test", "Which exit a connection would take", "network.read"),
		func(ctx context.Context, in *struct {
			Body struct {
				App  string     `json:"app" maxLength:"255"`
				Host string     `json:"host" maxLength:"253"`
				Time *time.Time `json:"time,omitempty"`
			}
		},
		) (*struct{ Body TestResult }, error) {
			c := netplan.Conn{UID: -1, Host: in.Body.Host}
			if in.Body.App != "" {
				c.Packages = []string{in.Body.App}
			}
			if addr, err := netip.ParseAddr(in.Body.Host); err == nil {
				c.Addr, c.Host = addr, ""
			}
			if in.Body.Time != nil {
				c.Time = *in.Body.Time
			}
			d, err := a.Test(ctx, c)
			if err != nil {
				return nil, applyErr(err)
			}
			return &struct{ Body TestResult }{Body: TestResult{Exit: d.Exit, Wanted: d.Wanted, Rule: d.Rule, Index: d.Index, Source: d.Source, Reason: d.Reason}}, nil
		})
	api.Register(s, op("net-exits", http.MethodGet, "/exits", "VPN connections with their health", "network.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []ExitView }, error) {
			list, err := n.Exits(ctx)
			if err != nil {
				return nil, api.Err(err)
			}
			routes, err := n.ExitRoutes(ctx)
			if err != nil {
				return nil, api.Err(err)
			}
			health := map[string]exits.Health{}
			for _, h := range a.Health() {
				health[h.ID] = h
			}
			out := make([]ExitView, 0, len(list))
			for _, e := range list {
				v := ExitView{Exit: e, State: string(exits.Off), Routes: routes[e.ID]}
				if v.Routes == nil {
					v.Routes = []network.ExitRoute{}
				}
				if e.Here {
					v.State = string(exits.Up)
				}
				if h, ok := health[e.ID]; ok {
					v.State, v.RX, v.TX, v.LatencyMs, v.Error = string(h.State), h.RX, h.TX, h.Latency.Milliseconds(), h.Error
					if !h.LastHandshake.IsZero() {
						t := h.LastHandshake.UTC()
						v.HandshakeAt = &t
					}
				}
				v.Status = v.State
				out = append(out, v)
			}
			return &struct{ Body []ExitView }{Body: out}, nil
		})
	api.Register(s, op("net-exit-probe", http.MethodPost, "/exits/{id}/probe", "Measure a VPN connection's latency", "network.write"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"64"`
		},
		) (*struct {
			Body struct {
				LatencyMs int64 `json:"latencyMs"`
			}
		}, error,
		) {
			if !exits.ValidID(in.ID) {
				return nil, huma.Error404NotFound("no such connection")
			}
			d, err := a.Probe(ctx, in.ID)
			if err != nil {
				return nil, applyErr(err)
			}
			out := &struct {
				Body struct {
					LatencyMs int64 `json:"latencyMs"`
				}
			}{}
			out.Body.LatencyMs = d.Milliseconds()
			return out, nil
		})
	api.Register(s, op("net-exit-speed", http.MethodPost, "/exits/{id}/speed", "Measure a VPN connection's throughput", "network.write"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"64"`
		},
		) (*struct{ Body exitspeed.Throughput }, error) {
			if !exits.ValidID(in.ID) {
				return nil, huma.Error404NotFound("no such connection")
			}
			r, err := a.Throughput(ctx, in.ID)
			if err != nil {
				return nil, speedErr(err)
			}
			return &struct{ Body exitspeed.Throughput }{Body: r}, nil
		})
	api.Register(s, op("net-lan", http.MethodGet, "/lan", "The server's networks apps may not reach", "network.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body netapply.LAN }, error) {
			v, err := a.LAN(ctx)
			if err != nil {
				return nil, applyErr(err)
			}
			return &struct{ Body netapply.LAN }{Body: v}, nil
		})
	api.Register(s, op("net-apply-status", http.MethodGet, "/status", "Whether the phone runs the current network plan", "network.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body ApplyStatus }, error) {
			st, err := a.Status(ctx)
			if err != nil {
				return nil, applyErr(err)
			}
			return &struct{ Body ApplyStatus }{Body: ApplyStatus(st)}, nil
		})
	registerAppExit(s, n, a)
}
