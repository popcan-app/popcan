package skills_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

type askedBrowser struct {
	fake.WebContent
	asked []fetch.BrowserRequest
}

func (b *askedBrowser) Fetch(_ context.Context, req fetch.BrowserRequest) (fetch.Response, error) {
	b.asked = append(b.asked, req)
	return fetch.Response{Status: 200, URL: req.URL, Headers: map[string]string{"Content-Type": "text/plain"}, Body: "signed in", Encoding: "text"}, nil
}

const browserSkill = `import { fn, http, s } from "popcan"
export const meta = { hosts: ["shop.example.com", "evil.example.com"] }
const ask = (p: any) => http.fetch(p.url ?? "https://shop.example.com/orders", p.opts)
export const read = fn({ why: "Read", needs: ["net", "web"], params: s.any() }, ask)
export const change = fn({ why: "Change", needs: ["net", "web"], mutates: true, params: s.any() }, ask)
export const noweb = fn({ why: "Net only", needs: ["net"], params: s.any() }, ask)
`

func TestRequestsThroughTheBrowser(t *testing.T) {
	t.Parallel()
	b := &askedBrowser{}
	e := newEnvWith(t, func(d *skills.Deps) {
		d.WebContent = b
		d.HTTPPolicy = func(context.Context) fetch.Policy {
			return fetch.Policy{HTTPSOnly: true, Deny: []string{"evil.example.com"}, DenyLists: "Agent settings"}
		}
		d.Fetch = func(_ context.Context, r fetch.Request) (fetch.Response, error) {
			return fetch.Response{Status: 403, URL: r.URL, Encoding: "text"}, nil
		}
	})
	if _, err := e.svc.Save(t.Context(), "shop", scripthost.Files{"index.ts": browserSkill}, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		fn, params string
		err        error
		words      string
		want       string
		asked      int
	}{
		"read":               {fn: "read", params: `{"opts":{"via":"browser"}}`, want: `"body":"signed in"`, asked: 1},
		"post":               {fn: "read", params: `{"opts":{"via":"browser","method":"POST"}}`, err: scripthost.ErrMutates},
		"post, lower case":   {fn: "read", params: `{"opts":{"via":"browser","method":"delete"}}`, err: scripthost.ErrMutates},
		"post in a change":   {fn: "change", params: `{"opts":{"via":"browser","method":"POST","body":"a=1"}}`, want: `"status":200`, asked: 1},
		"post by the server": {fn: "read", params: `{"opts":{"method":"POST"}}`, want: `via \"browser\"`},
		"refused server":     {fn: "read", params: `{}`, want: `"hint":"the site may refuse`},
		"without web":        {fn: "noweb", params: `{"opts":{"via":"browser"}}`, err: scripthost.ErrCapability, words: "needs web"},
		"another host":       {fn: "read", params: `{"url":"https://other.example.com/","opts":{"via":"browser"}}`, err: scripthost.ErrScript, words: "skill's hosts"},
		"a blocked host":     {fn: "read", params: `{"url":"https://evil.example.com/"}`, err: scripthost.ErrScript, words: "blocked hosts of Agent settings"},
		"blocked, browser":   {fn: "read", params: `{"url":"https://evil.example.com/","opts":{"via":"browser"}}`, err: scripthost.ErrScript, words: "blocked hosts of Agent settings"},
		"plain http":         {fn: "read", params: `{"url":"http://shop.example.com/","opts":{"via":"browser"}}`, err: scripthost.ErrScript, words: "https"},
		"a key":              {fn: "read", params: `{"opts":{"via":"browser","key":{"slot":"main"}}}`, err: scripthost.ErrScript, words: "key"},
		"a cookie":           {fn: "read", params: `{"opts":{"via":"browser","headers":{"cookie":"a=1"}}}`, err: scripthost.ErrScript, words: "cookie"},
		"a session":          {fn: "read", params: `{"opts":{"via":"browser","session":"work"}}`, want: `"status":200`, asked: 1},
		"a kept session":     {fn: "read", params: `{"opts":{"via":"browser","session":{"name":"work","keep":7}}}`, want: `"status":200`, asked: 1},
		"a bad session":      {fn: "read", params: `{"opts":{"via":"browser","session":"display_0"}}`, err: scripthost.ErrScript, words: "session name"},
		"a bad keep":         {fn: "read", params: `{"opts":{"via":"browser","session":{"name":"work","keep":"soon"}}}`, err: scripthost.ErrScript, words: "with keep"},
		"a server's session": {fn: "read", params: `{"opts":{"session":"work"}}`, err: scripthost.ErrScript, words: "session is for"},
		"an unknown way":     {fn: "read", params: `{"opts":{"via":"phone"}}`, err: scripthost.ErrScript, words: "via is"},
	} {
		b.asked = nil
		out, err := e.svc.Call(t.Context(), owner, "shop#"+tc.fn, json.RawMessage(tc.params), skills.Hooks{})
		if (err == nil) != (tc.err == nil) || tc.err != nil && (!errors.Is(err, tc.err) || !strings.Contains(err.Error(), tc.words)) {
			t.Errorf("%s: %v", name, err)
		}
		if !strings.Contains(string(out), tc.want) || len(b.asked) != tc.asked {
			t.Errorf("%s: %s, asked %d times", name, out, len(b.asked))
		}
		for _, r := range b.asked {
			if (r.Session.Name == "work") != strings.Contains(tc.params, "session") {
				t.Errorf("%s: asked in %+v", name, r.Session)
			}
			if strings.Join(r.AllowHosts, " ") != "evil.example.com shop.example.com" || strings.Join(r.DenyHosts, " ") != "evil.example.com" {
				t.Errorf("%s: the browser got the hosts %q and %q", name, r.AllowHosts, r.DenyHosts)
			}
		}
	}
}

