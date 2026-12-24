package widgets_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/contracts/phone"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgetimage"
	"github.com/popcan-app/popcan/internal/widgets"
)

const pictureOfDocs = "/api/v1/widgets/docs/render.png?platform=android&size=s"

func pictureService(t *testing.T) (*widgets.Service, *apitest.Env) {
	t.Helper()
	svc, e := phoneService(t)
	svc.SetPictures(widgetimage.New(nil), e.Auth)
	widgets.Register(e.API, svc)
	return svc, e
}

func ask(t *testing.T, e *apitest.Env, method, path string, header map[string]string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, e.Server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := e.Server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, b
}

func bearer(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

func makeKey(t *testing.T, e *apitest.Env, id string) string {
	t.Helper()
	res, b := ask(t, e, http.MethodPost, "/api/v1/widgets/"+id+"/key", bearer(e.Token))
	var out widgets.WidgetKeyOut
	if err := json.Unmarshal(b, &out); err != nil || res.StatusCode != http.StatusOK || !out.Exists || !strings.HasPrefix(out.Key, auth.WidgetPrefix) {
		t.Fatalf("%d %v %+v", res.StatusCode, err, out.Exists)
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Error("the answer with the key may be cached")
	}
	return out.Key
}

func sizeOf(t *testing.T, b []byte) image.Point {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return img.Bounds().Size()
}

func TestAWidgetAsAPicture(t *testing.T) {
	svc, e := pictureService(t)
	e.Start()
	owner := bearer(e.Owner())
	res, b := ask(t, e, http.MethodGet, pictureOfDocs, owner)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("%d %s", res.StatusCode, b)
	}
	s, err := svc.Render(t.Context(), "docs", "android", "s")
	if err != nil {
		t.Fatal(err)
	}
	if got := sizeOf(t, b); got != image.Pt(2*s.Frame.W, 2*s.Frame.H) {
		t.Errorf("%v for a frame of %+v", got, s.Frame)
	}
	for k, want := range map[string]string{
		"Content-Type": "image/png", "Cache-Control": "private, no-cache", "Referrer-Policy": "no-referrer", "Vary": "Authorization, Cookie",
		"X-Content-Type-Options": "nosniff", "Content-Security-Policy": "default-src 'none'; sandbox", "Cross-Origin-Resource-Policy": "same-origin",
	} {
		if got := res.Header.Get(k); got != want {
			t.Errorf("%s: %q", k, got)
		}
	}
	tag := res.Header.Get("ETag")
	again := map[string]string{"Authorization": owner["Authorization"], "If-None-Match": `"other", W/` + tag}
	if res, b := ask(t, e, http.MethodGet, pictureOfDocs, again); res.StatusCode != http.StatusNotModified || len(b) != 0 || res.Header.Get("ETag") != tag {
		t.Errorf("the same picture: %d, %d bytes", res.StatusCode, len(b))
	}
	for _, more := range []string{"&theme=dark", "&scale=3"} {
		if res, _ := ask(t, e, http.MethodGet, pictureOfDocs+more, again); res.StatusCode != http.StatusOK || res.Header.Get("ETag") == tag {
			t.Errorf("%s: %d", more, res.StatusCode)
		}
	}
	if _, err := svc.Update(t.Context(), "skill:docs", "docs", &widgetdef.Face{Title: "Changed"}, nil); err != nil {
		t.Fatal(err)
	}
	if res, _ := ask(t, e, http.MethodGet, pictureOfDocs, again); res.StatusCode != http.StatusOK || res.Header.Get("ETag") == tag {
		t.Errorf("a changed widget: %d", res.StatusCode)
	}
	for path, want := range map[string]int{
		"docs/render.png?platform=web&size=s":               http.StatusUnprocessableEntity,
		"docs/render.png?platform=ios":                      http.StatusUnprocessableEntity,
		"docs/render.png?platform=ios&size=w":               http.StatusUnprocessableEntity,
		"docs/render.png?platform=ios&size=s&scale=5":       http.StatusUnprocessableEntity,
		"docs/render.png?platform=ios&size=s&scale=0":       http.StatusUnprocessableEntity,
		"docs/render.png?platform=ios&size=s&theme=sepia":   http.StatusUnprocessableEntity,
		"nope/render.png?platform=ios&size=s":               http.StatusNotFound,
		"docs/render.png?platform=ios&size=l&scale=4&x=yes": http.StatusOK,
	} {
		if res, _ := ask(t, e, http.MethodGet, "/api/v1/widgets/"+path, owner); res.StatusCode != want {
			t.Errorf("%s: %d", path, res.StatusCode)
		}
	}
}

