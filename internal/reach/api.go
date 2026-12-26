package reach

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"reflect"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

type Check struct {
	Ticket string `json:"ticket"`
	URL    string `json:"url" doc:"The WebSocket the browser opens; it sends one message there and waits for the answer"`
}

type AddressSide struct {
	Address string       `json:"address,omitempty"`
	Check   *CheckBefore `json:"check,omitempty" doc:"The last check of this address; absent when it was not checked since it was set"`
}

type AddressNow struct {
	Listens string      `json:"listens" enum:"server,network,unknown" doc:"Who can open Popcan at the server's own address: only the server itself, or its network"`
	Own     string      `json:"own,omitempty" doc:"The server's own address, when it is known"`
	Port    int         `json:"port,omitempty" doc:"The port of the server's own address"`
	Before  string      `json:"before,omitempty" doc:"The panel's earlier address, which goes on working until the owner has opened the new one signed in"`
	Panel   AddressSide `json:"panel"`
	Pages   AddressSide `json:"pages"`
}

// ownURL is the server's own address: where it listens, or else the address in the local network this request came to.
func ownURL(p Place, r api.Request) string {
	switch {
	case p.Port == 0:
		return ""
	case p.Listens == ListensServer:
		return "http://" + net.JoinHostPort("localhost", strconv.Itoa(p.Port))
	case p.Listens != ListensNetwork:
		return ""
	case p.Host != "":
		return "http://" + net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
	}
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		host, port = r.Host, "80"
	}
	ip, err := netip.ParseAddr(host)
	if local := err == nil && !ip.IsLoopback() || err != nil && api.LocalName(host) && host != "localhost"; r.Secure || !local || port != strconv.Itoa(p.Port) {
		return ""
	}
	return "http://" + net.JoinHostPort(host, port)
}

func Register(s *api.Server, h *Service) {
	s.PrefixSchemas(reflect.TypeFor[Check]().PkgPath(), "Address")
	tags := []string{"Settings"}
	api.Register(s, huma.Operation{OperationID: "address-get", Method: http.MethodGet, Path: "/api/v1/address", Summary: "The server's own address, the panel's and the pages' and what their last checks found (owner only)", Tags: tags},
		func(ctx context.Context, _ *struct{}) (*struct{ Body AddressNow }, error) {
			p := Place{Listens: ListensUnknown}
			if h.place != nil {
				p = h.place(ctx)
			}
			side := func(kind string) AddressSide {
				return AddressSide{Address: h.address(ctx, kind), Check: h.Last(ctx, kind)}
			}
			before := ""
			if h.before != nil {
				before = h.before()
			}
			return &struct{ Body AddressNow }{Body: AddressNow{Before: before, Listens: p.Listens, Own: ownURL(p, api.RequestFrom(ctx)), Port: p.Port, Panel: side(Panel), Pages: side(Pages)}}, nil
		})
	api.Register(s, huma.Operation{OperationID: "address-check", Method: http.MethodPost, Path: "/api/v1/address/checks", Summary: "Start a check of the panel's, the pages' or an app's address from the owner's browser (owner only)", Tags: tags},
		func(ctx context.Context, in *struct {
			Body struct {
				Kind string `json:"kind" enum:"panel,pages,app"`
				App  string `json:"app,omitempty" maxLength:"40" doc:"The app on the server, for the kind app"`
			}
		},
		) (*struct{ Body Check }, error) {
			kind := in.Body.Kind
			if kind == "app" {
				kind = OneApp + in.Body.App
			}
			id, at, err := h.Start(ctx, kind)
			if err != nil {
				return nil, huma.Error409Conflict(err.Error())
			}
			return &struct{ Body Check }{Body: Check{Ticket: id, URL: at}}, nil
		})
	api.Register(s, huma.Operation{OperationID: "address-check-result", Method: http.MethodGet, Path: "/api/v1/address/checks/{ticket}", Summary: "What of a check arrived at this server (owner only)", Tags: tags},
		func(ctx context.Context, in *struct {
			Ticket string `path:"ticket" maxLength:"64"`
		},
		) (*struct{ Body Result }, error) {
			r, err := h.Result(ctx, in.Ticket)
			if errors.Is(err, ErrUnknown) {
				return nil, huma.Error404NotFound(err.Error())
			}
			return &struct{ Body Result }{Body: r}, api.Err(err)
		})
}
