package api_test

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
)

func TestSecretsAreHiddenFromEveryoneButTheOwner(t *testing.T) {
	e := apitest.New(t)
	e.API.Hide(func(b []byte) []byte { return bytes.ReplaceAll(b, []byte("s3cret"), []byte("[secret]")) })
	type out struct {
		Body struct {
			Text string `json:"text"`
			N    int64  `json:"n"`
		}
	}
	api.Register(e.API, huma.Operation{OperationID: "echo", Method: http.MethodGet, Path: "/api/v1/echo", Metadata: map[string]any{}}, func(context.Context, *struct{}) (*out, error) {
		o := &out{}
		o.Body.Text, o.Body.N = "it is s3cret", 1<<62
		return o, nil
	})
	e.Start()
	e.Owner()
	if c, b := e.Do(http.MethodGet, "/api/v1/echo", ""); c != 200 || !strings.Contains(b, "it is s3cret") {
		t.Fatalf("the owner: %d %s", c, b)
	}
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "x", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	if c, b := e.Do(http.MethodGet, "/api/v1/echo", ""); c != 200 || !strings.Contains(b, "it is [secret]") || !strings.Contains(b, "4611686018427387904") {
		t.Fatalf("a token: %d %s", c, b)
	}
}
