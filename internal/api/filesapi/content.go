package filesapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

const (
	contentPath = "/api/v1/files/content"
	maxEdited   = 4 << 20
)

type Uploaded struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

func Attachment(name string) string {
	var ascii strings.Builder
	for i := 0; i < len(name) && ascii.Len() < 150; i++ {
		c := name[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '-' || c == '_' {
			ascii.WriteByte(c)
		} else {
			ascii.WriteByte('_')
		}
	}
	fallback := strings.Trim(ascii.String(), "._")
	if fallback == "" {
		fallback = "download"
	}
	var enc strings.Builder
	for i := 0; i < len(name) && i < deviceapi.MaxNameLen; i++ {
		c := name[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || strings.IndexByte("!#$&+-.^_`|~", c) >= 0 {
			enc.WriteByte(c)
		} else {
			enc.WriteString("%" + strings.ToUpper(strconv.FormatUint(uint64(c)>>4, 16)+strconv.FormatUint(uint64(c)&15, 16)))
		}
	}
	return `attachment; filename="` + fallback + `"; filename*=UTF-8''` + enc.String()
}

// version changes with every write to the file, and is a strong ETag.
func version(fi deviceapi.FileInfo) string {
	return `"` + strconv.FormatInt(fi.Mtime, 36) + "-" + strconv.FormatInt(fi.Size, 36) + `"`
}

func (h *Handler) open(ctx context.Context) (io.ReadWriteCloser, error) {
	if err := h.do(ctx, func(context.Context, *deviceapi.Client) error { return nil }); err != nil {
		return nil, err
	}
	return h.f.Socket(ctx, socketName)
}

func (h *Handler) registerContent(s *api.Server) {
	dl := op("files-download", http.MethodGet, contentPath, "Download a file as an attachment", ScopeRead)
	dl.Responses = map[string]*huma.Response{"200": {Description: "File bytes, always application/octet-stream", Headers: map[string]*huma.Param{"ETag": {Description: "The version of the file", Schema: &huma.Schema{Type: "string"}}}, Content: map[string]*huma.MediaType{"application/octet-stream": {}}}}
	api.Register(s, dl, func(ctx context.Context, in *struct {
		PathQuery
		ProfileQuery
		Size int64 `query:"size" minimum:"0" doc:"Read at most this many bytes from the start (0: the whole file)"`
	},
	) (*huma.StreamResponse, error) {
		ctx = InProfile(ctx, in.Profile)
		p, err := cleanItem(in.Path)
		if err != nil {
			return nil, Err(err)
		}
		if !h.acquire() {
			return nil, huma.Error503ServiceUnavailable("too many transfers")
		}
		// Asked before the read: a file that changes meanwhile then has an older version, and a save over it is refused.
		fi, statErr := h.statFile(ctx, p)
		info, body, err := h.readFile(ctx, p, in.Size)
		if err != nil {
			h.release()
			return nil, Err(err)
		}
		_, name := deviceapi.SplitPath(p)
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			defer h.release()
			defer body.Close()
			hc.SetHeader("Content-Type", "application/octet-stream")
			hc.SetHeader("Content-Length", strconv.FormatInt(info.Size, 10))
			hc.SetHeader("Content-Disposition", Attachment(name))
			hc.SetHeader("X-Content-Type-Options", "nosniff")
			hc.SetHeader("Content-Security-Policy", "sandbox; default-src 'none'")
			hc.SetHeader("Cache-Control", "no-store")
			if statErr == nil {
				hc.SetHeader("ETag", version(fi))
			}
			hc.SetStatus(http.StatusOK)
			_, _ = io.Copy(hc.BodyWriter(), body)
		}}, nil
	})

	up := op("files-upload", http.MethodPut, contentPath, "Upload a file; the body is the raw bytes and Content-Length is required", ScopeWrite)
	up.Parameters = []*huma.Param{
		{Name: "path", In: "query", Required: true, Schema: &huma.Schema{Type: "string", MaxLength: new(4096)}},
		{Name: "overwrite", In: "query", Schema: &huma.Schema{Type: "boolean"}},
		{Name: "If-Match", In: "header", Description: "The ETag of the file when it was read: it is replaced only while it is still that version, else 412. Such a body has at most 4 MiB", Schema: &huma.Schema{Type: "string", MaxLength: new(100)}},
	}
	up.RequestBody = &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"application/octet-stream": {}}}
	up.Responses = map[string]*huma.Response{"200": {Description: "Stored", Content: map[string]*huma.MediaType{"application/json": {Schema: s.API.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[Uploaded](), true, "")}}}}
	s.API.OpenAPI().AddOperation(&up)
	s.Mux.Handle("PUT "+contentPath, s.Raw(ScopeWrite, h.upload))
}

func writeErr(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	msg := "internal error"
	if se, ok := errors.AsType[huma.StatusError](Err(err)); ok {
		status, msg = se.GetStatus(), se.Error()
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": status, "title": http.StatusText(status), "detail": msg})
}

func (h *Handler) upload(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p, err := cleanItem(q.Get("path"))
	if err != nil {
		writeErr(w, err)
		return
	}
	overwrite := q.Get("overwrite") == "true"
	if r.ContentLength < 0 {
		writeErr(w, huma.Error411LengthRequired("Content-Length is required"))
		return
	}
	if r.ContentLength > h.o.MaxUpload {
		writeErr(w, huma.Error413RequestEntityTooLarge("file too large"))
		return
	}
	if !h.acquire() {
		writeErr(w, huma.Error503ServiceUnavailable("too many transfers"))
		return
	}
	defer h.release()
	ctx := r.Context()
	was := strings.TrimPrefix(r.Header.Get("If-Match"), "W/") // a proxy that compresses makes an ETag weak
	body := io.Reader(http.MaxBytesReader(w, r.Body, r.ContentLength))
	if was != "" {
		if r.ContentLength > maxEdited {
			writeErr(w, huma.Error413RequestEntityTooLarge("file too large"))
			return
		}
		// Read in full first, so that a slow client leaves no time between the check and the write.
		b, err := io.ReadAll(body)
		if err != nil || int64(len(b)) != r.ContentLength {
			writeErr(w, huma.Error400BadRequest("the body was cut off"))
			return
		}
		body = bytes.NewReader(b)
	}
	fi, err := h.statFile(ctx, p)
	missing := deviceapi.Code(err) == "not_found"
	switch {
	case was != "" && (missing || (err == nil && version(fi) != was)):
		writeErr(w, huma.Error412PreconditionFailed("the file has changed since it was read"))
		return
	case err == nil && fi.Type == deviceapi.FileTypeDir:
		writeErr(w, huma.Error409Conflict("a folder is at this path"))
		return
	case err == nil && !overwrite && was == "":
		writeErr(w, huma.Error409Conflict("a file is at this path"))
		return
	case err != nil && !missing:
		writeErr(w, err)
		return
	}
	var expect *deviceapi.FileExpect
	if was != "" {
		expect = &deviceapi.FileExpect{Size: fi.Size, Mtime: fi.Mtime}
	}
	res, err := h.writeFile(ctx, p, r.ContentLength, expect, body)
	if expect != nil && deviceapi.Code(err) == "conflict" {
		writeErr(w, huma.Error412PreconditionFailed("the file has changed since it was read"))
		return
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(Uploaded{Path: res.Path, Size: res.Size, SHA256: res.SHA256})
}
