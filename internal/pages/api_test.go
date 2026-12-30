package pages_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/contracts/phone"

	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/pages"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/views"
)

func TestOnlyTheOwnersSessionPresses(t *testing.T) {
	e := apitest.New(t)
	now := func() time.Time { return time.Unix(1_800_000_000, 0) }
	f := &fakes{}
	s := pages.New(pages.Deps{Q: e.Store.Q, Views: views.New(views.Deps{Q: e.Store.Q, Now: now}), Skills: noSkills{}, Chats: chats{f}, Now: now})
	s.SetRunner(f)
	pages.Register(e.API, s)
	tree := `{"title":"T","blocks":[{"type":"button","label":"Go","action":"shop#sync"},{"type":"ask","label":"Ask"}]}`
	if err := e.Store.Q.PutRenderedView(t.Context(), db.PutRenderedViewParams{Skill: "shop", Name: "page_a", Kind: "page", Tree: tree, RenderedAt: 1}); err != nil {
		t.Fatal(err)
	}
	e.Start()
	e.Owner()
	p, err := s.Get(t.Context(), "shop", "page_a", "")
	if err != nil {
		t.Fatal(err)
	}
	do := func(what string, i, n int) int {
		body := `{"action":"` + p.Page.Blocks[i].Tap + `","key":"` + strings.Repeat(string(what[0]), 16+n) + `"`
		if what == "ask" {
			body += `,"text":"Which?"`
		}
		c, _ := e.Do(http.MethodPost, "/api/v1/pages/shop/page_a/"+what, body+`}`)
		return c
	}
	for i, what := range []string{"tap", "ask"} {
		if c := do(what, i, 0); c != http.StatusOK {
			t.Fatalf("the owner's %s: %d", what, c)
		}
	}
	for _, mode := range []string{auth.ModeDev, auth.ModeLite} {
		_, tok, _, err := e.Auth.CreateOwnerToken(t.Context(), "agent "+mode, []string{"data.read", "data.write"}, time.Hour, mode)
		if err != nil {
			t.Fatal(err)
		}
		e.Token = tok
		for i, what := range []string{"tap", "ask"} {
			if c := do(what, i, 1); c != http.StatusForbidden {
				t.Errorf("a token's %s: %d", what, c)
			}
		}
		if c, _ := e.Do(http.MethodPut, "/api/v1/skills/shop/settings", `{"values":{}}`); c == http.StatusOK {
			t.Error("a token changed the settings")
		}
	}
	e.Token = ""
	if c := do("tap", 0, 2); c != http.StatusUnauthorized {
		t.Error(c)
	}
	if len(f.runs) != 1 || len(f.chats) != 1 {
		t.Fatalf("%v %v", f.runs, f.chats)
	}
}

func TestAPageDoesNotGiveAwayAHiddenValue(t *testing.T) {
	code := regexp.MustCompile(`\b[0-9]{8}\b`)
	hide := func(b []byte) []byte { return code.ReplaceAll(b, []byte("[secret]")) }
	read := func(value string) (token, owner string) {
		t.Helper()
		e := apitest.New(t)
		now := func() time.Time { return time.Unix(1_800_000_000, 0) }
		f := &fakes{}
		s := pages.New(pages.Deps{Q: e.Store.Q, Views: views.New(views.Deps{Q: e.Store.Q, Now: now}), Skills: noSkills{}, Chats: chats{f}, Now: now})
		s.SetRunner(f)
		pages.Register(e.API, s)
		e.API.Hide(hide)
		tree := `{"title":"T","blocks":[{"type":"text","text":"Code ` + value + `"},{"type":"tabs","tabs":[{"label":"A","blocks":[{"type":"button","label":"Go","action":"shop#sync"},{"type":"ask","label":"Ask"}]}]},
			{"type":"grid","id":"g","items":[{"id":"1","title":"One","button":{"label":"Take","action":"shop#sync"}}]},
			{"type":"widget","widget":{"version":1,"id":"w","title":"W","size":"s","face":{"title":"W","buttons":[{"label":"Inbox","action":"open:/inbox"}]},"blocks":[]}}]}`
		if err := e.Store.Q.PutRenderedView(t.Context(), db.PutRenderedViewParams{Skill: "shop", Name: "page_a", Kind: "page", Tree: tree, RenderedAt: 1}); err != nil {
			t.Fatal(err)
		}
		e.Start()
		e.Owner()
		p, err := s.Get(t.Context(), "shop", "page_a", "")
		if err != nil || p.Page == nil {
			t.Fatal(err, p.Error)
		}
		go1 := p.Page.Blocks[1].Tabs[0].Blocks[0].Tap
		if c, b := e.Do(http.MethodPost, "/api/v1/pages/shop/page_a/tap", `{"action":"`+go1+`","key":"0123456789abcdef"}`); c != http.StatusOK {
			t.Fatal(c, b)
		}
		_, owner = e.Do(http.MethodGet, "/api/v1/pages/shop/page_a", "")
		_, tok, _, err := e.Auth.CreateOwnerToken(t.Context(), "agent", []string{"data.read"}, time.Hour, auth.ModeDev)
		if err != nil {
			t.Fatal(err)
		}
		e.Token = tok
		_, token = e.Do(http.MethodGet, "/api/v1/pages/shop/page_a", "")
		box, err := toolbox.Default(toolbox.Deps{Devices: fake.New(), Pages: s})
		if err != nil {
			t.Fatal(err)
		}
		agent := toolbox.Caller{Kind: "agent", ID: "agent", Can: func(string) bool { return true }}
		seen := []string{token}
		for _, c := range []toolbox.Caller{agent, {Kind: "owner", ID: "owner"}} {
			res, err := box.Call(t.Context(), c, toolbox.PageShow, []byte(`{"skill":"shop","page":"page_a"}`))
			if err != nil {
				t.Fatal(err)
			}
			seen = append(seen, string(hide([]byte(res.Text))))
			if c.Kind == "agent" {
				seen = append(seen, string(hide(readAt.ReplaceAll(res.Card.Data, nil))))
			} else if !strings.Contains(string(res.Card.Data), go1) {
				t.Error("the owner cannot press in the card")
			}
		}
		return strings.Join(seen, "\n"), owner
	}
	a, ownA := read("48213977")
	b, ownB := read("10293847")
	if !strings.Contains(a, "[secret]") || a != b {
		t.Errorf("two hidden values can be told apart:\n%s\n%s", a, b)
	}
	if ownA == ownB || strings.Contains(ownA, "hidden1") {
		t.Error("the owner's ids are gone")
	}
	var shown pages.PageShown
	first, _, _ := strings.Cut(a, "\n")
	if err := json.NewDecoder(strings.NewReader(first)).Decode(&shown); err != nil {
		t.Fatal(err)
	}
	if id := shown.Page.Blocks[1].Tabs[0].Blocks[0].Tap; id == "" || shown.Pressed[id].Status == "" || shown.Page.Blocks[3].Taps["face.buttons.0"] == "" || shown.Page.Blocks[2].Items[0].Button.Tap == id {
		t.Errorf("a press lost its place: %+v", shown)
	}
}

