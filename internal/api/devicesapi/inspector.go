package devicesapi

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
)

const (
	maxCameraUpload = 8 << 20
	maxFeedFrame    = 2 << 20
	minFeedGap      = 30 * time.Millisecond
	updateWait      = 15 * time.Minute
)

type Prefs struct {
	Mode                 fleet.Mode `json:"mode" enum:"eco,always-on,on-demand"`
	IdleMinutes          int        `json:"idleMinutes"`
	KeyboardMode         string     `json:"keyboardMode" enum:"device,passthrough"`
	Camera               string     `json:"camera" enum:"back,front,both"`
	CameraMode           string     `json:"cameraMode" enum:"test-card,none,file,live"`
	ForwardNotifications bool       `json:"forwardNotifications" doc:"Whether this device's app notifications reach the Inbox"`
	GrantPermissions     string     `json:"grantPermissions" enum:"default,all,off" doc:"Whether Popcan grants this device's apps the permissions they ask for: as the server's apps.grantAll, always or never"`
	WakeForPush          fleet.Wake `json:"wakeForPush" enum:"off,every15,every30,every60" doc:"How often a stopped eco or on-demand device starts for a while so its apps receive what arrived while it slept"`
	WakeMinutes          int        `json:"wakeMinutes" doc:"Minutes a device woken for notifications stays up after it is ready"`
	Wake                 WakeStatus `json:"wake"`
}

type WakeStatus struct {
	Active    bool  `json:"active" doc:"A wake window is open now"`
	NextAt    int64 `json:"nextAt,omitempty" doc:"Unix time the device starts next for notifications"`
	LastAt    int64 `json:"lastAt,omitempty" doc:"Unix time the last wake window ended"`
	LastNotes int   `json:"lastNotes" doc:"Notifications that arrived in the last wake window"`
}

type PrefsPatch struct {
	Mode                 *fleet.Mode `json:"mode,omitempty" enum:"eco,always-on,on-demand"`
	IdleMinutes          *int        `json:"idleMinutes,omitempty" minimum:"0" maximum:"1440"`
	KeyboardMode         *string     `json:"keyboardMode,omitempty" enum:"device,passthrough"`
	Camera               *string     `json:"camera,omitempty" enum:"back,front,both"`
	CameraMode           *string     `json:"cameraMode,omitempty" enum:"test-card,none,file,live"`
	ForwardNotifications *bool       `json:"forwardNotifications,omitempty"`
	GrantPermissions     *string     `json:"grantPermissions,omitempty" enum:"default,all,off" doc:"Owner only: API tokens can't change it"`
	WakeForPush          *fleet.Wake `json:"wakeForPush,omitempty" enum:"off,every15,every30,every60"`
	WakeMinutes          *int        `json:"wakeMinutes,omitempty" minimum:"1" maximum:"30"`
}

type Storage struct {
	Source    string `json:"source" enum:"device,provider,none" doc:"device: the image's own report; provider: the data volume's size on the host; none: nothing can tell"`
	DataBytes int64  `json:"dataBytes"`
	DataTotal int64  `json:"dataTotal,omitempty" doc:"Capacity of the data partition; only the device reports it"`
}

var blackFrame = sync.OnceValue(func() []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, 640, 480)))
	return b.Bytes()
})

func (h *Handler) prefs(ctx context.Context, id string) (Prefs, error) {
	p, err := h.m.Prefs(ctx, id)
	if err != nil {
		return Prefs{}, Err(err)
	}
	w := h.m.WakeStatus(id)
	ws := WakeStatus{Active: w.Active, LastNotes: w.LastNotes}
	if !w.Next.IsZero() {
		ws.NextAt = w.Next.Unix()
	}
	if !w.Last.IsZero() {
		ws.LastAt = w.Last.Unix()
	}
	return Prefs{
		Mode: p.Mode, IdleMinutes: p.IdleMinutes, KeyboardMode: p.KeyboardMode, Camera: p.Camera, CameraMode: p.CameraMode,
		ForwardNotifications: h.fwd == nil || h.fwd.DeviceForwarding(ctx, id), WakeForPush: p.WakeForPush, WakeMinutes: p.WakeMinutes, Wake: ws,
		GrantPermissions: p.Grants,
	}, nil
}

