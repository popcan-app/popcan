package s3

import (
	"context"
	"io"
	"log/slog"
	"net"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
)

// Options of a client of one storage. Dial is a Dialer bound to it; TLS is made here when Address begins with https.
type Options struct {
	Address string
	Region  string
	Key     string
	Secret  objects.Secret
	Dial    func(ctx context.Context) (net.Conn, error)
	Log     *slog.Logger
}

type client struct{}

func New(Options) objects.Client { return client{} }

func (client) List(context.Context, string, string, string, string, int) (objects.Page, error) {
	return objects.Page{}, objects.ErrNotBuilt
}

func (client) Head(context.Context, string, string) (objects.Object, error) {
	return objects.Object{}, objects.ErrNotBuilt
}

func (client) Get(context.Context, string, string, objects.Range) (io.ReadCloser, objects.Object, error) {
	return nil, objects.Object{}, objects.ErrNotBuilt
}

func (client) Put(context.Context, string, string, io.Reader, int64, objects.Object, objects.Condition) (string, error) {
	return "", objects.ErrNotBuilt
}

func (client) Delete(context.Context, string, []string) ([]string, error) {
	return nil, objects.ErrNotBuilt
}

func (client) Tags(context.Context, string, string) (map[string]string, error) {
	return nil, objects.ErrNotBuilt
}

func (client) Upload(context.Context, string, string, objects.Object) (objects.Upload, error) {
	return objects.Upload{}, objects.ErrNotBuilt
}

func (client) Uploads(context.Context, string) ([]objects.Upload, error) {
	return nil, objects.ErrNotBuilt
}

func (client) PutPart(context.Context, objects.Upload, int, io.Reader, int64) (objects.Part, error) {
	return objects.Part{}, objects.ErrNotBuilt
}

func (client) CopyPart(context.Context, objects.Upload, int, string, string, objects.Range) (objects.Part, error) {
	return objects.Part{}, objects.ErrNotBuilt
}

func (client) Parts(context.Context, objects.Upload) ([]objects.Part, error) {
	return nil, objects.ErrNotBuilt
}

func (client) Complete(context.Context, objects.Upload, []objects.Part, objects.Condition) (string, error) {
	return "", objects.ErrNotBuilt
}
func (client) Abort(context.Context, objects.Upload) error { return objects.ErrNotBuilt }
func (client) MakeBucket(context.Context, string) error    { return objects.ErrNotBuilt }
func (client) RemoveBucket(context.Context, string) error  { return objects.ErrNotBuilt }
func (client) Buckets(context.Context) ([]string, error)   { return nil, objects.ErrNotBuilt }
func (client) Keeps(context.Context, string) (objects.Keeps, error) {
	return objects.Keeps{}, objects.ErrNotBuilt
}
func (client) Clock() time.Time { return time.Time{} }
