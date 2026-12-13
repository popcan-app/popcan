package api_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
)

func TestInternalErrorsAreLogged(t *testing.T) {
	e := apitest.New(t)
	var buf bytes.Buffer
	e.API.SetLogger(slog.New(slog.NewTextHandler(&buf, nil)))
	fail := func(err error) func(context.Context, *struct{}) (*out, error) {
		return func(context.Context, *struct{}) (*out, error) { return nil, err }
	}
	api.Register(e.API, api.Public(huma.Operation{OperationID: "boom", Method: http.MethodGet, Path: "/api/boom"}), fail(api.Err(errors.New("database is locked (5) (SQLITE_BUSY)"))))
	api.Register(e.API, api.Public(huma.Operation{OperationID: "raw", Method: http.MethodGet, Path: "/api/raw"}), fail(errors.New("plain failure")))
	api.Register(e.API, api.Public(huma.Operation{OperationID: "fixed", Method: http.MethodGet, Path: "/api/fixed"}), fail(api.Fail(errors.New("disk I/O error"), "storage failure")))
	api.Register(e.API, api.Public(huma.Operation{OperationID: "gone", Method: http.MethodGet, Path: "/api/gone"}), fail(huma.Error404NotFound("not found")))
	api.Register(e.API, api.Public(huma.Operation{OperationID: "down", Method: http.MethodGet, Path: "/api/down"}), fail(huma.Error503ServiceUnavailable("not connected yet")))
	e.Start()

	c, b := e.Do(http.MethodGet, "/api/boom", "")
	if c != 500 || !strings.Contains(b, `"detail":"internal error"`) || strings.Contains(b, "SQLITE") {
		t.Fatalf("boom %d %s", c, b)
	}
	if c, _ := e.Do(http.MethodGet, "/api/raw", ""); c != 500 {
		t.Fatalf("raw %d", c)
	}
	if c, b := e.Do(http.MethodGet, "/api/fixed", ""); c != 500 || !strings.Contains(b, `"detail":"storage failure"`) || strings.Contains(b, "disk") {
		t.Fatalf("fixed %d %s", c, b)
	}
	if c, _ := e.Do(http.MethodGet, "/api/gone", ""); c != 404 {
		t.Fatalf("gone %d", c)
	}
	if c, _ := e.Do(http.MethodGet, "/api/down", ""); c != 503 {
		t.Fatalf("down %d", c)
	}
	log := buf.String()
	for _, want := range []string{
		`level=ERROR msg="api: internal error" operation=boom error="database is locked (5) (SQLITE_BUSY)"`,
		`operation=raw error="plain failure"`,
		`operation=fixed error="disk I/O error"`,
	} {
		if !strings.Contains(log, want) {
			t.Fatalf("log lacks %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, "operation=gone") || strings.Contains(log, "operation=down") {
		t.Fatalf("an expected error was logged:\n%s", log)
	}
}
