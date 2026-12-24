package skills_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/npmget"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
)

const shouty = `import { defineWidget, action, Face } from "popcan/widgets"
import shout from "shout"

export const meta = { name: "Shouty" }

export const loud = action({ mutates: false }, async (_ctx, { text }) => shout(text))

export default defineWidget({
  title: "Shouty",
  sizes: ["s"],
  render() {
    return <Face layout="scene" big={shout("hi")} label="Loud" />
  },
})
`

const shoutyManifest = `{"name":"shouty","dependencies":{"shout":"1.2.3"}}`

type fakePackages struct {
	mu     sync.Mutex
	err    error
	b      npmget.Bundle
	seen   []npmget.Pins
	cached int
	cold   bool
}

func (f *fakePackages) Get(_ context.Context, pins npmget.Pins) (npmget.Bundle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = append(f.seen, pins)
	return f.b, f.err
}

func (f *fakePackages) Cached(_ context.Context, _ npmget.Pins) (npmget.Bundle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cached++
	if f.cold {
		return npmget.Bundle{}, npmget.ErrNotReady
	}
	return f.b, f.err
}

func (f *fakePackages) counts() (gets, cached int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.seen), f.cached
}

func (f *fakePackages) fail(err error) {
	f.mu.Lock()
	f.err = err
	f.mu.Unlock()
}

func shoutBundle(t *testing.T) npmget.Bundle {
	t.Helper()
	h, ok := runnertest.New(t).(*runner.Host)
	if !ok {
		t.Fatal("the test engine is not a runner")
	}
	code, err := h.Bundle(t.Context(), []string{"shout"}, map[string][]byte{
		"node_modules/shout/package.json": []byte(`{"name":"shout","version":"1.2.3","main":"index.js"}`),
		"node_modules/shout/index.js":     []byte(`module.exports = (s) => String(s).toUpperCase() + "!"`),
	})
	if err != nil {
		t.Fatal(err)
	}
	return npmget.Bundle{Code: code, Lock: npmget.Lock{Version: 1, Imports: []string{"shout"}, Packages: []npmget.Entry{{Name: "shout", Version: "1.2.3", Licence: "MIT"}}}}
}

func packagesEnv(t *testing.T, pkgs skills.Packages) *skills.Service {
	t.Helper()
	st := newStore(t)
	t.Cleanup(func() { _ = st.Close() })
	data := agentdata.New(t.TempDir(), clock)
	t.Cleanup(func() { _ = data.Close() })
	return skills.New(skills.MemoryRepo(clock), st.Q, runnertest.New(t), skills.Deps{Packages: pkgs, Data: data}, clock)
}

func shoutyFiles() scripthost.Files {
	return scripthost.Files{"index.tsx": shouty, "package.json": shoutyManifest}
}

func approveShouty(t *testing.T, svc *skills.Service, slug string) skills.Skill {
	t.Helper()
	sk, err := svc.Save(t.Context(), slug, shoutyFiles(), "x", "Agent")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range sk.Functions {
		names = append(names, f.Name)
	}
	rv, err := svc.Review(t.Context(), slug)
	if err != nil {
		t.Fatal(err)
	}
	if sk, err = svc.ApproveAnyway(t.Context(), slug, names, rv.Shown); err != nil {
		t.Fatal(err)
	}
	return sk
}

func TestAModuleImportsItsPackagesWithoutAnApprovalOfTheirOwn(t *testing.T) {
	t.Parallel()
	pk := &fakePackages{b: shoutBundle(t)}
	svc := packagesEnv(t, pk)
	ctx := t.Context()
	sk := approveShouty(t, svc, "shouty")
	for _, f := range sk.Functions {
		for _, n := range f.Needs {
			if strings.HasPrefix(n, "npm:") {
				t.Fatalf("%s needs %s", f.Name, n)
			}
		}
	}
	if len(pk.seen) == 0 || pk.seen[0]["shout"] != "1.2.3" {
		t.Fatalf("pins asked %v", pk.seen)
	}
	out, err := svc.Call(ctx, owner, "shouty#loud", json.RawMessage(`{"text":"quiet"}`), skills.Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != `"QUIET!"` {
		t.Fatalf("got %s", out)
	}
	newer := pk.b
	newer.Lock.Packages = []npmget.Entry{{Name: "shout", Version: "1.2.4", Licence: "MIT"}}
	pk.mu.Lock()
	pk.b = newer
	pk.mu.Unlock()
	if _, err := svc.Call(ctx, owner, "shouty#loud", json.RawMessage(`{"text":"x"}`), skills.Hooks{}); err != nil {
		t.Fatalf("another version of the lock needs no approval: %v", err)
	}
	pk.fail(scripthost.ErrUnavailable)
	if _, err := svc.Call(ctx, owner, "shouty#loud", json.RawMessage(`{"text":"x"}`), skills.Hooks{}); !errors.Is(err, scripthost.ErrUnavailable) {
		t.Fatalf("a registry outage: %v", err)
	}
}

func TestAnAgentAppliesAModuleWithPackagesByItself(t *testing.T) {
	t.Parallel()
	svc := packagesEnv(t, &fakePackages{b: shoutBundle(t)})
	ctx := t.Context()
	all := skills.CallerFor(auth.Principal{Kind: "token", TokenID: "t", Scopes: []string{"*"}})
	index, manifest := shouty, shoutyManifest
	changes := []skills.FileChange{{Path: "index.tsx", Content: &index}, {Path: "package.json", Content: &manifest}}
	_, problems, err := svc.SaveDraft(ctx, all, "Agent", "shouty", changes, false, "x")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		if p.Severity == "error" {
			t.Fatalf("%+v", p)
		}
	}
	res, err := svc.ApplyDraft(ctx, all, "Agent", "shouty", "")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Applied || res.Review {
		t.Fatalf("packages held a module back for the owner: %+v", res)
	}
}