func TestAPictureShowsNoValueTheCallerMayNotRead(t *testing.T) {
	_, e := pictureService(t)
	e.API.Hide(func(b []byte) []byte { return bytes.ReplaceAll(b, []byte("Scanned"), []byte("[secret]")) })
	e.Start()
	e.Owner()
	own, _ := ask(t, e, http.MethodGet, pictureOfDocs, bearer(e.Token))
	key := makeKey(t, e, "docs")
	masked, b := ask(t, e, http.MethodGet, pictureOfDocs, bearer(key))
	if masked.StatusCode != http.StatusOK || masked.Header.Get("ETag") == own.Header.Get("ETag") {
		t.Fatalf("%d: the key got the owner's picture", masked.StatusCode)
	}
	sizeOf(t, b)
}

func TestAWidgetKeyOpensOnlyItsOwnWidget(t *testing.T) {
	svc, e := pictureService(t)
	if _, err := svc.Define(t.Context(), "skill:docs", "other", def(t, `{"title":"Other","face":{"title":"Other"}}`)); err != nil {
		t.Fatal(err)
	}
	var logged bytes.Buffer
	e.API.SetLogger(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	e.Start()
	e.Owner()
	key := makeKey(t, e, "docs")
	const render = "/api/v1/widgets/docs/render?platform=ios&size=s"
	for _, c := range []struct {
		method, path string
		header       map[string]string
		want         int
	}{
		{http.MethodGet, pictureOfDocs, bearer(key), http.StatusOK},
		{http.MethodGet, pictureOfDocs + "&key=" + key, nil, http.StatusOK},
		{http.MethodGet, render, bearer(key), http.StatusOK},
		{http.MethodGet, render + "&key=" + key, nil, http.StatusOK},
		{http.MethodGet, pictureOfDocs, nil, http.StatusUnauthorized},
		{http.MethodGet, pictureOfDocs + "&key=" + auth.WidgetPrefix + "x", nil, http.StatusUnauthorized},
		{http.MethodGet, pictureOfDocs + "&key=" + e.Token, nil, http.StatusUnauthorized},
		{http.MethodGet, strings.Replace(pictureOfDocs, "docs", "other", 1) + "&key=" + key, nil, http.StatusUnauthorized},
		{http.MethodGet, strings.Replace(render, "docs", "other", 1), bearer(key), http.StatusUnauthorized},
		{http.MethodGet, strings.Replace(render, "docs", "nope", 1), bearer(key), http.StatusUnauthorized},
		{http.MethodGet, "/api/v1/widgets", bearer(key), http.StatusUnauthorized},
		{http.MethodGet, "/api/v1/widgets/events", bearer(key), http.StatusUnauthorized},
		{http.MethodPost, "/api/v1/widgets/docs/tap", bearer(key), http.StatusUnauthorized},
		{http.MethodGet, "/api/v1/widgets/docs/key", bearer(key), http.StatusUnauthorized},
		{http.MethodPost, "/api/v1/widgets/docs/key?key=" + key, nil, http.StatusUnauthorized},
		{http.MethodDelete, "/api/v1/widgets/docs/key", bearer(key), http.StatusUnauthorized},
	} {
		if res, b := ask(t, e, c.method, c.path, c.header); res.StatusCode != c.want {
			t.Errorf("%s %s: %d %.200s", c.method, strings.ReplaceAll(c.path, key, "KEY"), res.StatusCode, b)
		}
	}
	res, b := ask(t, e, http.MethodGet, "/api/v1/widgets/docs/key", bearer(e.Token))
	if res.StatusCode != http.StatusOK || strings.Contains(string(b), key) || !strings.Contains(string(b), `"exists":true`) || !strings.Contains(string(b), "lastUsed") {
		t.Errorf("%d %s", res.StatusCode, b)
	}
	if strings.Contains(logged.String(), key) {
		t.Error("the key is in the log")
	}
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "agent", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		if res, _ := ask(t, e, m, "/api/v1/widgets/docs/key", bearer(tok)); res.StatusCode != http.StatusForbidden {
			t.Errorf("%s by a token: %d", m, res.StatusCode)
		}
	}
	if res, _ := ask(t, e, http.MethodPost, "/api/v1/widgets/nope/key", bearer(e.Token)); res.StatusCode != http.StatusNotFound {
		t.Errorf("a key for no widget: %d", res.StatusCode)
	}
	if res, _ := ask(t, e, http.MethodDelete, "/api/v1/widgets/docs/key", bearer(e.Token)); res.StatusCode >= 300 {
		t.Fatal(res.StatusCode)
	}
	if res, _ := ask(t, e, http.MethodGet, pictureOfDocs, bearer(key)); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("a revoked key: %d", res.StatusCode)
	}
	key = makeKey(t, e, "docs")
	w, err := svc.Get(t.Context(), "docs")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetLayout(t.Context(), "docs", widgets.Layout{Size: w.Size, Tone: w.Tone, Position: w.Position, Hidden: true}); err != nil {
		t.Fatal(err)
	}
	if res, _ := ask(t, e, http.MethodGet, pictureOfDocs, bearer(key)); res.StatusCode != http.StatusNotFound {
		t.Errorf("a removed widget: %d", res.StatusCode)
	}
	if err := svc.Remove(t.Context(), "skill:docs", "docs"); err != nil {
		t.Fatal(err)
	}
	if res, _ := ask(t, e, http.MethodGet, pictureOfDocs, bearer(key)); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("the key of a deleted widget: %d", res.StatusCode)
	}
}