func (h *Handler) feature(ctx context.Context, id, feature string) bool {
	d, err := h.m.Get(ctx, id)
	return err == nil && d.Connected && slices.Contains(d.Features, feature)
}

func (h *Handler) registerInspector(s *api.Server) {
	api.Register(s, op("devices-prefs-get", http.MethodGet, "/api/v1/devices/{id}/prefs", "Read the inspector settings of a device", scopeRead),
		func(ctx context.Context, in *DeviceID) (*struct{ Body Prefs }, error) {
			p, err := h.prefs(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			return &struct{ Body Prefs }{Body: p}, nil
		})
	api.Register(s, op("devices-prefs-update", http.MethodPatch, "/api/v1/devices/{id}/prefs", "Change the mode, idle timeout, wake for notifications, keyboard, camera, notification and permission settings of a device", scopeWrite),
		func(ctx context.Context, in *struct {
			DeviceID
			Body PrefsPatch
		},
		) (*struct{ Body Prefs }, error) {
			b := in.Body
			if b.GrantPermissions != nil {
				if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" && p.Kind != "server" {
					return nil, huma.Error403Forbidden("only the owner can change whether apps get their permissions")
				}
			}
			if b.ForwardNotifications != nil && h.fwd == nil {
				return nil, huma.Error501NotImplemented("notification forwarding is not wired")
			}
			if _, err := h.m.SetPrefs(ctx, in.ID, fleet.PrefsPatch{Mode: b.Mode, IdleMinutes: b.IdleMinutes, KeyboardMode: b.KeyboardMode, Camera: b.Camera, CameraMode: b.CameraMode, WakeForPush: b.WakeForPush, WakeMinutes: b.WakeMinutes, Grants: b.GrantPermissions}); err != nil {
				return nil, Err(err)
			}
			if b.GrantPermissions != nil && h.perms != nil {
				h.perms.Kick(in.ID)
			}
			if b.ForwardNotifications != nil {
				if err := h.fwd.SetDeviceForwarding(ctx, in.ID, *b.ForwardNotifications); err != nil {
					return nil, huma.Error500InternalServerError("internal error")
				}
			}
			if b.KeyboardMode != nil && h.feature(ctx, in.ID, deviceapi.FeatureSuppress) {
				on := *b.KeyboardMode == "passthrough"
				if err := h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error { return c.ImeSuppress(ctx, on) }); err != nil {
					return nil, err
				}
			}
			p, err := h.prefs(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			return &struct{ Body Prefs }{Body: p}, nil
		})

	registerList(s, h, "devices-camera-get", "/api/v1/devices/{id}/camera", "What each camera shows", func(ctx context.Context, c *deviceapi.Client) ([]deviceapi.Camera, error) {
		return c.Cameras(ctx)
	})
	set := op("devices-camera-set", http.MethodPost, "/api/v1/devices/{id}/camera", "Show colour bars, a black frame or a picture on a camera", scopeWrite)
	set.MaxBodyBytes = maxCameraUpload*4/3 + 4096
	api.Register(s, set, func(ctx context.Context, in *struct {
		DeviceID
		Body struct {
			Camera string `json:"camera" enum:"back,front,both"`
			Source string `json:"source" enum:"bars,black,image"`
			Data   []byte `json:"data,omitempty" doc:"JPEG, PNG or WebP, at most 8 MiB; only for source image"`
		}
	},
	) (*Empty, error) {
		b := in.Body
		var data []byte
		switch b.Source {
		case "image":
			if len(b.Data) == 0 || len(b.Data) > maxCameraUpload || deviceapi.ImageKind(b.Data) == "" {
				return nil, huma.Error422UnprocessableEntity("the picture must be a JPEG, PNG or WebP of at most 8 MiB")
			}
			data = b.Data
		case "black":
			if len(b.Data) > 0 {
				return nil, huma.Error422UnprocessableEntity("only source image takes data")
			}
			data = blackFrame()
		default:
			if len(b.Data) > 0 {
				return nil, huma.Error422UnprocessableEntity("only source image takes data")
			}
		}
		return &Empty{}, h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
			if data == nil {
				return c.CameraClear(ctx, b.Camera)
			}
			return c.CameraImage(ctx, b.Camera, data)
		})
	})

	api.Register(s, op("devices-storage", http.MethodGet, "/api/v1/devices/{id}/storage", "How much data the device holds", scopeRead),
		func(ctx context.Context, in *DeviceID) (*struct{ Body Storage }, error) {
			if h.feature(ctx, in.ID, deviceapi.FeatureStorage) {
				var st deviceapi.Storage
				err := h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
					var err error
					st, err = c.DeviceStorage(ctx)
					return err
				})
				if err == nil {
					return &struct{ Body Storage }{Body: Storage{Source: "device", DataBytes: st.DataBytes, DataTotal: st.DataTotal}}, nil
				}
			}
			n, err := h.m.DataUsage(ctx, in.ID)
			switch {
			case err == nil:
				return &struct{ Body Storage }{Body: Storage{Source: "provider", DataBytes: n}}, nil
			case errors.Is(err, devices.ErrNotFound):
				return nil, Err(err)
			}
			return &struct{ Body Storage }{Body: Storage{Source: "none"}}, nil
		})

	api.Register(s, op("devices-image-update", http.MethodPost, "/api/v1/devices/{id}/image/update", "Snapshot the device, pull the configured image, recreate it on the same data and roll back if it does not come up", scopeWrite),
		func(ctx context.Context, in *DeviceID) (*struct{ Body fleet.ImageUpdate }, error) {
			uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), updateWait)
			defer cancel()
			if _, err := h.m.Get(uctx, in.ID); err != nil {
				return nil, Err(err)
			}
			if err := h.beforeUpdate(uctx, in.ID, "image"); err != nil {
				return nil, err
			}
			u, err := h.m.UpdateImage(uctx, in.ID, h.health)
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body fleet.ImageUpdate }{Body: u}, nil
		})
}

