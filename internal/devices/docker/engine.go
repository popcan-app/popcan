package docker

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"

	"github.com/popcan-app/popcan/internal/devices"
	engines "github.com/popcan-app/popcan/internal/engine"
)

const (
	apiVersion    = engines.Version
	DefaultSocket = engines.DefaultSocket
)

var (
	errMissing  = engines.ErrMissing
	errConflict = engines.ErrConflict
	errNotMod   = engines.ErrNotModified
)

type (
	engineError     = engines.Error
	mount           = engines.Mount
	deviceMapping   = engines.DeviceMapping
	hostConfig      = engines.HostConfig
	ulimit          = engines.Ulimit
	logConfig       = engines.LogConfig
	containerConfig = engines.ContainerConfig
	containerInfo   = engines.ContainerInfo
	volumeInfo      = engines.VolumeInfo
)

// engine is the client with the errors of the contract devices.
type engine struct{ *engines.Engine }

func newEngine(socket string) *engine { return &engine{engines.New(socket)} }

func contractErr(err error) error {
	switch {
	case errors.Is(err, engines.ErrUnavailable):
		return devices.ErrUnavailable
	case errors.Is(err, engines.ErrInvalid):
		return devices.ErrInvalid
	}
	return err
}

func (e *engine) request(ctx context.Context, method, path string, q url.Values, body io.Reader, contentType string) (*http.Response, error) {
	res, err := e.Request(ctx, method, path, q, body, contentType)
	return res, contractErr(err)
}

func (e *engine) duplex(ctx context.Context, path string, q url.Values) (io.ReadWriteCloser, error) {
	rw, err := e.Duplex(ctx, path, q, nil)
	return rw, contractErr(err)
}

func (e *engine) do(ctx context.Context, method, path string, q url.Values, in, out any) error {
	return contractErr(e.Do(ctx, method, path, q, in, out))
}

func (e *engine) doRaw(ctx context.Context, method, path string, q url.Values, body []byte, contentType string) error {
	return contractErr(e.Raw(ctx, method, path, q, body, contentType))
}

func (e *engine) stream(ctx context.Context, method, path string, q url.Values, opened func(), each func(line []byte) error) error {
	return contractErr(e.Stream(ctx, method, path, q, opened, each))
}

func (e *engine) createInternal(ctx context.Context, name string, labels map[string]string) error {
	return contractErr(e.CreateInternal(ctx, name, labels))
}

func (e *engine) hostMemory(ctx context.Context) int64 { return e.HostMemory(ctx) }

func filters(kv map[string][]string) url.Values { return engines.Filters(kv) }

func cappedLog() *logConfig { return engines.CappedLog() }
