package filesapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

var (
	errLimit   = errors.New("filesapi: transfer limit reached")
	errInside  = errors.New("filesapi: destination is inside the source")
	errNoNames = errors.New("filesapi: no free name")
	errBusy    = errors.New("filesapi: too many transfers")
)

type TransferRequest struct {
	Mode     string   `json:"mode" enum:"copy,move"`
	Paths    []string `json:"paths" minItems:"1" maxItems:"100"`
	ToFolder string   `json:"toFolder" minLength:"1" maxLength:"4096"`
	Policy   string   `json:"policy,omitempty" enum:"keep-both,replace,skip" doc:"What to do when the destination has the same name; default keep-both"`
}

type TransferFailure struct {
	Path string `json:"path"`
	Code string `json:"code"`
}

type TransferResult struct {
	Done    []Moved           `json:"done"`
	Skipped []string          `json:"skipped"`
	Failed  []TransferFailure `json:"failed"`
	Bytes   int64             `json:"bytes"`
}

func Numbered(name string, n int, dir bool) string {
	stem, ext := name, ""
	if !dir {
		if i := strings.LastIndexByte(name, '.'); i > 0 && i < len(name)-1 {
			stem, ext = name[:i], name[i:]
		}
	}
	suffix := " (" + strconv.Itoa(n) + ")" + ext
	for len(stem)+len(suffix) > deviceapi.MaxNameLen && stem != "" {
		_, size := utf8.DecodeLastRuneInString(stem)
		stem = stem[:len(stem)-size]
	}
	return stem + suffix
}

type budget struct {
	items, maxItems int
	bytes, maxBytes int64
	depth           int
}

func failCode(err error) string {
	switch {
	case errors.Is(err, errLimit):
		return "limit"
	case errors.Is(err, errInside), errors.Is(err, errInvalidPath), errors.Is(err, deviceapi.ErrInvalid):
		return "invalid"
	case errors.Is(err, errNoNames):
		return "conflict"
	}
	if c := deviceapi.Code(err); c != "" {
		return c
	}
	return "failed"
}

func (h *Handler) stat(ctx context.Context, p string) (deviceapi.FileInfo, bool, error) {
	fi, err := h.statFile(ctx, p)
	if deviceapi.Code(err) == "not_found" {
		return fi, false, nil
	}
	return fi, err == nil, err
}

func (h *Handler) registerTransfer(s *api.Server) {
	api.Register(s, op("files-transfer", http.MethodPost, "/api/v1/files/transfer", "Copy or move files and folders to another folder", ScopeWrite),
		func(ctx context.Context, in *struct {
			Body TransferRequest
		},
		) (*struct{ Body TransferResult }, error) {
			req := in.Body
			folder, err := cleanPath(req.ToFolder)
			if err != nil {
				return nil, Err(err)
			}
			if len(req.Paths) > h.o.MaxBatchPaths {
				return nil, huma.Error422UnprocessableEntity("too many paths")
			}
			policy := req.Policy
			if policy == "" {
				policy = "keep-both"
			}
			if fi, ok, err := h.stat(ctx, folder); err != nil || !ok || fi.Type != deviceapi.FileTypeDir {
				if err == nil {
					err = &deviceapi.Error{Code: "not_found"}
				}
				return nil, Err(err)
			}
			if !h.acquire() {
				return nil, huma.Error503ServiceUnavailable("too many transfers")
			}
			defer h.release()
			res := TransferResult{Done: []Moved{}, Skipped: []string{}, Failed: []TransferFailure{}}
			b := &budget{maxItems: h.o.MaxCopyItems, maxBytes: h.o.MaxCopyBytes}
			for _, raw := range req.Paths {
				if ctx.Err() != nil {
					return nil, Err(ctx.Err())
				}
				src, err := cleanItem(raw)
				if err != nil {
					res.Failed = append(res.Failed, TransferFailure{Path: truncate(raw), Code: "invalid"})
					continue
				}
				dst, skipped, err := h.transferOne(ctx, req.Mode, policy, src, folder, b)
				switch {
				case err != nil:
					res.Failed = append(res.Failed, TransferFailure{Path: src, Code: failCode(err)})
				case skipped:
					res.Skipped = append(res.Skipped, src)
				default:
					res.Done = append(res.Done, Moved{From: src, To: dst})
				}
			}
			res.Bytes = b.bytes
			return &struct{ Body TransferResult }{Body: res}, nil
		})
}

func truncate(s string) string {
	if len(s) > 256 {
		s = s[:256]
	}
	return strings.ToValidUTF8(s, "")
}

