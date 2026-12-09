package mesh

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/appdataapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
)

type ServerAppsData struct {
	ID      string                  `json:"id"`
	Name    string                  `json:"name"`
	State   string                  `json:"state" enum:"off,connecting,online,offline"`
	Devices []appdataapi.DeviceData `json:"devices"`
}

type CreateDevice struct {
	Server    string            `json:"server" maxLength:"64" doc:"The server that runs the device"`
	Name      string            `json:"name" minLength:"1" maxLength:"64"`
	Kind      devices.Kind      `json:"kind" enum:"phone,tablet"`
	Resources devices.Resources `json:"resources,omitzero"`
	Start     bool              `json:"start,omitempty"`
}

func (h *Hub) register(s *api.Server) {
	api.Register(s, api.Scoped(huma.Operation{
		OperationID: "servers-devices", Method: http.MethodGet, Path: "/api/v1/servers/devices",
		Summary:     "Devices of the servers that joined this one",
		Description: "A device id of another server, `<device>.<server>`, works in the `/api/v1/devices/{id}` and `/api/v1/apps-data/{id}` operations the other server allows its main server (see `internal/mesh/wire.go`).",
		Tags:        []string{"Servers"},
	}, scopeRead),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []ServerDevices }, error) {
			list, err := h.Devices(ctx)
			if err != nil {
				return nil, api.Err(err)
			}
			return &struct{ Body []ServerDevices }{Body: list}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{
		OperationID: "servers-devices-create", Method: http.MethodPost, Path: "/api/v1/servers/devices",
		Summary: "Create a device on a server that joined this one", Tags: []string{"Servers"},
	}, scopeWrite),
		func(ctx context.Context, in *struct{ Body CreateDevice }) (*struct{ Body fleet.Device }, error) {
			d, err := h.Create(ctx, in.Body)
			if err != nil {
				return nil, err
			}
			return &struct{ Body fleet.Device }{Body: d}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{
		OperationID: "servers-apps-data", Method: http.MethodGet, Path: "/api/v1/servers/apps-data",
		Summary: "Apps data of the devices of the servers that joined this one", Tags: []string{"Servers"},
	}, scopeRead),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []ServerAppsData }, error) {
			list, err := h.AppsData(ctx)
			if err != nil {
				return nil, api.Err(err)
			}
			return &struct{ Body []ServerAppsData }{Body: list}, nil
		})
}

func (h *Hub) peer(ctx context.Context, server string) (Peer, error) {
	list, err := h.members(ctx)
	if err != nil {
		return Peer{}, huma.Error500InternalServerError("internal error")
	}
	for _, p := range list {
		if p.ID == server {
			if !h.reachable(ctx, p.Key) {
				return Peer{}, huma.Error409Conflict("the relay is off")
			}
			return p, nil
		}
	}
	return Peer{}, huma.Error404NotFound("no such server")
}

func (h *Hub) Create(ctx context.Context, in CreateDevice) (fleet.Device, error) {
	p, err := h.peer(ctx, in.Server)
	if err != nil {
		return fleet.Device{}, err
	}
	body, err := json.Marshal(struct {
		Name      string            `json:"name"`
		Kind      devices.Kind      `json:"kind"`
		Resources devices.Resources `json:"resources,omitzero"`
		Start     bool              `json:"start,omitempty"`
	}{in.Name, in.Kind, in.Resources, in.Start})
	if err != nil {
		return fleet.Device{}, huma.Error500InternalServerError("internal error")
	}
	ctx, cancel := context.WithTimeout(ctx, slowLimit)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+p.Key.String()+devicesPath, bytes.NewReader(body))
	if err != nil {
		return fleet.Device{}, huma.Error500InternalServerError("internal error")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := h.tr.RoundTrip(req)
	if err != nil {
		return fleet.Device{}, huma.Error503ServiceUnavailable("the other server is not reachable")
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxList+1))
	if err != nil {
		return fleet.Device{}, huma.Error502BadGateway("the other server sent an unexpected answer")
	}
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusConflict, http.StatusUnprocessableEntity, http.StatusServiceUnavailable:
		return fleet.Device{}, huma.NewError(res.StatusCode, "the other server refused: "+http.StatusText(res.StatusCode))
	default:
		return fleet.Device{}, huma.Error502BadGateway("the other server sent an unexpected answer")
	}
	d, err := DecodeDevice(b, p.ID)
	if err != nil {
		return fleet.Device{}, huma.Error502BadGateway("the other server sent an unexpected answer")
	}
	h.mu.Lock()
	if v := h.known[p.Key]; v != nil {
		v.at = time.Time{}
	}
	h.mu.Unlock()
	return d, nil
}

func (h *Hub) AppsData(ctx context.Context) ([]ServerAppsData, error) {
	list, err := h.members(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ServerAppsData, len(list))
	done := make(chan struct{}, len(list))
	for i, p := range list {
		out[i] = ServerAppsData{ID: p.ID, Name: p.Name, State: StateOff, Devices: []appdataapi.DeviceData{}}
		if !h.reachable(ctx, p.Key) {
			done <- struct{}{}
			continue
		}
		go func() {
			defer func() { done <- struct{}{} }()
			b, err := h.get(ctx, p, appsDataPath)
			if err != nil {
				out[i].State = StateOffline
				return
			}
			d, err := DecodeAppsData(b, p.ID)
			if err != nil {
				out[i].State = StateOffline
				return
			}
			out[i].State, out[i].Devices = StateOnline, d
		}()
	}
	for range list {
		<-done
	}
	return out, nil
}
