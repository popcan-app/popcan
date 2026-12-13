package trafficapi

import (
	"context"
	"errors"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/traffic/sketch"
)

type devicePath struct {
	ID string `path:"id" maxLength:"64"`
}

type CA struct {
	PEM         string `json:"pem"`
	Fingerprint string `json:"fingerprint"`
}

type FlowDetail struct {
	traffic.Flow
	ReqText  string `json:"reqText,omitempty"`
	RespText string `json:"respText,omitempty"`
	Binary   bool   `json:"binary"`
}

func text(p sketch.Part) (string, bool) {
	b := p.Body
	if len(b) == 0 {
		return "", p.Err != nil
	}
	if p.Err != nil || !utf8.Valid(b) {
		return "", true
	}
	return string(b), false
}

func caOut(ca *traffic.CA) CA { return CA{PEM: string(ca.CertPEM()), Fingerprint: ca.Fingerprint()} }

type DeviceCapture struct {
	State string `json:"state" enum:"on,default-off,restart,unsupported" doc:"on: apps without a choice of their own are decrypted; default-off: capture is off (setting network.mitm); restart: the device decrypts them after its next restart, when it trusts its current CA as a system CA (it was created before, or the CA was rotated); unsupported: the device's image cannot trust a system CA, update it"`
}