func (h *Handler) transferOne(ctx context.Context, mode, policy, src, folder string, b *budget) (string, bool, error) {
	_, name := deviceapi.SplitPath(src)
	dst, err := deviceapi.JoinPath(folder, name)
	if err != nil {
		return "", false, errInvalidPath
	}
	if strings.HasPrefix(dst, src+"/") {
		return "", false, errInside
	}
	srcInfo, ok, err := h.stat(ctx, src)
	if err != nil {
		return "", false, err
	}
	if !ok {
		return "", false, &deviceapi.Error{Code: "not_found"}
	}
	isDir := srcInfo.Type == deviceapi.FileTypeDir
	if dst == src && mode == "move" {
		return "", true, nil
	}
	_, exists, err := h.stat(ctx, dst)
	if err != nil {
		return "", false, err
	}
	replace := false
	if exists {
		switch {
		case policy == "skip":
			return "", true, nil
		case policy == "replace" && dst != src:
			replace = true
		default:
			dst, err = h.freeName(ctx, folder, name, isDir)
			if err != nil {
				return "", false, err
			}
		}
	}
	if replace {
		if strings.HasPrefix(src, dst+"/") {
			return "", false, errInside
		}
		if _, err := h.removeFile(ctx, dst, true); err != nil {
			return "", false, err
		}
	}
	if mode == "move" {
		return dst, false, h.moveFile(ctx, src, dst, false)
	}
	b.depth = 0
	if err := h.copyTree(ctx, src, srcInfo, dst, b); err != nil {
		return "", false, err
	}
	return dst, false, nil
}

func (h *Handler) freeName(ctx context.Context, folder, name string, dir bool) (string, error) {
	for n := 2; n <= 100; n++ {
		p, err := deviceapi.JoinPath(folder, Numbered(name, n, dir))
		if err != nil {
			return "", errInvalidPath
		}
		_, exists, err := h.stat(ctx, p)
		if err != nil {
			return "", err
		}
		if !exists {
			return p, nil
		}
	}
	return "", errNoNames
}

func (h *Handler) copyTree(ctx context.Context, src string, info deviceapi.FileInfo, dst string, b *budget) error {
	b.items++
	if b.items > b.maxItems {
		return errLimit
	}
	switch info.Type {
	case deviceapi.FileTypeFile:
		return h.copyFile(ctx, src, dst, b)
	case deviceapi.FileTypeDir:
	default:
		return nil
	}
	if b.depth >= h.o.MaxCopyDepth {
		return errLimit
	}
	if _, err := h.mkdir(ctx, dst); err != nil {
		return err
	}
	b.depth++
	defer func() { b.depth-- }()
	return h.walk(ctx, src, func(name string, e deviceapi.FileEntry) error {
		s, err1 := deviceapi.JoinPath(src, name)
		d, err2 := deviceapi.JoinPath(dst, name)
		if err1 == nil && err2 == nil {
			return h.copyTree(ctx, s, deviceapi.FileInfo{Path: s, Type: e.Type, Size: e.Size}, d, b)
		}
		return nil
	})
}

func (h *Handler) walk(ctx context.Context, dir string, f func(name string, e deviceapi.FileEntry) error) error {
	for offset := 0; ; {
		page, err := h.listFiles(ctx, dir, offset, 500)
		if err != nil {
			return err
		}
		for _, e := range page.Entries {
			if err := f(e.Name, e); err != nil {
				return err
			}
		}
		n := len(page.Entries) + page.Skipped
		offset += n
		if n == 0 || offset >= page.Total {
			return nil
		}
	}
}

func (h *Handler) copyFile(ctx context.Context, src, dst string, b *budget) error {
	info, body, err := h.readFile(ctx, src, 0)
	if err != nil {
		return err
	}
	defer body.Close()
	if b.bytes+info.Size > b.maxBytes {
		return errLimit
	}
	if _, err := h.writeFile(ctx, dst, info.Size, nil, body); err != nil {
		return err
	}
	b.bytes += info.Size
	return nil
}

// Put stores a file in a folder of the phone under a name that is free there and answers its path.
func (h *Handler) Put(ctx context.Context, folder, name string, size int64, body io.Reader) (string, error) {
	p, err := deviceapi.JoinPath(folder, name)
	if err != nil {
		return "", errInvalidPath
	}
	if !h.acquire() {
		return "", errBusy
	}
	defer h.release()
	_, taken, err := h.stat(ctx, p)
	if err == nil && taken {
		p, err = h.freeName(ctx, folder, name, false)
	}
	if err != nil {
		return "", err
	}
	res, err := h.writeFile(ctx, p, size, nil, body)
	if err != nil {
		return "", err
	}
	return res.Path, nil
}
