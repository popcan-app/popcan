package skills_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

type askedSignIns struct {
	wait  bool
	asked []skills.SignInCaller
	fills []skills.SignInFill
	// before runs while the request waits for its answer.
	before func()
}

func (a *askedSignIns) Request(_ context.Context, c skills.SignInCaller, r skills.SignInAsk) (skills.SignInGiven, error) {
	a.asked = append(a.asked, c)
	if a.before != nil {
		a.before()
	}
	if a.wait {
		return skills.SignInGiven{}, skills.ErrWaiting
	}
	return skills.SignInGiven{Reference: "stash:shop", Fields: r.Fields}, nil
}

func (a *askedSignIns) Fill(_ context.Context, _ skills.SignInCaller, f skills.SignInFill) (skills.SignInFilled, error) {
	a.fills = append(a.fills, f)
	return skills.SignInFilled{ByOwner: f.Reference == "phone:1"}, nil
}

const signInModuleSkill = `import { fn, signin, kv } from "popcan"
export const meta = { name: "Shop", app: "com.example.shop", hosts: ["*.shop.example"], needs: ["devices.control", "kv", "apps:com.example.shop"] }
const needs = ["devices.control", "kv", "apps:com.example.shop"]
export const own = fn({ why: "Sign in", mutates: true, needs }, () => {
  const s = signin.request({ app: "com.example.shop", fields: ["login", "password"], reason: "To read" })
  signin.fill(s.reference, "password", { id: "password", index: 1 })
  return Object.keys(s).sort().join()
})
export const site = fn({ why: "Sign in", mutates: true, needs }, () => signin.request({ site: "www.shop.example", fields: ["password"], reason: "To read" }).reference)
export const other = fn({ why: "Sign in", mutates: true, needs }, () => signin.request({ app: "com.example.bank", fields: ["password"], reason: "To read" }))
export const evil = fn({ why: "Sign in", mutates: true, needs }, () => signin.request({ site: "shop.example.evil.example", fields: ["password"], reason: "To read" }))
export const both = fn({ why: "Sign in", mutates: true, needs }, () => signin.request({ app: "com.example.shop", site: "www.shop.example", fields: ["password"], reason: "To read" }))
export const why = fn({ why: "Sign in", mutates: true, needs }, () => signin.request({ app: "com.example.shop", fields: ["password"], reason: " " }))
export const keeps = fn({ why: "Sign in", mutates: true, needs }, () => {
  try { signin.request({ app: "com.example.shop", fields: ["code"], reason: "To read" }) } catch (e) {}
  try { kv.set("after", 1) } catch (e) {}
  try { signin.fill("stash:shop", "password") } catch (e) {}
  return "went on"
})
export const phoned = fn({ why: "Sign in", mutates: true, needs }, () => signin.fill("phone:1", "password").byOwner)
export const left = fn({ why: "Look", needs }, () => kv.get("after") || 0)
`

func signInService(t *testing.T, s skills.SignIns) *skills.Service {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	data := agentdata.New(t.TempDir(), clock)
	t.Cleanup(func() { _ = data.Close() })
	svc := skills.New(skills.MemoryRepo(clock), st.Q, runnertest.New(t), skills.Deps{Devices: fake.New(), WebContent: fake.WebContent{}, Data: data, SignIns: s}, clock)
	if _, err := svc.Save(t.Context(), "com-example-shop", scripthost.Files{"index.ts": signInModuleSkill}, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	approveAll(t, svc, "com-example-shop")
	return svc
}

func TestSkillSignsInOnlyWhereItWorks(t *testing.T) {
	t.Parallel()
	s := &askedSignIns{}
	svc := signInService(t, s)
	for _, tc := range []struct {
		fn, out string
		err     error
		asked   int
	}{
		{"own", `"byOwner,fields,reference"`, nil, 1},
		{"site", `"stash:shop"`, nil, 1},
		{"other", "", scripthost.ErrCapability, 0},
		{"evil", "", scripthost.ErrCapability, 0},
		{"both", "", scripthost.ErrScript, 0},
		{"why", "", scripthost.ErrScript, 0},
	} {
		t.Run(tc.fn, func(t *testing.T) {
			s.asked = nil
			out, err := svc.Call(t.Context(), owner, "com-example-shop#"+tc.fn, nil, skills.Hooks{RunID: "run_1"})
			if string(out) != tc.out || (tc.err == nil) != (err == nil) || tc.err != nil && !errors.Is(err, tc.err) || len(s.asked) != tc.asked {
				t.Fatalf("%s %v %+v", out, err, s.asked)
			}
			if tc.asked > 0 && (s.asked[0].Skill != "com-example-shop" || s.asked[0].Run != "run_1") {
				t.Fatalf("%+v", s.asked[0])
			}
		})
	}
	if out, err := svc.Call(t.Context(), owner, "com-example-shop#phoned", nil, skills.Hooks{RunID: "run_1"}); err != nil || string(out) != "true" {
		t.Fatalf("%s %v", out, err)
	}
	if len(s.fills) != 2 || s.fills[0].Element == nil || s.fills[0].Element.Resource != "password" || *s.fills[0].Element.Index != 1 {
		t.Fatalf("%+v", s.fills)
	}
}

func TestAWaitingRunDoesNothingMore(t *testing.T) {
	t.Parallel()
	s := &askedSignIns{wait: true}
	svc := signInService(t, s)
	out, err := svc.Call(t.Context(), owner, "com-example-shop#keeps", nil, skills.Hooks{RunID: "run_1", ResumeOf: "run_0"})
	if !errors.Is(err, skills.ErrWaiting) || len(out) != 0 || len(s.fills) != 0 {
		t.Fatalf("a run that caught the error went on: %s %v %+v", out, err, s.fills)
	}
	if !slices.Equal(s.asked, []skills.SignInCaller{{Skill: "com-example-shop", Run: "run_1", After: "run_0", Codes: s.asked[0].Codes}}) {
		t.Fatalf("%+v", s.asked)
	}
	if out, err := svc.Call(t.Context(), owner, "com-example-shop#left", nil, skills.Hooks{}); err != nil || string(out) != "0" {
		t.Fatalf("%s %v", out, err)
	}
}
