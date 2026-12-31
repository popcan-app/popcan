package serverapps_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

const bareApp = `name: notes
services:
  web:
    image: example.org/notes:1@sha256:1111111111111111111111111111111111111111111111111111111111111111
    environment: {KEY: $web_key}
  feeds:
    profiles: [feeds]
    image: example.org/feeds:1@sha256:2222222222222222222222222222222222222222222222222222222222222222
    environment: {KEY: $feeds_key}
x-popcan:
  version: 1
  first: none
  web: {service: web, port: 80, title: Notes}
  pages:
    feeds: {port: 81, title: Feeds, host: reader}
  parts:
    feeds: {name: Feeds, text: Reads feeds.}
  secrets:
    web_key: {ask: The key of notes}
    feeds_key: {ask: The key of feeds}
x-popcan-pack:
  title: Notes
  setup:
    settings:
      - name: folder
        says: The folder Books
        heads: {X-Key: "{web_key}"}
        do: [{path: /folders, body: '{"key":"{web_key}"}', status: 201}]
        check: {path: /folders, has: ['books']}
      - name: source
        says: The first feed
        at: feeds
        with: [feeds]
        heads: {X-Key: "{feeds_key}"}
        do: [{path: /feeds, form: {key: "{feeds_key}"}, status: 201}]
        check: {path: /feeds, has: ['one']}
`

const (
	webKey   = `we"b\key&1`
	feedsKey = "feeds key=2&x"
)

// bare is one program without accounts that wants its key.
type bare struct {
	mu         sync.Mutex
	key, has   string
	made, sick bool
	late       int
	asked      []string
	origin     string
}

func (b *bare) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	b.asked = append(b.asked, r.Method+" "+r.Host+r.URL.Path+" "+string(body))
	switch {
	case b.late > 0:
		b.late--
		w.WriteHeader(http.StatusServiceUnavailable)
	case r.URL.Path == "/":
		w.WriteHeader(http.StatusNotFound)
	case r.Header.Get("X-Key") != b.key:
		w.WriteHeader(http.StatusUnauthorized)
	case b.sick:
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, "no "+b.key)
	case r.Method == http.MethodPost:
		b.made, b.origin = true, r.Header.Get("Origin")
		w.WriteHeader(http.StatusCreated)
	case b.made:
		_, _ = io.WriteString(w, b.has)
	}
}

func (b *bare) posts() (out []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(b.asked), func(s string) bool { return !strings.HasPrefix(s, "POST ") })
}

func bareRig(t *testing.T, web, feeds *bare) (*rig, *bytes.Buffer) {
	t.Helper()
	r, log := newRig(t), &bytes.Buffer{}
	at := map[string]string{}
	for name, h := range map[string]http.Handler{"web:80": web, "feeds:81": feeds} {
		page := httptest.NewServer(h)
		t.Cleanup(page.Close)
		at[name] = page.Listener.Addr().String()
	}
	r.dial = func(ctx context.Context, _, service string, port int) (net.Conn, error) {
		to := at[service+map[int]string{80: ":80", 81: ":81"}[port]]
		if to == "" {
			return nil, errors.New("another page")
		}
		var d net.Dialer
		return d.DialContext(ctx, "tcp", to)
	}
	r.packs, r.address, r.log, r.unfollowed = checkedApp(bareApp, func(a *shelf.App) {}), demoAt, log, true
	r.pageAddress = map[string]string{"notes/feeds": "http://localhost:8109"}
	r.packs[0].Test = shelf.Test{}
	r.server()
	r.serve()
	return r, log
}

func (r *rig) arrangedAt(service string) serverapps.ServerAppSettingState {
	r.t.Helper()
	is := did[*serverapps.ServerAppOneSignIn](r.t)(r.m.OneSignIn(r.t.Context(), app))
	for _, s := range is.Settings {
		if s.Name == service {
			return s.State
		}
	}
	return ""
}

func TestAnAppWithoutAccountsGetsItsSettingsWithItsKeys(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	web, feeds := &bare{key: webKey, has: "books"}, &bare{key: feedsKey, has: "one"}
	r, log := bareRig(t, web, feeds)
	c := r.keeps(serverapps.ServerAppFiles{Compose: bareApp}, owner)
	r.done(*did[serverapps.ServerAppApplied](t)(r.m.Apply(ctx, app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true, Secrets: map[string]string{"web_key": webKey}}, owner)).Job, nil)
	arrange := func() {
		t.Helper()
		if step, err := r.m.ArrangeFrom(ctx, app, serverapps.StepAccount, true); err != nil {
			t.Fatal(step, err)
		}
	}
	web.late = 2
	arrange()
	same(t, web.posts(), []string{`POST ` + strings.TrimPrefix(demoAt, "http://") + `/folders {"key":"we\"b\\key\u00261"}`})
	if len(feeds.asked) > 0 || r.arrangedAt("folder") != done {
		t.Errorf("%v %s", feeds.asked, r.arrangedAt("folder"))
	}

	f := r.get().Files
	f.Wish = map[string]bool{"feeds": true}
	c = r.keeps(f, owner)
	r.done(*did[serverapps.ServerAppApplied](t)(r.m.Apply(ctx, app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true, Secrets: map[string]string{"feeds_key": feedsKey}}, owner)).Job, nil)
	feeds.mu.Lock()
	feeds.sick = true
	feeds.mu.Unlock()
	if step, err := r.m.ArrangeFrom(ctx, app, serverapps.StepAccount, true); err == nil || step != serverapps.StepSettings || tells(err.Error()) {
		t.Errorf("%s %v", step, err)
	}
	if r.arrangedAt("source") != failed {
		t.Errorf("%s", r.arrangedAt("source"))
	}
	if tells(log.String()) || !strings.Contains(log.String(), "/feeds") {
		t.Errorf("the log: %s", log)
	}
	feeds.mu.Lock()
	feeds.sick, feeds.asked = false, nil
	feeds.mu.Unlock()
	arrange()
	same(t, feeds.posts(), []string{"POST reader/feeds key=feeds+key%3D2%26x"})
	if web.origin != demoAt || feeds.origin != "http://localhost:8109" {
		t.Errorf("a setting is not sent as from its own page: %s %s", web.origin, feeds.origin)
	}
	if len(web.posts()) != 1 || r.arrangedAt("source") != done {
		t.Errorf("what was done is done again: %v", web.posts())
	}
	if b := did[serverapps.ServerAppDetail](t)(r.m.Get(ctx, app)); b.Card != nil {
		t.Errorf("a card for an app without accounts: %+v", b.Card)
	}
}

func tells(s string) bool {
	return strings.Contains(s, `b\key`) || strings.Contains(s, `b\\key`) || strings.Contains(s, "feeds key") || strings.Contains(s, "feeds+key")
}
