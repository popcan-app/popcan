package gate

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/s3"
)

type Options struct {
	Table    objects.Table
	Storages objects.Storages
	Dialer   objects.Dialer
	Clients  objects.Clients
	Now      func() time.Time
	Log      *slog.Logger
}

type gate struct{}

func New(Options) objects.Gate { return gate{} }

func (gate) Serve(_ objects.From, w http.ResponseWriter, _ *http.Request) {
	http.Error(w, "this version of Popcan cannot do this yet", http.StatusNotImplemented)
}
func (gate) Watch(string, objects.Journal) func() { return func() {} }
func (gate) Busy(string) (int, int)               { return 0, 0 }
func (gate) Hold(context.Context, string, time.Duration) (objects.Held, error) {
	return nil, objects.ErrNotBuilt
}
func (gate) Inside() objects.Client { return s3.New(s3.Options{}) }
