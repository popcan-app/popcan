package filesapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"reflect"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/devicesapi"
	"github.com/popcan-app/popcan/internal/appinstall"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/savedfiles"
)

const (
	ScopeRead  = "files.read"
	ScopeWrite = "files.write"
	tag        = "Files"
	callWait   = 30 * time.Second
	socketName = "files"
)

type Fleet interface {
	Do(ctx context.Context, f func(*deviceapi.Client) error) error
	Socket(ctx context.Context, name string) (net.Conn, error)
}

type Options struct {
	MaxUpload     int64
	MaxTransfers  int
	MaxCopyItems  int
	MaxCopyDepth  int
	MaxCopyBytes  int64
	MaxBatchPaths int
	MaxCached     int
	MaxThumbs     int
	// Inspect takes an app file to where installs read it.
	Inspect func(ctx context.Context, name string, size int64, body io.Reader) (appinstall.AppFile, error)
	// Saved remembers which app saved a file.
	Saved *savedfiles.Store
	// ServerApps take files that are sent to them. Without them there are none.
	ServerApps ServerApps
	Now        func() time.Time
	Log        *slog.Logger
}

type Handler struct {
	f      Fleet
	o      Options
	slots  chan struct{}
	thumbs chan struct{}
	cache  *listingCache
}

func Register(s *api.Server, f Fleet, o Options) *Handler {
	if o.MaxUpload <= 0 {
		o.MaxUpload = 2 << 30
	}
	if o.MaxTransfers <= 0 {
		o.MaxTransfers = 4
	}
	if o.MaxCopyItems <= 0 {
		o.MaxCopyItems = 2000
	}
	if o.MaxCopyDepth <= 0 {
		o.MaxCopyDepth = 16
	}
	if o.MaxCopyBytes <= 0 {
		o.MaxCopyBytes = 8 << 30
	}
	if o.MaxBatchPaths <= 0 {
		o.MaxBatchPaths = 100
	}
	if o.MaxCached <= 0 {
		o.MaxCached = 256
	}
	if o.MaxThumbs <= 0 {
		o.MaxThumbs = 2
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	s.PrefixSchemas(reflect.TypeFor[Handler]().PkgPath(), "Files")
	s.PrefixSchemas(reflect.TypeFor[savedfiles.File]().PkgPath(), "Saved")
	h := &Handler{f: f, o: o, slots: make(chan struct{}, o.MaxTransfers), thumbs: make(chan struct{}, o.MaxThumbs), cache: newListingCache(o.MaxCached, o.Now)}
	h.registerControl(s)
	h.registerTransfer(s)
	h.registerContent(s)
	h.registerExtras(s)
	h.registerSaved(s)
	return h
}

func op(id, method, path, summary, scope string) huma.Operation {
	return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{tag}}, scope)
}

func Err(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[huma.StatusError](err); ok {
		return err
	}
	switch deviceapi.Code(err) {
	case "rejected":
		return huma.Error403Forbidden("device error rejected")
	case "storage":
		return huma.NewError(http.StatusInsufficientStorage, "device error storage")
	case "conflict":
		return huma.Error409Conflict("device error conflict")
	}
	if errors.Is(err, errBusy) {
		return huma.Error503ServiceUnavailable("too many transfers")
	}
	if errors.Is(err, errInvalidPath) || errors.Is(err, deviceapi.ErrInvalid) {
		return huma.Error422UnprocessableEntity("invalid path")
	}
	return devicesapi.Err(err)
}

var errInvalidPath = errors.New("filesapi: invalid path")

func cleanPath(p string) (string, error) {
	c, err := deviceapi.CleanPath(p)
	if err != nil {
		return "", errInvalidPath
	}
	return c, nil
}

func cleanItem(p string) (string, error) {
	c, err := cleanPath(p)
	if err == nil && c == "/" {
		return "", errInvalidPath
	}
	return c, err
}

func (h *Handler) do(ctx context.Context, f func(context.Context, *deviceapi.Client) error) error {
	ctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	return h.f.Do(ctx, func(c *deviceapi.Client) error {
		if !c.Hello().Has("files") {
			return &deviceapi.Error{Code: "unsupported"}
		}
		return f(ctx, c.FilesOf(profileOf(ctx)))
	})
}

func (h *Handler) acquire() bool {
	select {
	case h.slots <- struct{}{}:
		return true
	default:
		return false
	}
}

func (h *Handler) release() { <-h.slots }