func Register(s *api.Server, n *network.Service) {
	tags := []string{"Traffic"}
	op := func(id, method, path, summary, scope string) huma.Operation {
		return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: "/api/v1/devices/{id}/traffic" + path, Summary: summary, Tags: tags}, scope)
	}
	api.Register(s, op("traffic-policies", http.MethodGet, "/policies", "Decrypt policies of a device", "traffic.read"),
		func(_ context.Context, in *devicePath) (*struct{ Body []traffic.AppPolicy }, error) {
			out := n.Pol.List(in.ID)
			if out == nil {
				out = []traffic.AppPolicy{}
			}
			return &struct{ Body []traffic.AppPolicy }{Body: out}, nil
		})
	api.Register(s, op("traffic-capture-device", http.MethodGet, "/capture", "Whether the device decrypts apps without a choice of their own, or needs a restart first", "traffic.read"),
		func(ctx context.Context, in *devicePath) (*struct{ Body DeviceCapture }, error) {
			return &struct{ Body DeviceCapture }{Body: DeviceCapture{State: n.DeviceCapture(ctx, in.ID)}}, nil
		})
	api.Register(s, op("traffic-capture", http.MethodGet, "/capture/{package}", "Whether an app's traffic is captured and decrypted, and why", "traffic.read"),
		func(ctx context.Context, in *struct {
			ID      string `path:"id" maxLength:"64"`
			Package string `path:"package" maxLength:"255"`
		},
		) (*struct{ Body network.Capture }, error) {
			return &struct{ Body network.Capture }{Body: n.Capture(ctx, in.ID, in.Package)}, nil
		})
	api.Register(s, op("traffic-policy-put", http.MethodPut, "/policies/{package}", "Set when an app's TLS is decrypted", "traffic.write"),
		func(ctx context.Context, in *struct {
			ID      string `path:"id" maxLength:"64"`
			Package string `path:"package" maxLength:"255"`
			Body    struct {
				Mode    string `json:"mode" enum:"default,never,task,always" doc:"default drops the app's own choice so the device default (capture on, setting network.mitm) applies"`
				Consent bool   `json:"consent,omitempty" doc:"The owner agrees to decrypting this app; needed for task and always"`
			}
		},
		) (*struct{}, error) {
			err := n.SetPolicy(ctx, traffic.AppPolicy{Device: in.ID, Package: in.Package, Mode: traffic.Mode(in.Body.Mode), Consent: in.Body.Consent})
			if errors.Is(err, network.ErrPackage) || errors.Is(err, traffic.ErrMode) {
				return nil, huma.Error422UnprocessableEntity(err.Error())
			}
			return &struct{}{}, api.Err(err)
		})
	api.Register(s, op("traffic-windows", http.MethodGet, "/windows", "Open decrypt windows", "traffic.read"),
		func(_ context.Context, in *devicePath) (*struct{ Body []traffic.Window }, error) {
			out := n.Pol.Windows(in.ID)
			if out == nil {
				out = []traffic.Window{}
			}
			return &struct{ Body []traffic.Window }{Body: out}, nil
		})
	api.Register(s, op("traffic-window-open", http.MethodPost, "/windows", "Decrypt an app's TLS for a while", "traffic.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"64"`
			Body struct {
				Package string `json:"package" maxLength:"255"`
				Lease   string `json:"lease,omitempty" maxLength:"80" doc:"A work id that holds the app; the window closes when the work lets the app go"`
				Minutes int    `json:"minutes" minimum:"1" maximum:"30"`
			}
		},
		) (*struct{ Body traffic.Window }, error) {
			w, err := n.OpenWindow(ctx, in.ID, in.Body.Package, in.Body.Lease, time.Duration(in.Body.Minutes)*time.Minute)
			switch {
			case errors.Is(err, traffic.ErrMode):
				return nil, huma.Error409Conflict("the app's policy does not allow decrypting")
			case errors.Is(err, traffic.ErrConsent):
				return nil, huma.Error409Conflict("the owner has not consented for this app")
			case errors.Is(err, network.ErrRestart), errors.Is(err, network.ErrLease):
				return nil, huma.Error409Conflict(err.Error())
			case err != nil:
				return nil, api.Err(err)
			}
			return &struct{ Body traffic.Window }{Body: w}, nil
		})
	api.Register(s, op("traffic-window-close", http.MethodDelete, "/windows/{window}", "Close a decrypt window", "traffic.write"),
		func(_ context.Context, in *struct {
			ID     string `path:"id" maxLength:"64"`
			Window string `path:"window" maxLength:"32"`
		},
		) (*struct{}, error) {
			if err := n.CloseWindow(in.ID, in.Window); err != nil {
				return nil, huma.Error404NotFound("no such window")
			}
			return &struct{}{}, nil
		})
	api.Register(s, op("traffic-flows", http.MethodGet, "/flows", "Recent connections of a device", "traffic.read"),
		func(_ context.Context, in *struct {
			ID      string `path:"id" maxLength:"64"`
			Package string `query:"package" maxLength:"255"`
			Host    string `query:"host" maxLength:"253"`
			Exit    string `query:"exit" maxLength:"64" doc:"Only connections that took this exit: an exit id, direct (also flows with no exit) or block"`
			Rule    string `query:"rule" maxLength:"32" doc:"Only connections a routing rule with this id decided"`
			After   uint64 `query:"after"`
			Limit   int    `query:"limit" minimum:"0" maximum:"500"`
		},
		) (*struct{ Body []traffic.Flow }, error) {
			return &struct{ Body []traffic.Flow }{Body: n.Ring.List(traffic.FlowFilter{Device: in.ID, Package: in.Package, Host: in.Host, Exit: in.Exit, Rule: in.Rule, After: in.After, Limit: in.Limit})}, nil
		})
	api.Register(s, op("traffic-flow", http.MethodGet, "/flows/{flow}", "One connection with its captured bodies", "traffic.read"),
		func(_ context.Context, in *struct {
			ID   string `path:"id" maxLength:"64"`
			Flow uint64 `path:"flow"`
		},
		) (*struct{ Body FlowDetail }, error) {
			f, ok := n.Ring.Get(in.Flow)
			if !ok || f.Device != in.ID {
				return nil, huma.Error404NotFound("no such flow")
			}
			d := FlowDetail{Flow: f}
			var b1, b2 bool
			d.ReqText, b1 = text(sketch.Decoded(f, false))
			d.RespText, b2 = text(sketch.Decoded(f, true))
			d.Binary = b1 || b2
			return &struct{ Body FlowDetail }{Body: d}, nil
		})
	api.Register(s, op("traffic-flows-clear", http.MethodDelete, "/flows", "Forget a device's captured connections", "traffic.write"),
		func(_ context.Context, in *devicePath) (*struct{}, error) {
			n.ClearFlows(in.ID)
			return &struct{}{}, nil
		})
	api.Register(s, op("traffic-pins", http.MethodGet, "/pins", "Hosts passed through because the app pins certificates", "traffic.read"),
		func(_ context.Context, in *devicePath) (*struct{ Body []traffic.Pin }, error) {
			out := n.Pins.List(in.ID)
			if out == nil {
				out = []traffic.Pin{}
			}
			return &struct{ Body []traffic.Pin }{Body: out}, nil
		})
	api.Register(s, op("traffic-pin-forget", http.MethodDelete, "/pins", "Try decrypting a pinned host again", "traffic.write"),
		func(_ context.Context, in *struct {
			ID      string `path:"id" maxLength:"64"`
			Package string `query:"package" maxLength:"255" required:"true"`
			Host    string `query:"host" maxLength:"253" required:"true"`
		},
		) (*struct{}, error) {
			n.Pins.Forget(in.ID, in.Package, in.Host)
			return &struct{}{}, nil
		})
	api.Register(s, op("traffic-ca", http.MethodGet, "/ca", "The device's interception CA certificate", "traffic.read"),
		func(ctx context.Context, in *devicePath) (*struct{ Body CA }, error) {
			ca, err := n.CA(ctx, in.ID)
			if err != nil {
				return nil, api.Err(err)
			}
			return &struct{ Body CA }{Body: caOut(ca)}, nil
		})
	api.Register(s, op("traffic-ca-rotate", http.MethodPost, "/ca", "Replace the device's interception CA", "traffic.write"),
		func(ctx context.Context, in *devicePath) (*struct{ Body CA }, error) {
			ca, err := n.RotateCA(ctx, in.ID)
			if err != nil {
				return nil, api.Err(err)
			}
			return &struct{ Body CA }{Body: caOut(ca)}, nil
		})
}
