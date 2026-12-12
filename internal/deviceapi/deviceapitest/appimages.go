package deviceapitest

import (
	"bytes"
	"cmp"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

// PutAppImage stores a file of pkg with its mtime (Unix ms) for appdata.images; a picture
// may sit at an offset after a cache header, as on a device.
func (s *Server) PutAppImage(pkg, path string, data []byte, mtime int64) {
	s.PutAppData(pkg, path, data)
	s.apps.mu.Lock()
	defer s.apps.mu.Unlock()
	if s.apps.mtimes == nil {
		s.apps.mtimes = map[string]int64{}
	}
	s.apps.mtimes[pkg+"\x00"+path] = mtime
}

func pictureAt(b []byte) (int, bool) {
	for i := 0; i < min(len(b), deviceapi.MaxAppImageOffset); i++ {
		r := b[i:]
		if bytes.HasPrefix(r, []byte("\x89PNG")) || bytes.HasPrefix(r, []byte("\xff\xd8\xff")) || bytes.HasPrefix(r, []byte("GIF8")) {
			return i, true
		}
	}
	return 0, false
}

func (s *Server) appImagesHandlers() {
	s.handlers["appdata.images"] = func(c *Call) (any, error) {
		var p struct {
			Package string `json:"package"`
			Since   int64  `json:"since"`
			Max     int    `json:"max"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.apps.mu.Lock()
		defer s.apps.mu.Unlock()
		files, ok := s.apps.files[p.Package]
		if !ok {
			return nil, notFound()
		}
		list := []deviceapi.AppImage{}
		for path, b := range files {
			if !deviceapi.ValidAppImagePath(path) {
				continue
			}
			e := deviceapi.AppImage{Path: path, Size: int64(len(b)), Mtime: s.apps.mtimes[p.Package+"\x00"+path]}
			if e.Mtime >= p.Since {
				off, ok := pictureAt(b)
				if !ok {
					continue
				}
				cfg, format, err := image.DecodeConfig(bytes.NewReader(b[off:]))
				if err != nil {
					continue
				}
				e.Probed, e.Format, e.Width, e.Height, e.Offset = true, format, cfg.Width, cfg.Height, int64(off)
			}
			list = append(list, e)
		}
		slices.SortFunc(list, func(a, b deviceapi.AppImage) int {
			if c := cmp.Compare(b.Mtime, a.Mtime); c != 0 {
				return c
			}
			return strings.Compare(a.Path, b.Path)
		})
		limit := p.Max
		if limit <= 0 {
			limit = 2000
		}
		truncated := len(list) > limit
		if truncated {
			list = list[:limit]
		}
		return map[string]any{"package": p.Package, "images": list, "truncated": truncated}, nil
	}
	s.handlers["appdata.image"] = func(c *Call) (any, error) {
		var p struct {
			Package string `json:"package"`
			Path    string `json:"path"`
			Offset  int64  `json:"offset"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.apps.mu.Lock()
		defer s.apps.mu.Unlock()
		b, ok := s.apps.files[p.Package][p.Path]
		if !ok || !deviceapi.ValidAppImagePath(p.Path) {
			return nil, notFound()
		}
		if p.Offset < 0 || p.Offset >= int64(len(b)) {
			return nil, rejected()
		}
		if off, ok := pictureAt(b[p.Offset:]); !ok || off != 0 || int64(len(b))-p.Offset > deviceapi.MaxAppImageBytes {
			return nil, rejected()
		}
		return map[string]any{"package": p.Package, "path": p.Path, "size": int64(len(b)) - p.Offset, "data": b[p.Offset:]}, nil
	}
}