var readAt = regexp.MustCompile(`"readAt":[0-9]+`)

type noSkills struct{}

func (noSkills) Get(context.Context, string) (skills.Skill, error) {
	return skills.Skill{}, skills.ErrNotFound
}

func TestTheCaptureEndpoint(t *testing.T) {
	e := apitest.New(t)
	now := func() time.Time { return time.Unix(1_800_000_000, 0) }
	f := &fakes{}
	pics, err := assets.New(t.TempDir(), e.Store.Q, now)
	if err != nil {
		t.Fatal(err)
	}
	s := pages.New(pages.Deps{Q: e.Store.Q, Views: views.New(views.Deps{Q: e.Store.Q, Now: now}), Skills: noSkills{}, Chats: chats{f}, Now: now, Pictures: pics, Scan: (&fakeScan{}).scan})
	s.SetRunner(f)
	pages.Register(e.API, s)
	tree := `{"title":"T","blocks":[{"type":"capture","mode":"document","action":"shop#sync"}]}`
	if err := e.Store.Q.PutRenderedView(t.Context(), db.PutRenderedViewParams{Skill: "shop", Name: "page_a", Kind: "page", Tree: tree, RenderedAt: 1}); err != nil {
		t.Fatal(err)
	}
	e.Start()
	owner := e.Owner()
	p, err := s.Get(t.Context(), "shop", "page_a", "")
	if err != nil {
		t.Fatal(err)
	}
	tap, n := p.Page.Blocks[0].Tap, 0
	send := func(token, kind string, body []byte) (int, string) {
		t.Helper()
		n++
		q := url.Values{"action": {tap}, "key": {strings.Repeat("k", 15+n)}}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, e.Server.URL+"/api/v1/pages/shop/page_a/capture?"+q.Encode(), bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", kind)
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := e.Server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	pic := pngBytes(t)
	if c, body := send(owner, "application/octet-stream", pic); c != http.StatusOK || !strings.Contains(body, `"started"`) {
		t.Fatalf("the owner's picture: %d %s", c, body)
	}
	_, tok, _, err := e.Auth.CreateOwnerToken(t.Context(), "agent", []string{"data.read", "data.write"}, time.Hour, auth.ModeDev)
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := send(tok, "application/octet-stream", pic); c != http.StatusForbidden {
		t.Errorf("a token's picture: %d", c)
	}
	if c, body := send(owner, "application/json", []byte(`{"picture":"x"}`)); c == http.StatusOK && !strings.Contains(body, `"reason":"picture"`) {
		t.Errorf("a JSON body was taken for a picture: %s", body)
	}
	if c, _ := send(owner, "application/octet-stream", make([]byte, assets.MaxBytes+1)); c != http.StatusRequestEntityTooLarge {
		t.Errorf("a body over the limit: %d", c)
	}
	if len(f.runs) != 1 {
		t.Fatalf("%+v", f.runs)
	}
	e.Token = tok
	for target, want := range map[string]int{
		"open:/wallet":          http.StatusOK,
		"https://example.com":   http.StatusUnprocessableEntity,
		"open:page:shop/page_a": http.StatusOK,
		"open:page:shop/b":      http.StatusNotFound,
	} {
		c, body := e.Do(http.MethodGet, "/api/v1/open/resolve?t="+url.QueryEscape(target), "")
		if c != want || strings.Contains(body, "example.com") {
			t.Errorf("%s: %d %s", target, c, body)
		}
		if _, err := phone.DecodeResolved([]byte(body)); c == http.StatusOK && err != nil {
			t.Errorf("%s: the phone contract refuses %s: %v", target, body, err)
		}
	}
	e.Token = ""
	if c, _ := e.Do(http.MethodGet, "/api/v1/open/resolve?t=open:/wallet", ""); c != http.StatusUnauthorized {
		t.Errorf("resolve without a session: %d", c)
	}
}
