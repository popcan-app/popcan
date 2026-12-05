package deviceapi_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func webClient(t *testing.T) (*deviceapi.Client, *deviceapitest.Server) {
	t.Helper()
	srv := deviceapitest.New(deviceapitest.Default())
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c, srv
}

func params(c *deviceapitest.Call) map[string]any {
	var m map[string]any
	_ = json.Unmarshal(c.Params, &m)
	return m
}

func TestWebMethods(t *testing.T) {
	c, srv := webClient(t)
	ctx := t.Context()
	var got []map[string]any
	srv.Handle("web.pages", func(call *deviceapitest.Call) (any, error) {
		got = append(got, params(call))
		return map[string]any{"pages": []map[string]any{
			{"page": "chrome_devtools_remote/AB12", "kind": "chromium", "browser": "chrome_devtools_remote", "title": "Shop", "url": "https://shop.example.com/", "display": 0, "visible": true},
			{"page": "bad id with spaces", "kind": "chromium"},
		}, "unreachable": []string{"webview_devtools_remote_99"}, "webviews": "debuggable"}, nil
	})
	d := 0
	pages, err := c.WebPages(ctx, &d)
	if err != nil || len(pages.Pages) != 1 || pages.Pages[0].Title != "Shop" || *pages.Pages[0].Display != 0 || len(pages.Unreachable) != 1 {
		t.Fatal(err, pages)
	}
	if got[0]["display"] != float64(0) {
		t.Fatal(got)
	}

	srv.Handle("web.snapshot", func(call *deviceapitest.Call) (any, error) {
		got = append(got, params(call))
		return map[string]any{"page": "chrome_devtools_remote/AB12", "url": "https://shop.example.com/", "title": "Shop", "format": "markdown", "content": "# Shop\n", "bytes": 7}, nil
	})
	main := false
	s, err := c.WebSnapshot(ctx, deviceapi.WebSnapshotRequest{Page: "chrome_devtools_remote/AB12", Format: "markdown", Main: &main, MaxBytes: 1 << 30})
	if err != nil || s.Content != "# Shop\n" || s.Truncated {
		t.Fatal(err, s)
	}
	last := got[len(got)-1]
	if last["format"] != "markdown" || last["main"] != false || last["maxBytes"] != float64(deviceapi.MaxWebBytes) {
		t.Fatal(last)
	}

	srv.Handle("web.links", func(call *deviceapitest.Call) (any, error) {
		got = append(got, params(call))
		return map[string]any{"page": "p/1", "format": "links", "links": []map[string]any{{"url": "https://a.example.com/", "text": "A", "visible": true}}}, nil
	})
	l, err := c.WebLinks(ctx, "p/1", 10)
	if err != nil || len(l.Links) != 1 || l.Links[0].URL != "https://a.example.com/" {
		t.Fatal(err, l)
	}
	if last := got[len(got)-1]; last["format"] != nil || last["max"] != float64(10) {
		t.Fatal(last)
	}

	srv.Handle("web.images", func(*deviceapitest.Call) (any, error) {
		return map[string]any{"format": "images", "images": []map[string]any{{"url": "https://cdn.example.com/a.png", "alt": "A", "visible": true}}}, nil
	})
	im, err := c.WebImages(ctx, "p/1", 0)
	if err != nil || len(im.Images) != 1 || im.Images[0].Alt != "A" {
		t.Fatal(err, im)
	}

	srv.Handle("web.forms", func(*deviceapitest.Call) (any, error) {
		return map[string]any{"forms": []map[string]any{{"action": "https://shop.example.com/login", "method": "post", "fields": []map[string]any{
			{"tag": "input", "type": "password", "name": "pw", "value": "hunter2", "valueOmitted": true, "visible": true},
			{"tag": "select", "name": "size", "options": []map[string]any{{"value": "s", "text": "Small", "selected": true}}, "visible": true},
		}}}}, nil
	})
	f, err := c.WebForms(ctx, "p/1", 0)
	if err != nil || len(f.Forms) != 1 || len(f.Forms[0].Fields) != 2 || f.Forms[0].Fields[0].Value != "" || f.Forms[0].Fields[1].Options[0].Text != "Small" {
		t.Fatal(err, f)
	}

	srv.Handle("web.navigate", func(call *deviceapitest.Call) (any, error) {
		got = append(got, params(call))
		return map[string]any{"page": "p/1", "url": "https://shop.example.com/b", "loaded": true}, nil
	})
	n, err := c.WebNavigate(ctx, "p/1", "https://shop.example.com/b", true)
	if err != nil || !n.Loaded {
		t.Fatal(err, n)
	}
	if slices.Contains(srv.Calls(), "web.eval") || slices.Contains(srv.Calls(), "web.eval.enable") {
		t.Fatal("eval called")
	}
}

