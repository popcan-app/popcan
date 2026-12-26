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
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	maxCameraUpload = 8 << 20
	maxFeedFrame    = 2 << 20
	minFeedGap      = 30 * time.Millisecond
	updateWait      = 3 * time.Hour
)

type Prefs struct {
	KeyboardMode         string `json:"keyboardMode" enum:"device,passthrough"`
	Camera               string `json:"camera" enum:"back,front,both"`
	CameraMode           string `json:"cameraMode" enum:"test-card,none,file,live"`
	ForwardNotifications bool   `json:"forwardNotifications" doc:"Whether this device's app notifications reach the Inbox"`
	GrantPermissions     string `json:"grantPermissions" enum:"default,all,off" doc:"Whether Popcan grants this device's apps the permissions they ask for: as the server's apps.grantAll, always or never"`
}

type PrefsPatch struct {
	KeyboardMode         *string `json:"keyboardMode,omitempty" enum:"device,passthrough"`
	Camera               *string `json:"camera,omitempty" enum:"back,front,both"`
	CameraMode           *string `json:"cameraMode,omitempty" enum:"test-card,none,file,live"`
	ForwardNotifications *bool   `json:"forwardNotifications,omitempty"`
	GrantPermissions     *string `json:"grantPermissions,omitempty" enum:"default,all,off" doc:"Owner only: API tokens can't change it"`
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

func (h *Handler) prefs(ctx context.Context) (Prefs, error) {
	p, err := h.m.Prefs(ctx)
	if err != nil {
		return Prefs{}, Err(err)
	}
	return Prefs{
		KeyboardMode: p.KeyboardMode, Camera: p.Camera, CameraMode: p.CameraMode,
		ForwardNotifications: h.fwd == nil || h.fwd.DeviceForwarding(ctx),
		GrantPermissions:     p.Grants,
	}, nil
}

func (h *Handler) feature(ctx context.Context, feature string) bool {
	d, err := h.m.Get(ctx)
	return err == nil && d.Connected && slices.Contains(d.Features, feature)
}

func (h *Handler) registerInspector(s *api.Server) {
	api.Register(s, op("devices-prefs-get", http.MethodGet, "/api/v1/device/prefs", "Read the inspector settings of the phone", scopeRead),
		func(ctx context.Context, _ *Empty) (*struct{ Body Prefs }, error) {
			p, err := h.prefs(ctx)
			if err != nil {
				return nil, err
			}
			return &struct{ Body Prefs }{Body: p}, nil
		})
	api.Register(s, op("devices-prefs-update", http.MethodPatch, "/api/v1/device/prefs", "Change the keyboard, camera, notification and permission settings of the phone", scopeWrite),
		func(ctx context.Context, in *struct {
			Body PrefsPatch
		},
		) (*struct{ Body Prefs }, error) {
			b := in.Body
			if b.GrantPermissions != nil {
				if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" {
					return nil, huma.Error403Forbidden("only the owner can change whether apps get their permissions")
				}
			}
			if b.ForwardNotifications != nil && h.fwd == nil {
				return nil, huma.Error501NotImplemented("notification forwarding is not wired")
			}
			if _, err := h.m.SetPrefs(ctx, fleet.PrefsPatch{KeyboardMode: b.KeyboardMode, Camera: b.Camera, CameraMode: b.CameraMode, Grants: b.GrantPermissions}); err != nil {
				return nil, Err(err)
			}
			if b.GrantPermissions != nil && h.perms != nil {
				h.perms.Kick()
			}
			if b.ForwardNotifications != nil {
				if err := h.fwd.SetDeviceForwarding(ctx, *b.ForwardNotifications); err != nil {
					return nil, api.Fail(err, "internal error")
				}
			}
			if b.KeyboardMode != nil && h.feature(ctx, deviceapi.FeatureSuppress) {
				on := *b.KeyboardMode == "passthrough"
				if err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error { return c.ImeSuppress(ctx, on) }); err != nil {
					return nil, err
				}
			}
			p, err := h.prefs(ctx)
			if err != nil {
				return nil, err
			}
			return &struct{ Body Prefs }{Body: p}, nil
		})

	registerList(s, h, "devices-camera-get", "/api/v1/device/camera", "What each camera shows", func(ctx context.Context, c *deviceapi.Client) ([]deviceapi.Camera, error) {
		return c.Cameras(ctx)
	})
	set := op("devices-camera-set", http.MethodPost, "/api/v1/device/camera", "Show colour bars, a black frame or a picture on a camera", scopeWrite)
	set.MaxBodyBytes = maxCameraUpload*4/3 + 4096
	api.Register(s, set, func(ctx context.Context, in *struct {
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
		return &Empty{}, h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
			if data == nil {
				return c.CameraClear(ctx, b.Camera)
			}
			return c.CameraImage(ctx, b.Camera, data)
		})
	})

	api.Register(s, op("devices-storage", http.MethodGet, "/api/v1/device/storage", "How much data the device holds", scopeRead),
		func(ctx context.Context, _ *Empty) (*struct{ Body Storage }, error) {
			st, err := soon(ctx, h, "storage", h.storage)
			if err != nil {
				return nil, err
			}
			return &struct{ Body Storage }{Body: st}, nil
		})

	api.Register(s, op("devices-image-update", http.MethodPost, "/api/v1/device/image/update", "Download the configured image while the phone goes on, then copy the phone, put it on that image and go back if it does not come up (owner session only)", scopeWrite),
		func(ctx context.Context, _ *Empty) (*struct{ Body fleet.ImageUpdate }, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), updateWait)
			defer cancel()
			if _, err := h.m.Get(uctx); err != nil {
				return nil, Err(err)
			}
			u, err := h.m.UpdateImage(uctx, h.health)
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body fleet.ImageUpdate }{Body: u}, nil
		})
}

func (h *Handler) storage(ctx context.Context) (Storage, error) {
	if h.feature(ctx, deviceapi.FeatureStorage) {
		var st deviceapi.Storage
		err := h.over(ctx, h.m.Do, func(ctx context.Context, c *deviceapi.Client) error {
			var err error
			st, err = c.DeviceStorage(ctx)
			return err
		})
		if err == nil {
			return Storage{Source: "device", DataBytes: st.DataBytes, DataTotal: st.DataTotal}, nil
		}
	}
	n, err := h.m.DataUsage(ctx)
	switch {
	case err == nil:
		return Storage{Source: "provider", DataBytes: n}, nil
	case errors.Is(err, wire.ErrAway):
		return Storage{}, err
	}
	return Storage{Source: "none"}, nil
}

func (h *Handler) cameraFeed(w http.ResponseWriter, r *http.Request) {
	camera := r.URL.Query().Get("camera")
	if !deviceapi.ValidCamera(camera) {
		http.Error(w, "invalid camera", http.StatusBadRequest)
		return
	}
	if !h.streams.try() {
		http.Error(w, "too many streams", http.StatusServiceUnavailable)
		return
	}
	defer h.streams.done()
	conn, err := h.m.Socket(r.Context(), "camera.feed")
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
	defer h.m.Watch()()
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
