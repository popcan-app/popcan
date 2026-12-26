package api_test

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/auth"
)

func TestWhatLimitReadIsWhatRuns(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	got := ""
	op := func(id string) huma.Operation {
		return api.Scoped(huma.Operation{OperationID: id, Method: http.MethodPost, Path: "/api/v1/" + id}, "files.write")
	}
	type said struct {
		Text string `json:"text,omitempty"`
	}
	api.Register(e.API, op("json"), func(_ context.Context, in *struct{ Body said }) (*struct{}, error) {
		got = in.Body.Text
		return nil, nil
	})
	api.Register(e.API, op("maybe"), func(_ context.Context, in *struct{ Body *said }) (*struct{}, error) {
		if got = "nothing"; in.Body != nil {
			got = in.Body.Text
		}
		return nil, nil
	})
	api.Register(e.API, op("form"), func(_ context.Context, in *struct{ RawBody multipart.Form }) (*struct{}, error) {
		f, err := in.RawBody.File["file"][0].Open()
		if err != nil {
			return nil, err
		}
		defer func() { _ = f.Close() }()
		b, err := io.ReadAll(f)
		got = in.RawBody.Value["name"][0] + ":" + string(b)
		return nil, err
	})
	e.API.Mux.Handle("POST /api/v1/raw", e.API.Raw("files.write", func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = string(b)
	}))
	shown := ""
	e.API.Limit(func(_ context.Context, _ auth.Principal, operation, _ string, what func() (string, bool)) (int, string) {
		text, whole := what()
		if whole {
			shown = text
		} else if operation != "" {
			return http.StatusForbidden, "too long"
		}
		return 0, ""
	})
	e.Start()
	e.Owner()
	_, token, err := e.Auth.CreateAPIToken(t.Context(), "all", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	var form bytes.Buffer
	w := multipart.NewWriter(&form)
	_ = w.WriteField("name", "note")
	f, _ := w.CreateFormFile("file", "note.txt")
	_, _ = io.WriteString(f, "line one\nline two")
	_ = w.Close()
	long := `{"text":"` + strings.Repeat("x", 5<<10) + `"}`
	for _, x := range []struct {
		name, path, kind, body, want string
		status                       int
	}{
		{"json", "json", "application/json", `{"text":"hello"}`, "hello", http.StatusNoContent},
		{"no body where one has to be", "json", "application/json", "", "", http.StatusBadRequest},
		{"no body where one may be", "maybe", "application/json", "", "nothing", http.StatusNoContent},
		{"a body where one may be", "maybe", "application/json", `{"text":"hello"}`, "hello", http.StatusNoContent},
		{"a form", "form", w.FormDataContentType(), form.String(), "note:line one\nline two", http.StatusNoContent},
		{"raw", "raw", "text/plain", "hello", "hello", http.StatusOK},
		{"too long to be shown", "json", "application/json", long, "", http.StatusForbidden},
		{"no text", "json", "application/json", "{\"text\":\"\xff\"}", "", http.StatusForbidden},
	} {
		got, shown = "", ""
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, e.Server.URL+"/api/v1/"+x.path, strings.NewReader(x.body))
		req.Header.Set("Content-Type", x.kind)
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := e.Server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != x.status || got != x.want {
			t.Errorf("%s: %d %s, the handler got %q", x.name, res.StatusCode, b, got)
		}
		want := "POST /api/v1/" + x.path
		if x.body != "" {
			want += "\n" + x.body
		}
		if x.status != http.StatusForbidden && shown != want {
			t.Errorf("%s: the owner sees %q", x.name, shown)
		}
	}
}