func TestAWidgetKeyIsPaced(t *testing.T) {
	_, e := pictureService(t)
	e.Start()
	e.Owner()
	key := makeKey(t, e, "docs")
	for i := range 30 {
		if res, b := ask(t, e, http.MethodGet, pictureOfDocs, bearer(key)); res.StatusCode != http.StatusOK {
			t.Fatalf("request %d: %d %s", i, res.StatusCode, b)
		}
	}
	res, _ := ask(t, e, http.MethodGet, pictureOfDocs, bearer(key))
	if res.StatusCode != http.StatusTooManyRequests || res.Header.Get("Retry-After") != "2" {
		t.Errorf("%d, Retry-After %q", res.StatusCode, res.Header.Get("Retry-After"))
	}
	if res, _ := ask(t, e, http.MethodGet, pictureOfDocs, bearer(e.Token)); res.StatusCode != http.StatusOK {
		t.Errorf("the owner waits for the key: %d", res.StatusCode)
	}
}

func TestAPhoneLearnsOfAChangeWithoutAPush(t *testing.T) {
	b := newBench(t)
	if err := b.publish(map[string]string{"s": smallDef}); err != nil {
		t.Fatal(err)
	}
	e := b.env
	widgets.Register(e.API, b.svc)
	e.Start()
	session := bearer(e.Owner())
	const path = "/api/v1/widgets/glasses/render?platform=android&size=s"
	res, body := ask(t, e, http.MethodGet, path, session)
	if _, err := phone.Decode(body); err != nil || res.Header.Get("ETag") == "" {
		t.Fatal(res.StatusCode, err)
	}
	session["If-None-Match"] = res.Header.Get("ETag")
	if res, body := ask(t, e, http.MethodGet, path, session); res.StatusCode != http.StatusNotModified || len(body) != 0 {
		t.Fatalf("nothing changed: %d %s", res.StatusCode, body)
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, e.Server.URL+"/api/v1/widgets/events", nil)
	req.Header.Set("Authorization", session["Authorization"])
	stream, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	if stream.StatusCode != http.StatusOK {
		t.Fatalf("an owner's session does not hear the stream: %d", stream.StatusCode)
	}
	heard := make(chan struct{})
	go func() {
		defer close(heard)
		var got []byte
		buf := make([]byte, 256)
		for !bytes.Contains(got, []byte("event: changed")) {
			n, err := stream.Body.Read(buf)
			if err != nil {
				return
			}
			got = append(got, buf[:n]...)
		}
	}()
	if err := b.publish(map[string]string{"s": strings.Replace(smallDef, `"title":"`, `"title":"New `, 1)}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-heard:
	case <-time.After(10 * time.Second):
		t.Fatal("no event")
	}
	if res, _ := ask(t, e, http.MethodGet, path, session); res.StatusCode != http.StatusOK || res.Header.Get("ETag") == session["If-None-Match"] {
		t.Fatalf("after a change: %d", res.StatusCode)
	}
}