func (h *Handler) cameraFeed(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	camera := r.URL.Query().Get("camera")
	if !devices.ValidID(id) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if !deviceapi.ValidCamera(camera) {
		http.Error(w, "invalid camera", http.StatusBadRequest)
		return
	}
	if !h.streams.try() {
		http.Error(w, "too many streams", http.StatusServiceUnavailable)
		return
	}
	defer h.streams.done()
	conn, err := h.m.Socket(r.Context(), id, "camera.feed")
	if err != nil {
		writeErr(w, err)
		return
	}
	defer conn.Close()
	feed, err := deviceapi.OpenCameraFeed(r.Context(), conn, camera)
	if err != nil {
		writeErr(w, err)
		return
	}
	defer h.m.Watch(id)()
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(maxFeedFrame)
	ctx := r.Context()
	var last time.Time
	for {
		typ, b, err := ws.Read(ctx)
		if err != nil {
			return
		}
		if typ != websocket.MessageBinary || deviceapi.ImageKind(b) != "jpeg" {
			_ = writeJSON(ctx, ws, streamNotice{Type: "error", Code: "bad_input"})
			continue
		}
		now := time.Now()
		if now.Sub(last) < minFeedGap {
			continue
		}
		last = now
		if err := feed.Send(b); err != nil {
			_ = writeJSON(ctx, ws, streamNotice{Type: "error", Code: "disconnected"})
			_ = ws.Close(websocket.StatusNormalClosure, "disconnected")
			return
		}
	}
}
