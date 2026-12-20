package skills_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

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
	mu   sync.Mutex
	err  error
	b    npmget.Bundle
	seen []npmget.Pins
}

func (f *fakePackages) Get(_ context.Context, pins npmget.Pins) (npmget.Bundle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = append(f.seen, pins)
	return f.b, f.err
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
	return skills.New(skills.MemoryRepo(clock), st.Q, runnertest.New(t), skills.Deps{Packages: pkgs}, clock)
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

func TestAModuleImportsItsVettedPackagesOnceTheOwnerApprovedThem(t *testing.T) {
	pk := &fakePackages{b: shoutBundle(t)}
	svc := packagesEnv(t, pk)
	ctx := t.Context()
	sk := approveShouty(t, svc, "shouty")
	for _, f := range sk.Functions {
		if !slices.Contains(f.Needs, "npm:shout@1.2.3") {
			t.Fatalf("%s needs %v", f.Name, f.Needs)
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

	pk.fail(npmget.ErrOff)
	if _, err := svc.Call(ctx, owner, "shouty#loud", json.RawMessage(`{"text":"x"}`), skills.Hooks{}); !errors.Is(err, scripthost.ErrUnavailable) {
		t.Fatalf("npm switched off: %v", err)
	}
	pk.fail(nil)

	newer := pk.b
	newer.Lock.Packages = []npmget.Entry{{Name: "shout", Version: "1.2.4", Licence: "MIT"}}
	pk.mu.Lock()
	pk.b = newer
	pk.mu.Unlock()
	if _, err := svc.Call(ctx, owner, "shouty#loud", json.RawMessage(`{"text":"x"}`), skills.Hooks{}); !errors.Is(err, scripthost.ErrCapability) || !strings.Contains(err.Error(), "shout@1.2.4") {
		t.Fatalf("a package the owner never approved: %v", err)
	}
}

func TestPackagesThatAreOffOrRefusedStopTheSave(t *testing.T) {
	for _, tc := range []struct {
		name string
		pkgs skills.Packages
		want string
	}{
		{"no packages at all", nil, "npm"},
		{"switched off", &fakePackages{err: npmget.ErrOff}, "npm"},
		{"refused", &fakePackages{err: errors.Join(npmget.ErrRefused, errors.New("shout@1.2.3 runs an install script"))}, "install script"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := packagesEnv(t, tc.pkgs)
			_, err := svc.Save(t.Context(), "shouty", shoutyFiles(), "x", "Agent")
			if !errors.Is(err, skills.ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestAnOutageOfTheRegistryIsNotTheModulesFault(t *testing.T) {
	svc := packagesEnv(t, &fakePackages{err: scripthost.ErrUnavailable})
	if _, err := svc.Save(t.Context(), "shouty", shoutyFiles(), "x", "Agent"); !errors.Is(err, scripthost.ErrUnavailable) || errors.Is(err, skills.ErrInvalid) {
		t.Fatalf("got %v", err)
	}
}

func TestPinsBelongToWidgetModulesOnly(t *testing.T) {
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

func TestAPackageIsNeverAScopeACallerHolds(t *testing.T) {
	if got := skills.NeedScope("npm:shout@1.2.3"); got != "" {
		t.Fatalf("scope %q", got)
	}
}
