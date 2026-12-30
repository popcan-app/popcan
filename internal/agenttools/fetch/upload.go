package fetch

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
)

const (
	// MaxUpload is the largest file one request takes along.
	MaxUpload = 64 << 20
	maxFields = 32
	// uploadTime replaces the shorter time of a request without a file.
	uploadTime = 5 * time.Minute
)

// Upload is a body that is read once, so a request with one is not sent again after a redirect.
type Upload struct {
	Body io.Reader
	Size int64
	Type string
}

// FilePart is a file for a request. With Field it is a part of a form beside Fields, without it is the whole body.
type FilePart struct {
	Body   io.Reader
	Size   int64
	Name   string
	Type   string
	Field  string
	Fields map[string]string
}

var quoted = strings.NewReplacer("\\", "\\\\", `"`, "%22", "\r", " ", "\n", " ")

// Attach makes a file the body of the request.
func (r *Request) Attach(f FilePart) error {
	switch {
	case r.Body != "":
		return fmt.Errorf("%w: a request has a body or a file, not both", agenttools.ErrInvalid)
	case !Changes(r.Method):
		return fmt.Errorf("%w: a file goes with POST, PUT or PATCH", agenttools.ErrInvalid)
	case f.Size > MaxUpload:
		return fmt.Errorf("%w: a request takes a file of at most %d MiB", agenttools.ErrTooLarge, MaxUpload>>20)
	case len(f.Fields) > maxFields || f.Field == "" && len(f.Fields) > 0:
		return fmt.Errorf("%w: fields need the field of the file, and there are at most %d", agenttools.ErrInvalid, maxFields)
	}
	if f.Type == "" {
		f.Type = "application/octet-stream"
	}
	if f.Field == "" {
		r.Upload = &Upload{Body: f.Body, Size: f.Size, Type: f.Type}
		return nil
	}
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for _, k := range slices.Sorted(maps.Keys(f.Fields)) {
		if err := w.WriteField(k, f.Fields[k]); err != nil {
			return err
		}
	}
	if b.Len() > maxRequestBody {
		return fmt.Errorf("%w: the fields are capped at 1 MiB", agenttools.ErrTooLarge)
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="`+quoted.Replace(f.Field)+`"; filename="`+quoted.Replace(f.Name)+`"`)
	h.Set("Content-Type", f.Type)
	if _, err := w.CreatePart(h); err != nil {
		return err
	}
	head := bytes.Clone(b.Bytes())
	b.Reset()
	if err := w.Close(); err != nil {
		return err
	}
	tail := bytes.Clone(b.Bytes())
	r.Upload = &Upload{
		Body: io.MultiReader(bytes.NewReader(head), f.Body, bytes.NewReader(tail)),
		Size: int64(len(head)) + f.Size + int64(len(tail)), Type: w.FormDataContentType(),
	}
	return nil
}

func (u *Upload) into(r *http.Request) {
	r.Body, r.GetBody, r.ContentLength = io.NopCloser(u.Body), nil, u.Size
	if u.Size == 0 {
		r.Body = http.NoBody
	}
	r.Header.Set("Content-Type", u.Type)
}

// FileAsk names a file of the phone that goes with a request. Name and Type are those of the file unless given.
type FileAsk struct {
	Path    string            `json:"path"`
	Profile *int              `json:"profile"`
	Name    string            `json:"name"`
	Type    string            `json:"type"`
	Field   string            `json:"field"`
	Fields  map[string]string `json:"fields"`
}

// AttachPhone puts a file of the phone into the request, and nobody reads it on the way. done ends the reading.
func (r *Request) AttachPhone(ctx context.Context, files agenttools.Files, profile int, in FileAsk) (done func(), err error) {
	if in.Path == "" || in.Profile != nil && !agenttools.ValidProfile(*in.Profile) {
		return nil, fmt.Errorf("%w: file is { path, profile?, name?, type?, field?, fields? }", agenttools.ErrInvalid)
	}
	if in.Profile != nil {
		profile = *in.Profile
	}
	x, err := files.Stat(ctx, profile, in.Path)
	if err != nil {
		return nil, err
	}
	if x.Folder {
		return nil, fmt.Errorf("%w: only a file can be sent", agenttools.ErrInvalid)
	}
	if x.Size > MaxUpload {
		return nil, fmt.Errorf("%w: a request takes a file of at most %d MiB", agenttools.ErrTooLarge, MaxUpload>>20)
	}
	o, err := files.Open(ctx, profile, in.Path, 0, 0)
	if err != nil {
		return nil, err
	}
	err = r.Attach(FilePart{Body: o.Body, Size: o.Size, Name: cmp.Or(in.Name, x.Name), Type: cmp.Or(in.Type, x.Type), Field: in.Field, Fields: in.Fields})
	if err != nil {
		_ = o.Body.Close()
		return nil, err
	}
	return func() { _ = o.Body.Close() }, nil
}
