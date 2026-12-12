package deviceapi

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
)

const (
	FeatureAppImages  = "appImages"
	MaxAppImages      = 5000
	MaxAppImageBytes  = 6 << 20
	MaxAppImageOffset = 8 << 10
	maxAppImagePixels = 1 << 16
	maxAppImageFile   = 16 << 20
)

var appImageRoots = []string{"cache", "app_webview", "files"}

type AppImage struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Mtime  int64  `json:"mtime"`
	Probed bool   `json:"probed"`
	Format string `json:"format,omitempty"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	Offset int64  `json:"offset,omitempty"`
}

type AppImages struct {
	Images    []AppImage `json:"images"`
	Truncated bool       `json:"truncated"`
}

func ValidAppImagePath(p string) bool {
	rest, ok := strings.CutPrefix(p, "data/")
	if !ok || !ValidAppDataPath(p) {
		return false
	}
	root, _, ok := strings.Cut(rest, "/")
	return ok && slices.Contains(appImageRoots, root)
}

func (c *Client) AppImages(ctx context.Context, pkg string, since int64, limit int) (AppImages, error) {
	if !ValidPackage(pkg) || since < 0 || limit < 0 || limit > MaxAppImages {
		return AppImages{}, ErrInvalid
	}
	p := map[string]any{"package": pkg}
	if since > 0 {
		p["since"] = since
	}
	if limit > 0 {
		p["max"] = limit
	}
	var raw json.RawMessage
	if err := c.Call(ctx, "appdata.images", p, &raw); err != nil {
		return AppImages{}, err
	}
	return DecodeAppImages(raw, pkg, limit)
}

func DecodeAppImages(data []byte, pkg string, limit int) (AppImages, error) {
	var w struct {
		Package   string     `json:"package"`
		Images    []AppImage `json:"images"`
		Truncated bool       `json:"truncated"`
	}
	if json.Unmarshal(data, &w) != nil || (w.Package != "" && w.Package != pkg) {
		return AppImages{}, ErrProtocol
	}
	if limit <= 0 || limit > MaxAppImages {
		limit = MaxAppImages
	}
	out := AppImages{Images: make([]AppImage, 0, min(len(w.Images), limit)), Truncated: w.Truncated}
	seen := map[string]bool{}
	for _, e := range w.Images {
		if len(out.Images) >= limit {
			out.Truncated = true
			break
		}
		if !ValidAppImagePath(e.Path) || seen[e.Path] || e.Size <= 0 || e.Size > maxAppImageFile || e.Mtime < 0 || e.Mtime > 1<<45 {
			continue
		}
		seen[e.Path] = true
		if e.Probed && (!slices.Contains([]string{"png", "jpeg", "gif", "webp"}, e.Format) || e.Width <= 0 || e.Height <= 0 ||
			e.Width > maxAppImagePixels || e.Height > maxAppImagePixels || e.Offset < 0 || e.Offset > MaxAppImageOffset || e.Offset >= e.Size) {
			continue
		}
		if !e.Probed {
			e.Format, e.Width, e.Height, e.Offset = "", 0, 0, 0
		}
		out.Images = append(out.Images, e)
	}
	slices.SortFunc(out.Images, func(a, b AppImage) int {
		if c := cmp.Compare(b.Mtime, a.Mtime); c != 0 {
			return c
		}
		return strings.Compare(a.Path, b.Path)
	})
	return out, nil
}

func (c *Client) AppImage(ctx context.Context, pkg, path string, offset int64) ([]byte, error) {
	if !ValidPackage(pkg) || !ValidAppImagePath(path) || offset < 0 || offset > MaxAppImageOffset {
		return nil, ErrInvalid
	}
	var raw json.RawMessage
	if err := c.Call(ctx, "appdata.image", map[string]any{"package": pkg, "path": path, "offset": offset}, &raw); err != nil {
		return nil, err
	}
	return DecodeAppImage(raw, pkg, path)
}

func DecodeAppImage(data []byte, pkg, path string) ([]byte, error) {
	if len(data) > MaxAppImageBytes*4/3*17/16+4096 {
		return nil, ErrTooLarge
	}
	var w struct {
		Package string `json:"package"`
		Path    string `json:"path"`
		Data    []byte `json:"data"`
	}
	if json.Unmarshal(data, &w) != nil || (w.Package != "" && w.Package != pkg) || w.Path != path || len(w.Data) == 0 {
		return nil, ErrProtocol
	}
	if len(w.Data) > MaxAppImageBytes {
		return nil, ErrTooLarge
	}
	return w.Data, nil
}
