package api_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
)

func TestARequestTheClientLeftIsNoServerError(t *testing.T) {
	e := apitest.New(t)
	var buf bytes.Buffer
	e.API.SetLogger(slog.New(slog.NewTextHandler(&buf, nil)))
	var leave context.CancelFunc
	register := func(id string, h func(context.Context) error) {
		api.Register(e.API, api.Public(huma.Operation{OperationID: id, Method: http.MethodGet, Path: "/api/" + id}), func(ctx context.Context, _ *struct{}) (*out, error) {
			return nil, h(ctx)
		})
	}
	register("left", func(ctx context.Context) error {
		leave()
		return api.Err(fmt.Errorf("read: %w", ctx.Err()))
	})
	register("broken", func(context.Context) error {
		leave()
		return api.Err(errors.New("disk I/O error"))
	})
	register("ours", func(context.Context) error { return api.Err(fmt.Errorf("step: %w", context.Canceled)) })
	for _, id := range []string{"left", "broken", "ours"} {
		ctx, cancel := context.WithCancel(t.Context())
		leave = cancel
		e.API.Mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/"+id, nil))
		cancel()
	}
	log := buf.String()
	if strings.Contains(log, "operation=left") {
		t.Errorf("a client that left is logged:\n%s", log)
	}
	for _, id := range []string{"broken", "ours"} {
		if !strings.Contains(log, "operation="+id) {
			t.Errorf("%s is not logged:\n%s", id, log)
		}
	}
}