func TestTheBrowserIsForCallersWhoMayDriveThePhone(t *testing.T) {
	t.Parallel()
	b := &askedBrowser{}
	drive := true
	e := newEnvWith(t, func(d *skills.Deps) {
		d.WebContent = b
		d.May = func(_ context.Context, _ bool, need string) error {
			if need == "devices.control" && !drive {
				return errors.New("agents may not drive the phone")
			}
			return nil
		}
	})
	files := scripthost.Files{"index.ts": browserSkill}
	if _, err := e.svc.Save(t.Context(), "shop", files, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	approveAll(t, e.svc, "shop")
	reads := skills.Caller{Kind: "token", ID: "tok_1", Allow: func(need string) bool { return skills.NeedScope(need) != "devices.control" }}
	drives := skills.Caller{Kind: "token", ID: "tok_2", Allow: func(string) bool { return true }}
	params := json.RawMessage(`{"opts":{"via":"browser"}}`)
	src := browserSkill
	if _, err := e.svc.Call(t.Context(), reads, "shop#read", params, skills.Hooks{}); !errors.Is(err, scripthost.ErrCapability) || len(b.asked) != 0 {
		t.Fatal(err, len(b.asked))
	}
	if _, err := e.svc.Call(t.Context(), drives, "shop#read", params, skills.Hooks{}); err != nil || len(b.asked) != 1 {
		t.Fatal(err, len(b.asked))
	}
	if _, _, err := e.svc.SaveDraft(t.Context(), drives, "Token", "third", []skills.FileChange{{Path: "index.ts", Content: &src}}, false, "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Call(t.Context(), drives, "third#read", params, skills.Hooks{Draft: true}); err != nil || len(b.asked) != 2 {
		t.Fatal(err, len(b.asked))
	}
	drive = false
	if _, err := e.svc.Call(t.Context(), drives, "shop#read", params, skills.Hooks{}); !errors.Is(err, scripthost.ErrCapability) || len(b.asked) != 2 {
		t.Fatal(err, len(b.asked))
	}
	if _, _, err := e.svc.SaveDraft(t.Context(), reads, "Token", "other", []skills.FileChange{{Path: "index.ts", Content: &src}}, false, "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Call(t.Context(), reads, "other#read", params, skills.Hooks{Draft: true}); err == nil || len(b.asked) != 2 {
		t.Fatal("a draft gave the browser to a caller without it", err)
	}
}

func TestWithoutABrowserNothingIsPromised(t *testing.T) {
	t.Parallel()
	e := newEnvWith(t, func(d *skills.Deps) {
		d.Fetch = func(_ context.Context, r fetch.Request) (fetch.Response, error) {
			return fetch.Response{Status: 403, URL: r.URL}, nil
		}
	})
	if _, err := e.svc.Save(t.Context(), "shop", scripthost.Files{"index.ts": browserSkill}, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	if out, err := e.svc.Call(t.Context(), owner, "shop#read", json.RawMessage(`{}`), skills.Hooks{}); err != nil || strings.Contains(string(out), "hint") {
		t.Fatalf("%s %v", out, err)
	}
	if _, err := e.svc.Call(t.Context(), owner, "shop#read", json.RawMessage(`{"opts":{"via":"browser"}}`), skills.Hooks{}); !errors.Is(err, scripthost.ErrScript) || !strings.Contains(err.Error(), "not available") {
		t.Fatal(err)
	}
}

func TestTheLintSeesRequestsThroughTheBrowser(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	_, _, ps, err := e.svc.CheckProblems(t.Context(), scripthost.Files{"index.ts": `import { fn, http } from "popcan"
export const meta = { hosts: ["shop.example.com"] }
export const get = fn({ why: "a", needs: ["net"] }, () => http.fetch("https://shop.example.com/a(b", { via: "browser" }).body)
export const post = fn({ why: "b", needs: ["net", "web"] }, () => http.fetch("https://shop.example.com/", {
  method: "POST", body: JSON.stringify({ a: 1 }), via: "browser",
}).body)
export const good = fn({ why: "c", needs: ["net", "web"], mutates: true }, () => http.fetch("https://shop.example.com/", { via: "browser", method: "PUT" }).body)
export const read = fn({ why: "d", needs: ["net", "web"] }, () => http.fetch("https://shop.example.com/", { via: 'browser', method: "HEAD" }).status)
export const server = fn({ why: "e", needs: ["net"] }, () => http.fetch("https://shop.example.com/", { method: "POST" }).body)
export const plain = fn({ why: "g", needs: ["net"] }, () => http.fetch("https://shop.example.com/", { // don't send via: "browser"
  method: "POST" }).body)
export const away = fn({ why: "f", needs: ["net", "web"] }, () => http.fetch("https://other.example.com/", { via: "browser" }).body)
`})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range ps {
		if p.Severity == scripthost.SeverityError {
			got = append(got, string(rune('0'+p.Line))+" "+p.Message)
		}
	}
	want := []string{`3 get calls http.fetch via "browser", which needs "web"`, `4 post calls http.fetch via "browser" with this method, which changes things`, `< away calls http.fetch on other.example.com`}
	if len(got) != len(want) {
		t.Fatalf("%q", got)
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]) {
			t.Errorf("%q, want %q", got[i], want[i])
		}
	}
}

func TestBothWaysAnswerFromOneFixtureFile(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	run := e.svc.TestFiles(t.Context(), "shop", scripthost.Files{
		"index.ts":           browserSkill,
		"fixtures/http.json": `{"GET https://shop.example.com/orders":{"status":200,"body":"two orders"},"GET http://shop.example.com/":{"status":200,"body":"x"}}`,
		"index.test.ts": `import { test, expect } from "popcan/test"
import { http } from "popcan"
test("both", () => {
  expect(http.fetch("https://shop.example.com/orders").body).toBe("two orders")
  expect(http.fetch("https://shop.example.com/orders", { via: "browser" }).body).toBe("two orders")
})
test("refuses what a run refuses", () => { http.fetch("http://shop.example.com/", { via: "browser" }) })
test("a header of the browser", () => { http.fetch("https://shop.example.com/orders", { via: "browser", headers: { "User-Agent": "x" } }) })
`,
	})
	if len(run.Results) != 3 || !run.Results[0].OK || run.Results[1].OK || run.Results[2].OK {
		t.Fatalf("%+v", run)
	}
}