func TestWebRejectsBadRequests(t *testing.T) {
	c, srv := webClient(t)
	ctx := t.Context()
	cases := []func() error{
		func() error {
			_, err := c.WebSnapshot(ctx, deviceapi.WebSnapshotRequest{Page: "p/1", Format: "html"})
			return err
		},
		func() error {
			_, err := c.WebSnapshot(ctx, deviceapi.WebSnapshotRequest{Page: "p 1", Format: "markdown"})
			return err
		},
		func() error { _, err := c.WebLinks(ctx, "", 0); return err },
		func() error { _, err := c.WebForms(ctx, strings.Repeat("a", 300), 0); return err },
		func() error { _, err := c.WebNavigate(ctx, "p/1", "", true); return err },
		func() error {
			_, err := c.WebNavigate(ctx, "p/1", "https://a.example.com/\r\nHost: x", true)
			return err
		},
		func() error {
			_, err := c.WebNavigate(ctx, "p/1", "https://a.example.com/"+strings.Repeat("a", 9000), true)
			return err
		},
	}
	for i, f := range cases {
		if err := f(); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Errorf("case %d: %v", i, err)
		}
	}
	if len(srv.Calls()) != 0 {
		t.Fatal("a rejected request reached the device", srv.Calls())
	}
}

func TestWebSnapshotCaps(t *testing.T) {
	big := strings.Repeat("é", 1<<20)
	raw, _ := json.Marshal(map[string]any{"page": "p/1", "title": strings.Repeat("t", 1<<16), "url": "https://a.example.com/" + strings.Repeat("u", 1<<16), "content": big})
	s, err := deviceapi.DecodeWebSnapshot(raw, 1001)
	if err != nil || len(s.Content) > 1001 || !s.Truncated || len(s.Title) > 4096 || len(s.URL) > 8192 {
		t.Fatal(err, len(s.Content), s.Truncated, len(s.Title), len(s.URL))
	}
	if !strings.HasPrefix(big, s.Content) || len(s.Content)%2 != 0 {
		t.Fatal("cut inside a rune")
	}
	links := make([]map[string]any, 3000)
	for i := range links {
		links[i] = map[string]any{"url": "https://a.example.com/", "text": "x"}
	}
	raw, _ = json.Marshal(map[string]any{"links": links})
	if s, err := deviceapi.DecodeWebSnapshot(raw, 0); err != nil || len(s.Links) != 2000 || !s.Truncated {
		t.Fatal(err, len(s.Links))
	}
	for _, bad := range []string{`[]`, `{"content":5}`, `nope`, `{"links":{}}`} {
		if _, err := deviceapi.DecodeWebSnapshot([]byte(bad), 0); !errors.Is(err, deviceapi.ErrProtocol) {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

func TestWebFormsCaps(t *testing.T) {
	fields := make([]map[string]any, 600)
	for i := range fields {
		fields[i] = map[string]any{"tag": "input", "label": strings.Repeat("l", 10000)}
	}
	raw, _ := json.Marshal(map[string]any{"forms": []map[string]any{{"fields": fields}}})
	f, err := deviceapi.DecodeWebForms(raw)
	if err != nil || len(f.Forms[0].Fields) != 500 || !f.Truncated || len(f.Forms[0].Fields[0].Label) > 4096 {
		t.Fatal(err, f.Truncated)
	}
}

func TestLogsRead(t *testing.T) {
	c, srv := webClient(t)
	var p map[string]any
	srv.Handle("logs.read", func(call *deviceapitest.Call) (any, error) {
		p = params(call)
		return map[string]any{"entries": []map[string]any{
			{"time": 1733389203512, "pid": 4211, "level": "I", "tag": "chromium", "message": "loaded", "buffer": "main"},
			{"time": 1733389203513, "pid": 4211, "level": "X", "tag": strings.Repeat("t", 500), "message": strings.Repeat("m", 10000), "buffer": "nope"},
		}, "truncated": false}, nil
	})
	l, err := c.LogsRead(t.Context(), deviceapi.LogQuery{Package: "com.example.notes", Level: "I", Tags: []string{"chromium"}})
	if err != nil || len(l.Entries) != 2 || l.Entries[1].Level != "?" || l.Entries[1].Buffer != "" || len(l.Entries[1].Tag) > 128 || len(l.Entries[1].Message) > 4096 {
		t.Fatal(err, l.Entries)
	}
	if p["max"] != float64(deviceapi.DefaultLogLimit) || p["package"] != "com.example.notes" {
		t.Fatal(p)
	}
	n := len(srv.Calls())
	for _, q := range []deviceapi.LogQuery{
		{Level: "trace"},
		{Max: 5001},
		{Since: -1},
		{Buffers: []string{"events"}},
		{Tags: []string{""}},
		{Tags: make([]string, 33)},
		{Package: "a\nb"},
	} {
		if _, err := c.LogsRead(t.Context(), q); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Errorf("%+v: %v", q, err)
		}
	}
	if len(srv.Calls()) != n {
		t.Fatal("a rejected query reached the device")
	}
}

func TestDecodeLogsKeepsNewest(t *testing.T) {
	entries := make([]map[string]any, 10)
	for i := range entries {
		entries[i] = map[string]any{"time": i, "level": "I"}
	}
	raw, _ := json.Marshal(map[string]any{"entries": entries})
	l, err := deviceapi.DecodeLogs(raw, 3)
	if err != nil || len(l.Entries) != 3 || l.Entries[0].Time != 7 || !l.Truncated {
		t.Fatal(err, l)
	}
}
