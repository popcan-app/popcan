package filesapi

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"image"
	"io"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/agenttools/images"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/devicesapi"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
)

const (
	thumbWait    = 20 * time.Second
	thumbQuality = 80
)

type ThumbResponse struct {
	ContentType  string `header:"Content-Type"`
	CacheControl string `header:"Cache-Control"`
	NoSniff      string `header:"X-Content-Type-Options"`
	Body         []byte
}

type InstallRequest struct {
	Path     string `json:"path" minLength:"2" maxLength:"4096"`
	ToDevice string `json:"toDevice,omitempty" maxLength:"32" doc:"Device to upload the APK to; empty means the device the file is on"`
}

type InstallUpload struct {
	Device string `json:"device"`
	Upload string `json:"upload" doc:"Upload id to pass to devices-packages-install"`
	Size   int64  `json:"size"`
}

var errNotImage = errors.New("filesapi: not an image")

func decodeThumb(b []byte, side int) (out []byte, err error) {
	defer func() {
		if recover() != nil {
			out, err = nil, errNotImage
		}
	}()
	img, _, err := images.Decode(b)
	if err != nil {
		return nil, errNotImage
	}
	var t image.Image
	if t, err = images.Thumb(img, side); err != nil {
		return nil, errNotImage
	}
	return images.Encode(t, "jpeg", thumbQuality)
}

func uploadID() (string, error) {
	b := make([]byte, 9)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "files-" + hex.EncodeToString(b), nil
}

func (h *Handler) waitThumb(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, thumbWait)
	defer cancel()
	select {
	case h.thumbs <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (h *Handler) registerExtras(s *api.Server) {
	th := op("files-thumbnail", http.MethodGet, "/api/v1/devices/{id}/files/thumbnail", "A small JPEG of a picture, made on the server", ScopeRead)
	th.Responses = map[string]*huma.Response{"200": {Description: "JPEG bytes", Content: map[string]*huma.MediaType{"image/jpeg": {}}}}
	api.Register(s, th, func(ctx context.Context, in *struct {
		PathQuery
		Side int `query:"side" minimum:"32" maximum:"512" default:"256" doc:"Longest side in pixels"`
	},
	) (*ThumbResponse, error) {
		p, err := cleanItem(in.Path)
		if err != nil {
			return nil, Err(err)
		}
		v, err := h.vol(in.ID)
		if err != nil {
			return nil, Err(err)
		}
		if !h.waitThumb(ctx) {
			return nil, huma.Error503ServiceUnavailable("too many thumbnails")
		}
		defer func() { <-h.thumbs }()
		fi, err := v.stat(ctx, p)
		if err != nil {
			return nil, Err(err)
		}
		if fi.Type != deviceapi.FileTypeFile {
			return nil, huma.Error422UnprocessableEntity("not a file")
		}
		if fi.Size > images.MaxInputBytes {
			return nil, huma.Error413RequestEntityTooLarge("picture too large for a thumbnail")
		}
		_, body, err := v.read(ctx, p, images.MaxInputBytes)
		if err != nil {
			return nil, Err(err)
		}
		b, err := io.ReadAll(io.LimitReader(body, images.MaxInputBytes+1))
		_ = body.Close()
		if err != nil {
			return nil, Err(err)
		}
		out, err := decodeThumb(b, in.Side)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity("not a picture")
		}
		return &ThumbResponse{ContentType: "image/jpeg", CacheControl: "private, max-age=300", NoSniff: "nosniff", Body: out}, nil
	})

	ar := op("files-archive", http.MethodGet, "/api/v1/devices/{id}/files/archive", "Download files and folders as one ZIP archive", ScopeRead)
	ar.Responses = map[string]*huma.Response{"200": {Description: "ZIP bytes", Content: map[string]*huma.MediaType{"application/zip": {}}}}
	api.Register(s, ar, func(ctx context.Context, in *struct {
		devicesapi.DeviceID
		Paths []string `query:"path,explode" required:"true" minItems:"1" maxItems:"100"`
		Name  string   `query:"name" maxLength:"200" doc:"File name of the archive, without .zip"`
	},
	) (*huma.StreamResponse, error) {
		if len(in.Paths) > h.o.MaxBatchPaths {
			return nil, huma.Error422UnprocessableEntity("too many paths")
		}
		v, err := h.vol(in.ID)
		if err != nil {
			return nil, Err(err)
		}
		items := make([]deviceapi.FileInfo, 0, len(in.Paths))
		for _, raw := range in.Paths {
			p, err := cleanItem(raw)
			if err != nil {
				return nil, Err(err)
			}
			fi, err := v.stat(ctx, p)
			if err != nil {
				return nil, Err(err)
			}
			items = append(items, fi)
		}
		name := in.Name
		if !deviceapi.ValidFileName(name) {
			name = "files"
		}
		if !h.acquire() {
			return nil, huma.Error503ServiceUnavailable("too many transfers")
		}
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			defer h.release()
			hc.SetHeader("Content-Type", "application/zip")
			hc.SetHeader("Content-Disposition", Attachment(name+".zip"))
			hc.SetHeader("X-Content-Type-Options", "nosniff")
			hc.SetHeader("Cache-Control", "no-store")
			hc.SetStatus(http.StatusOK)
			zw := zip.NewWriter(hc.BodyWriter())
			b := &budget{maxItems: h.o.MaxCopyItems, maxBytes: h.o.MaxCopyBytes}
			for _, fi := range items {
				_, base := deviceapi.SplitPath(fi.Path)
				if err := h.zipTree(hc.Context(), zw, v, fi, base, b); err != nil {
					return
				}
			}
			_ = zw.Close()
		}}, nil
	})

	api.Register(s, op("files-install", http.MethodPost, "/api/v1/devices/{id}/files/install", "Upload an APK from this volume to a device for devices-packages-install", ScopeWrite),
		func(ctx context.Context, in *struct {
			devicesapi.DeviceID
			Body InstallRequest
		},
		) (*struct{ Body InstallUpload }, error) {
			to := in.Body.ToDevice
			if to == "" {
				to = in.ID
			}
			if to == SharedID || !devices.ValidID(to) {
				return nil, huma.Error422UnprocessableEntity("invalid destination device")
			}
			p, err := cleanItem(in.Body.Path)
			if err != nil {
				return nil, Err(err)
			}
			v, err := h.vol(in.ID)
			if err != nil {
				return nil, Err(err)
			}
			fi, err := v.stat(ctx, p)
			if err != nil {
				return nil, Err(err)
			}
			if fi.Type != deviceapi.FileTypeFile || fi.Size < 1 || fi.Size > deviceapi.MaxUploadSize {
				return nil, huma.Error422UnprocessableEntity("not an installable file")
			}
			id, err := uploadID()
			if err != nil {
				return nil, Err(err)
			}
			_, name := deviceapi.SplitPath(p)
			if !h.acquire() {
				return nil, huma.Error503ServiceUnavailable("too many transfers")
			}
			defer h.release()
			info, body, err := v.read(ctx, p, 0)
			if err != nil {
				return nil, Err(err)
			}
			defer body.Close()
			if _, err := h.f.Upload(ctx, to, deviceapi.UploadHeader{ID: id, Name: name, Size: info.Size}, body); err != nil {
				return nil, Err(err)
			}
			return &struct{ Body InstallUpload }{Body: InstallUpload{Device: to, Upload: id, Size: info.Size}}, nil
		})
}

