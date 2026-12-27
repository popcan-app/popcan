package skills_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

type openedDevices struct {
	*fake.Devices
	opened []agenttools.Open
}

func (d *openedDevices) Open(_ context.Context, _ int, o agenttools.Open) error {
	d.opened = append(d.opened, o)
	return nil
}

const siteSkill = `import { devices, fn, s } from "popcan"
export const meta = { hosts: ["*.shop.example.com", "evil.example.com"] }
export const go = fn({ why: "Open", needs: ["devices.control"], mutates: true, params: s.any() }, (p: any) => devices.open(p.url, p.opts))
`

func TestASkillOpensThePagesOfItsHosts(t *testing.T) {
	t.Parallel()
	d := &openedDevices{Devices: fake.New()}
	e := newEnvWith(t, func(deps *skills.Deps) {
		deps.Devices = d
		deps.HTTPPolicy = func(context.Context) fetch.Policy { return fetch.Policy{Deny: []string{"evil.example.com"}} }
	})
	if _, err := e.svc.Save(t.Context(), "shop", scripthost.Files{"index.ts": siteSkill}, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	for params, words := range map[string]string{
		`{"url":"https://a.shop.example.com/me"}`:                                                             "",
		`{"url":"https://a.shop.example.com/me","opts":{"session":"work"}}`:                                   "",
		`{"url":"https://a.shop.example.com/me","opts":{"package":"org.chromium.chrome"}}`:                    "",
		`{"url":"https://a.shop.example.com/me","opts":{"package":"com.example.bank"}}`:                       "com.example.bank is not in meta.apps",
		`{"url":"https://a.shop.example.com/me","opts":{"package":"org.chromium.chrome","type":"text/html"}}`: "meta.apps",
		`{"url":"https://a.shop.example.com/me","opts":{"package":"org.chromium.chrome","action":"x.y.DO"}}`:  "meta.apps",
		`{"url":"http://a.shop.example.com/me"}`:                                                              "only https pages",
		`{"url":"https://user@a.shop.example.com/me"}`:                                                        "meta.apps",
		`{"url":"https://other.example.com/"}`:                                                                "skill's hosts",
		`{"url":"https://evil.example.com/"}`:                                                                 "blocked hosts",
	} {
		d.opened = nil
		_, err := e.svc.Call(t.Context(), owner, "shop#go", json.RawMessage(params), skills.Hooks{})
		if words == "" && (err != nil || len(d.opened) != 1) || words != "" && (!errors.Is(err, scripthost.ErrCapability) || !strings.Contains(err.Error(), words) || len(d.opened) != 0) {
			t.Errorf("%s: %v, opened %v", params, err, d.opened)
		}
	}
}

func TestTheLintNamesAPageOfNoHost(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for call, wrong := range map[string]bool{
		`devices.open("https://a.shop.example.com/me")`:                              false,
		`devices.open("https://other.example.com/me", { session: "work" })`:          true,
		"devices.open(`https://other.example.com/${1}`)":                             true,
		"devices.open(`https://${1}.example.com/`)":                                  false,
		`devices.open("http://a.shop.example.com/me")`:                               true,
		`devices.open("https://other.example.com/", { package: "com.example.app" })`: false,
		`null // devices.open("https://other.example.com/")`:                         false,
	} {
		src := strings.Replace(siteSkill, "devices.open(p.url, p.opts))", call+"\n)", 1)
		_, _, ps, err := e.svc.CheckProblems(t.Context(), scripthost.Files{"index.ts": src})
		found := false
		for _, p := range ps {
			found = found || p.Line == 3 && p.Severity == scripthost.SeverityError && strings.Contains(p.Message, "only https pages of meta.hosts")
		}
		if err != nil || found != wrong {
			t.Errorf("%s: %v %+v", call, err, ps)
		}
	}
	src := strings.Replace(strings.Replace(siteSkill, "p.url", `"https://other.example.com/"`, 1), "meta = {", `meta = { apps: ["org.chromium.chrome"],`, 1)
	if _, _, ps, err := e.svc.CheckProblems(t.Context(), scripthost.Files{"index.ts": src}); err != nil || strings.Contains(fmt.Sprint(ps), "only https pages") {
		t.Error(err, ps)
	}
}
