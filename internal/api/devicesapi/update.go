package devicesapi

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

type Updates interface {
	Find(pkg string) (appupdates.Update, bool)
	Open(ctx context.Context, pkg string) (appupdates.Update, io.ReadCloser, error)
	Done(pkg string)
}

func (h *Handler) registerUpdate(s *api.Server) {
	api.Register(s, op("devices-apps-update", http.MethodPost, "/api/v1/device/apps/{package}/update", "Install the update found for an app", scopeWrite),
		func(ctx context.Context, in *PackagePath) (*struct{ Body InstallResult }, error) {
			if h.updates == nil {
				return nil, huma.Error501NotImplemented("app updates are not available")
			}
			if _, ok := h.updates.Find(in.Package); !ok {
				return nil, huma.Error404NotFound("no update for this app")
			}
			if h.claim != nil {
				release, err := h.claim(ctx, in.Package)
				if err != nil {
					return nil, huma.Error409Conflict("this app is being installed already")
				}
				defer release()
			}
			if err := h.beforeUpdate(ctx, "app:"+in.Package); err != nil {
				return nil, err
			}
			if !h.uploads.try() {
				return nil, huma.Error503ServiceUnavailable("too many uploads")
			}
			defer h.uploads.done()
			u, body, err := h.updates.Open(ctx, in.Package)
			switch {
			case err == nil:
			case errors.Is(err, appupdates.ErrNotFound):
				return nil, huma.Error404NotFound("no update for this app")
			default:
				return nil, huma.Error502BadGateway("the update source is unavailable")
			}
			defer body.Close()
			upload := "update-" + u.Version.SHA256[:16]
			res, err := h.m.Upload(ctx, deviceapi.UploadHeader{ID: upload, Name: in.Package + ".apk", Size: u.Version.Size}, body)
			if err != nil {
				return nil, Err(err)
			}
			if res.SHA256 != u.Version.SHA256 || res.Size != u.Version.Size {
				_ = h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error { return c.Discard(ctx, upload) })
				return nil, huma.Error502BadGateway("the downloaded file does not match the source's checksum")
			}
			r, err := h.install(ctx, deviceapi.InstallRequest{Uploads: []string{upload}})
			if err != nil {
				return nil, err
			}
			if r.Installed {
				h.updates.Done(in.Package)
			}
			return &struct{ Body InstallResult }{Body: r}, nil
		})
}
