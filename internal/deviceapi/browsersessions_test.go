package deviceapi_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestBrowserSessions(t *testing.T) {
	c, srv := webClient(t)
	srv.Handle("browser.sessions.list", func(*deviceapitest.Call) (any, error) {
		return []map[string]any{
			{"name": "display_0", "bytes": 10, "sites": []string{".shop.example", "a b", "", strings.Repeat("x", 300)}, "pages": []map[string]any{{"id": "p1", "url": "https://shop.example/", "title": "Shop", "display": 0}}},
			{"name": "work", "bytes": -4},
			{"name": "work"},
			{"name": "../x"},
		}, nil
	})
	l, err := c.BrowserSessions(t.Context())
	if err != nil || len(l) != 2 || l[0].Name != "" || !slices.Equal(l[0].Sites, []string{"shop.example"}) || len(l[0].Pages) != 1 || l[1].Name != "work" || l[1].Bytes != 0 {
		t.Fatalf("%+v %v", l, err)
	}
	var removed, cleared map[string]any
	srv.Handle("browser.sessions.remove", func(call *deviceapitest.Call) (any, error) {
		removed = params(call)
		return []string{"work"}, nil
	})
	srv.Handle("browser.sessions.clear", func(call *deviceapitest.Call) (any, error) {
		cleared = params(call)
		return nil, nil
	})
	if gone, err := c.RemoveBrowserSessions(t.Context(), []string{"work"}); err != nil || !slices.Equal(gone, []string{"work"}) || len(removed["names"].([]any)) != 1 {
		t.Fatalf("%v %v %v", gone, removed, err)
	}
	if err := c.ClearBrowserSession(t.Context(), "", "shop.example"); err != nil || cleared["name"] != "" || cleared["site"] != "shop.example" {
		t.Fatalf("%v %v", cleared, err)
	}
	calls := len(srv.Calls())
	for _, bad := range [][]string{nil, {""}, {"display_0"}, {"../x"}, {"work", ""}} {
		if _, err := c.RemoveBrowserSessions(t.Context(), bad); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Errorf("remove %q: %v", bad, err)
		}
	}
	for _, bad := range [][2]string{{"../x", ""}, {"work", "a/b"}, {"work", "a\nb"}} {
		if err := c.ClearBrowserSession(t.Context(), bad[0], bad[1]); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Errorf("clear %q: %v", bad, err)
		}
	}
	if len(srv.Calls()) != calls {
		t.Fatal("a rejected request reached the phone")
	}
}

func FuzzDecodeBrowserSessions(f *testing.F) {
	for _, s := range []string{`[{"name":"","bytes":1,"sites":["a.example"],"pages":[{"id":"x"}]}]`, `[]`, `null`, `[{"name":"display_0"}]`, `{}`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		l, err := deviceapi.DecodeBrowserSessions(raw)
		if err == nil && len(l) > deviceapi.MaxBrowserSessions {
			t.Fatal("cap")
		}
		for _, s := range l {
			if s.Name != "" && !deviceapi.ValidBrowserSession(s.Name) {
				t.Fatalf("name %q", s.Name)
			}
		}
	})
}