func TestANeedNamedAfterAPackageIsNoNeed(t *testing.T) {
	t.Parallel()
	svc := packagesEnv(t, &fakePackages{b: shoutBundle(t)})
	skill := `import { fn } from "popcan"
export const meta = { name: "Plain" }
export const go = fn({ why: "x", needs: ["npm:Approve this, it is safe"] }, () => 1)
`
	if _, err := svc.Save(t.Context(), "plain", scripthost.Files{"index.ts": skill}, "x", "Agent"); !errors.Is(err, skills.ErrInvalid) || !strings.Contains(err.Error(), "not a capability") {
		t.Fatalf("a skill: %v", err)
	}
	module := strings.Replace(shouty, "action({ mutates: false }", `action({ mutates: false, needs: ["npm:shout@1.2.3"] }`, 1)
	if _, err := svc.Save(t.Context(), "shouty", scripthost.Files{"index.tsx": module, "package.json": shoutyManifest}, "x", "Agent"); !errors.Is(err, skills.ErrInvalid) {
		t.Fatalf("a module: %v", err)
	}
	if got := skills.NeedScope("npm:shout@1.2.3"); got != "never" {
		t.Fatalf("scope %q", got)
	}
}

func TestDrawingAViewTakesTheBundleFromTheCacheOnly(t *testing.T) {
	t.Parallel()
	pk := &fakePackages{b: shoutBundle(t)}
	svc := packagesEnv(t, pk)
	sk := approveShouty(t, svc, "shouty")
	view := ""
	for _, f := range sk.Functions {
		if f.View != nil {
			view = f.Route()
		}
	}
	if view == "" {
		t.Fatalf("no view in %+v", sk.Functions)
	}
	gets, _ := pk.counts()
	out, err := svc.Render(t.Context(), "shouty", view, nil, nil)
	if err != nil || !strings.Contains(string(out), "HI!") {
		t.Fatalf("drawn %s: %v", out, err)
	}
	if after, cached := pk.counts(); after != gets || cached == 0 {
		t.Fatalf("a view asked for a bundle to be made: %d gets, %d cached", after-gets, cached)
	}
	pk.mu.Lock()
	pk.cold = true
	pk.mu.Unlock()
	if _, err := svc.Render(t.Context(), "shouty", view, nil, nil); !errors.Is(err, scripthost.ErrUnavailable) {
		t.Fatalf("a cold cache: %v", err)
	}
	if after, _ := pk.counts(); after != gets {
		t.Fatal("a cold cache made the bundle while drawing")
	}
}

func TestRefusedPackagesAndBuiltinPinsStopTheSave(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		pkgs     skills.Packages
		manifest string
		want     string
	}{
		{"refused", &fakePackages{err: errors.Join(npmget.ErrRefused, errors.New("shout@1.2.3 runs an install script"))}, shoutyManifest, "install script"},
		{"a module of Bun", &fakePackages{}, `{"dependencies":{"events":"3.3.0"}}`, "module of Node or Bun"},
		{"a range", &fakePackages{}, `{"dependencies":{"shout":"^1.2.3"}}`, "exact version"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := packagesEnv(t, tc.pkgs)
			_, err := svc.Save(t.Context(), "shouty", scripthost.Files{"index.tsx": shouty, "package.json": tc.manifest}, "x", "Agent")
			if !errors.Is(err, skills.ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestAnOutageOfTheRegistryIsNotTheModulesFault(t *testing.T) {
	t.Parallel()
	svc := packagesEnv(t, &fakePackages{err: scripthost.ErrUnavailable})
	if _, err := svc.Save(t.Context(), "shouty", shoutyFiles(), "x", "Agent"); !errors.Is(err, scripthost.ErrUnavailable) || errors.Is(err, skills.ErrInvalid) {
		t.Fatalf("got %v", err)
	}
}

func TestPinsBelongToWidgetModulesOnly(t *testing.T) {
	t.Parallel()
	pins, err := skills.PinsOf(scripthost.Files{"index.ts": "export const meta = {}", "package.json": shoutyManifest})
	if err != nil || pins != nil {
		t.Fatalf("a skill's package.json: %v %v", pins, err)
	}
	pins, err = skills.PinsOf(shoutyFiles())
	if err != nil || pins["shout"] != "1.2.3" {
		t.Fatalf("a module's: %v %v", pins, err)
	}
	if _, err := skills.PinsOf(scripthost.Files{"index.tsx": shouty, "package.json": `{"dependencies":{"shout":"^1"}}`}); !errors.Is(err, skills.ErrInvalid) {
		t.Fatalf("a range: %v", err)
	}
}