func (h *Handler) zipTree(ctx context.Context, zw *zip.Writer, v volume, fi deviceapi.FileInfo, name string, b *budget) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b.items++
	if b.items > b.maxItems {
		return errLimit
	}
	mod := time.UnixMilli(fi.Mtime).UTC()
	switch fi.Type {
	case deviceapi.FileTypeFile:
		if b.bytes+fi.Size > b.maxBytes {
			return errLimit
		}
		info, body, err := v.read(ctx, fi.Path, 0)
		if err != nil {
			return err
		}
		defer body.Close()
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: mod})
		if err != nil {
			return err
		}
		n, err := io.Copy(w, body)
		b.bytes += n
		if err == nil && n != info.Size {
			err = io.ErrUnexpectedEOF
		}
		return err
	case deviceapi.FileTypeDir:
	default:
		return nil
	}
	if b.depth >= h.o.MaxCopyDepth {
		return errLimit
	}
	if _, err := zw.CreateHeader(&zip.FileHeader{Name: name + "/", Method: zip.Store, Modified: mod}); err != nil {
		return err
	}
	b.depth++
	defer func() { b.depth-- }()
	return walk(ctx, v, fi.Path, func(child string, e deviceapi.FileEntry) error {
		p, err := deviceapi.JoinPath(fi.Path, child)
		if err != nil {
			return nil
		}
		return h.zipTree(ctx, zw, v, deviceapi.FileInfo{Path: p, Type: e.Type, Size: e.Size, Mtime: e.Mtime}, name+"/"+child, b)
	})
}
