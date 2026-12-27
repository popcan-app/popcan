package deviceapi_test

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestWebFetch(t *testing.T) {
	c, srv := webClient(t)
	var sent map[string]any
	srv.Handle("web.fetch", func(call *deviceapitest.Call) (any, error) {
		sent = params(call)
		return map[string]any{"status": 200, "url": "https://shop.example/a", "headers": map[string]string{"content-type": "text/plain"}, "body": "aGVsbG8=", "truncated": false}, nil
	})
	ok := deviceapi.WebFetchRequest{URL: "https://shop.example/a", Method: "POST", Body: []byte("x=1"), Session: "work", AllowHosts: []string{"shop.example"}, TimeoutMs: 1000}
	got, err := c.WebFetch(t.Context(), ok)
	if err != nil || got.Status != 200 || string(got.Body) != "hello" || got.Headers["content-type"] != "text/plain" {
		t.Fatalf("%+v %v", got, err)
	}
	if names := slices.Sorted(maps.Keys(sent)); !slices.Equal(names, []string{"allowHosts", "body", "maxBytes", "method", "session", "timeoutMs", "url"}) || sent["body"] != "eD0x" {
		t.Fatalf("%v", sent)
	}
	calls := len(srv.Calls())
	for name, change := range map[string]func(*deviceapi.WebFetchRequest){
		"no address":     func(r *deviceapi.WebFetchRequest) { r.URL = "" },
		"a bad session":  func(r *deviceapi.WebFetchRequest) { r.Session = "../x" },
		"no hosts":       func(r *deviceapi.WebFetchRequest) { r.AllowHosts = nil },
		"too many hosts": func(r *deviceapi.WebFetchRequest) { r.DenyHosts = make([]string, 257) },
		"a large body":   func(r *deviceapi.WebFetchRequest) { r.Body = make([]byte, deviceapi.MaxWebFetchBody+1) },
	} {
		bad := ok
		change(&bad)
		if _, err := c.WebFetch(t.Context(), bad); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(srv.Calls()) != calls {
		t.Fatal("a rejected request reached the phone")
	}
}

func TestDecodeWebFetch(t *testing.T) {
	for _, bad := range []string{`{}`, `{"status":42,"url":"https://a.example/"}`, `{"status":200}`, `{"status":200,"url":"https://a.example/","body":"%%"}`} {
		if _, err := deviceapi.DecodeWebFetch([]byte(bad), 10); !errors.Is(err, deviceapi.ErrProtocol) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	got, err := deviceapi.DecodeWebFetch([]byte(`{"status":200,"url":"https://a.example/","headers":{"x":"`+strings.Repeat("v", 9000)+`"},"body":"aGVsbG8="}`), 4)
	if err != nil || string(got.Body) != "hell" || !got.Truncated || len(got.Headers["x"]) > 4096 {
		t.Fatalf("%+v %v", got, err)
	}
}
