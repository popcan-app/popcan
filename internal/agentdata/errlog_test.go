package agentdata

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

func TestStorageFailureLogsCause(t *testing.T) {
	e := apitest.New(t)
	var buf bytes.Buffer
	e.API.SetLogger(slog.New(slog.NewTextHandler(&buf, nil)))
	api.Register(e.API, api.Public(huma.Operation{OperationID: "agentdata-boom", Method: http.MethodGet, Path: "/api/boom"}),
		func(context.Context, *struct{}) (*struct{}, error) {
			return nil, errHTTP(errors.New("database is locked (5) (SQLITE_BUSY)"))
		})
	e.Start()
	c, b := e.Do(http.MethodGet, "/api/boom", "")
	if c != 500 || !strings.Contains(b, `"detail":"storage failure"`) || strings.Contains(b, "SQLITE") {
		t.Fatalf("%d %s", c, b)
	}
	if want := `operation=agentdata-boom error="database is locked (5) (SQLITE_BUSY)"`; !strings.Contains(buf.String(), want) {
		t.Fatalf("log lacks %q:\n%s", want, buf.String())
	}
}
