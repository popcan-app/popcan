package netapi

import (
	"context"
	"net/http"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/network"
)

type AppExit struct {
	Exit      string `json:"exit" doc:"default, direct, block or an exit id"`
	Effective string `json:"effective"`
	Steered   bool   `json:"steered" doc:"The app's traffic can go through a VPN, so it has no UDP other than DNS"`
}

type appPath struct {
	Device  string `path:"device" maxLength:"64"`
	Package string `path:"package" maxLength:"255"`
}

func appExit(ctx context.Context, n *network.Service, a *netapply.Applier, device, pkg string) (AppExit, error) {
	if !deviceapi.ValidPackage(pkg) {
		return AppExit{}, network.ErrPackage
	}
	e, err := n.AppExit(ctx, device, pkg)
	if err != nil {
		return AppExit{}, err
	}
	eff, steered, err := a.Steered(ctx, device, pkg)
	if err != nil {
		return AppExit{}, err
	}
	return AppExit{Exit: e, Effective: eff, Steered: steered}, nil
}

func registerAppExit(s *api.Server, n *network.Service, a *netapply.Applier) {
	api.Register(s, operation("net-app-exit-get", http.MethodGet, "/devices/{device}/apps/{package}/exit", "Where an app's traffic goes", "network.read"),
		func(ctx context.Context, in *appPath) (*struct{ Body AppExit }, error) {
			v, err := appExit(ctx, n, a, in.Device, in.Package)
			if err != nil {
				return nil, applyErr(err)
			}
			return &struct{ Body AppExit }{Body: v}, nil
		})
	api.Register(s, operation("net-app-exit-put", http.MethodPut, "/devices/{device}/apps/{package}/exit", "Choose where an app's traffic goes", "network.write"),
		func(ctx context.Context, in *struct {
			Device  string `path:"device" maxLength:"64"`
			Package string `path:"package" maxLength:"255"`
			Body    struct {
				Exit string `json:"exit" minLength:"1" maxLength:"64"`
			}
		},
		) (*struct{ Body AppExit }, error) {
			if err := n.SetAppExit(ctx, in.Device, in.Package, in.Body.Exit); err != nil {
				return nil, invalid(err)
			}
			v, err := appExit(ctx, n, a, in.Device, in.Package)
			if err != nil {
				return nil, applyErr(err)
			}
			return &struct{ Body AppExit }{Body: v}, nil
		})
}
