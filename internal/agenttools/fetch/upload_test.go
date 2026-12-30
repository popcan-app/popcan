package fetch_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
)

func TestAFileGoesWithARequest(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/moved" {
			got = append(got, "moved")
			http.Redirect(w, r, "/file", http.StatusTemporaryRedirect)
			return
		}
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
			b, _ := io.ReadAll(r.Body)
			got = append(got, r.Method+" "+r.Header.Get("Content-Type")+" "+string(b))
			return
		}
		f, h, err := r.FormFile("document")
		if err != nil {
			t.Error(err)
			return
		}
		b, _ := io.ReadAll(f)
		got = append(got, strings.Join([]string{h.Filename, h.Header.Get("Content-Type"), r.FormValue("title"), string(b)}, "|"))
	}))
	t.Cleanup(srv.Close)
	c := fetch.New(func(context.Context) fetch.Policy { return Policy(true) })
	send := func(path string, p fetch.FilePart) (fetch.Response, error) {
		t.Helper()
		got = nil
		p.Body, p.Size = strings.NewReader("%PDF"), 4
		r := fetch.Request{Method: "POST", URL: srv.URL + path}
		if err := r.Attach(p); err != nil {
			t.Fatal(err)
		}
		return c.Do(t.Context(), r)
	}
	if _, err := send("/file", fetch.FilePart{Name: "a.pdf", Type: "application/pdf"}); err != nil || len(got) != 1 || got[0] != "POST application/pdf %PDF" {
		t.Errorf("body: %q %v", got, err)
	}
	part := fetch.FilePart{Name: "a\"\r\nX: 1.pdf", Field: "document", Fields: map[string]string{"title": "Bill"}}
	if _, err := send("/file", part); err != nil || len(got) != 1 || !strings.HasSuffix(got[0], "|application/octet-stream|Bill|%PDF") || strings.ContainsAny(got[0], "\r\n") {
		t.Errorf("form: %q %v", got, err)
	}
	if res, err := send("/moved", part); len(got) != 1 || err == nil && res.Status != http.StatusTemporaryRedirect {
		t.Errorf("a file was sent twice: %q %+v %v", got, res, err)
	}
	for name, x := range map[string]struct {
		r    fetch.Request
		p    fetch.FilePart
		want error
	}{
		"a body too":           {fetch.Request{Method: "POST", Body: "x"}, fetch.FilePart{}, agenttools.ErrInvalid},
		"GET":                  {fetch.Request{Method: "GET"}, fetch.FilePart{}, agenttools.ErrInvalid},
		"too large":            {fetch.Request{Method: "POST"}, fetch.FilePart{Size: fetch.MaxUpload + 1}, agenttools.ErrTooLarge},
		"fields without field": {fetch.Request{Method: "POST"}, fetch.FilePart{Fields: map[string]string{"a": "b"}}, agenttools.ErrInvalid},
	} {
		if err := x.r.Attach(x.p); !errors.Is(err, x.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
