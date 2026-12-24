package skills_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

func TestReview(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	if _, err := e.svc.Save(ctx, "demo", scripthost.Files{"index.ts": v1, "lib/a.ts": "export const a = 1\n"}, "first", "Owner"); err != nil {
		t.Fatal(err)
	}
	rv, err := e.svc.Review(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if rv.Reject != nil || len(rv.Files) != 2 || rv.Files[0].Status != "added" || rv.Files[0].Before != "" || rv.Files[0].After != v1 {
		t.Fatalf("%+v", rv)
	}
	if len(rv.Needs.Removed) != 0 || len(rv.Needs.Unchanged) != 0 || !slices.Contains(rv.Needs.Added, "kv") || !slices.Equal(rv.Hosts.Added, []string{"api.example.com"}) {
		t.Fatalf("needs %+v hosts %+v", rv.Needs, rv.Hosts)
	}
	if len(rv.Commits) != 1 || rv.Commits[0].Message != "first" || rv.Commits[0].AuthorKind != "person" || len(rv.Functions) != 7 {
		t.Fatalf("%+v", rv)
	}
	if _, err := e.svc.Reject(ctx, "demo", rv.Shown, "Owner"); !errors.Is(err, skills.ErrNoApproval) {
		t.Fatalf("rejected without an approved version: %v", err)
	}
	approved := approveAll(t, e.svc, "demo")
	if rv, _ := e.svc.Review(ctx, "demo"); rv.Reject != nil || len(rv.Files) != 0 || len(rv.Commits) != 0 || len(rv.Functions) != 0 {
		t.Fatalf("approved skill still under review: %+v", rv)
	}

	v2 := strings.Replace(v1, `hosts: ["api.example.com"]`, `hosts: ["cdn.example.com"]`, 1) +
		"export const shout = fn({ why: \"Notify\", needs: [\"notify\"] }, () => 1)\n"
	if _, err := e.svc.Save(ctx, "demo", scripthost.Files{"index.ts": v2, "lib/b.ts": "export const b = 2\n"}, "agent change", "Token tok_1"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Save(ctx, "demo", scripthost.Files{"index.ts": v2, "lib/b.ts": "export const b = 3\n"}, "agent again", "Token tok_1"); err != nil {
		t.Fatal(err)
	}
	rv, err = e.svc.Review(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if len(rv.Commits) != 3 || rv.Commits[0].Message != "agent again" || rv.Commits[0].AuthorKind != "agent" || rv.Commits[1].Message != "agent change" {
		t.Fatalf("commits %+v", rv.Commits)
	}
	paths := []string{}
	for _, f := range rv.Files {
		paths = append(paths, fmt.Sprint(f.Path, ":", f.Status, ":", len(f.Functions)))
	}
	if !slices.Equal(paths, []string{"index.ts:modified:7", "index.ts:added:1", "lib/a.ts:deleted:7", "lib/b.ts:added:8"}) || rv.Files[0].Before != v1 || rv.Files[0].After != v2 {
		t.Fatalf("files %v", paths)
	}
	if rv.Reject == nil || rv.Reject.TreeHash != approved.TreeHash || len(rv.Reject.Approved) != 7 || !slices.Equal(rv.Reject.NotApproved, []string{"shout"}) {
		t.Fatalf("reject %+v", rv.Reject)
	}
	if !slices.Equal(rv.Needs.Added, []string{"notify"}) || len(rv.Needs.Removed) != 0 || !slices.Contains(rv.Needs.Unchanged, "kv") {
		t.Fatalf("needs %+v", rv.Needs)
	}
	if !slices.Equal(rv.Hosts.Added, []string{"cdn.example.com"}) || !slices.Equal(rv.Hosts.Removed, []string{"api.example.com"}) {
		t.Fatalf("hosts %+v", rv.Hosts)
	}

	sk, err := e.svc.Reject(ctx, "demo", rv.Shown, "Owner")
	if err != nil {
		t.Fatal(err)
	}
	if sk.TreeHash != approved.TreeHash {
		t.Fatal("reject did not return to the approved tree")
	}
	for _, f := range sk.Functions {
		if f.Status != skills.StatusApproved {
			t.Fatalf("%s pending after a reject", f.Name)
		}
	}
	if h, _ := e.svc.Repo().History("demo", 10); len(h) != 4 || !strings.HasPrefix(h[0].Message, "Reject") {
		t.Fatalf("reject is not a new commit: %+v", h)
	}
	if _, err := e.svc.Review(ctx, "nope"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestProblems(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	cases := []struct {
		name  string
		files scripthost.Files
		want  []skills.CodeProblem
		ok    bool
	}{
		{"clean", scripthost.Files{"index.ts": "export const a = 1"}, []skills.CodeProblem{}, true},
		{"warning only", scripthost.Files{"index.ts": "export const o = { a: 1, a: 2 }"}, []skills.CodeProblem{
			{ID: "p1", File: "index.ts", Line: 1, Column: 26, Severity: "warning", Message: `Duplicate key "a" in object literal`},
		}, true},
		{"syntax in a helper", scripthost.Files{"index.ts": `import { b } from "./lib/b"; export const a = b`, "lib/b.ts": "export const b =\n"}, []skills.CodeProblem{
			{ID: "p1", File: "lib/b.ts", Line: 1, Column: 17, Severity: "error", Message: `Unexpected end of file`},
		}, false},
		{"unknown need", scripthost.Files{"index.ts": `import { fn } from "popcan"; export const a = fn({ needs: ["root"] }, () => 1)`}, []skills.CodeProblem{
			{ID: "p1", File: "index.ts", Line: 1, Column: 1, Severity: "error", Message: "invalid skill: function a needs root, which is not a capability; use " + strings.Join(skills.Needs, ", ") + `, apps:<package>, appdata:<package>, stash.otp:<slug>, db:read:<skill> or mcp:<server>; other modules: assets.* needs "widgets", http.* needs "net", signin.* needs "devices.control", task.* needs "db"`},
		}, false},
		{"no index", scripthost.Files{"main.ts": "export const a = 1"}, []skills.CodeProblem{
			{ID: "p1", File: "index.ts", Line: 1, Column: 1, Severity: "error", Message: "invalid skill: index.ts missing (index.tsx for a widget module)"},
		}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, ps, err := e.svc.CheckProblems(ctx, c.files)
			if (err == nil) != c.ok {
				t.Fatalf("err %v", err)
			}
			if !slices.Equal(ps, c.want) {
				t.Fatalf("got %+v, want %+v", ps, c.want)
			}
		})
	}
}

func TestReviewBindsToTheShownTree(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	save := func(src, author string) skills.Shown {
		t.Helper()
		if _, err := e.svc.Save(ctx, "demo", scripthost.Files{"index.ts": src}, "x", author); err != nil {
			t.Fatal(err)
		}
		rv, err := e.svc.Review(ctx, "demo")
		if err != nil {
			t.Fatal(err)
		}
		return rv.Shown
	}
	const head = `import { fn } from "popcan"` + "\n"
	first := save(head+`export const a = fn({ why: "a" }, () => 1)`, "Owner")
	second := save(head+`export const a = fn({ why: "a" }, () => 2)`, "Token tok_1")
	for _, seen := range []skills.Shown{
		first,
		{},
		{TreeHash: second.TreeHash},
		{TreeHash: second.TreeHash, ReviewHash: first.ReviewHash},
		{TreeHash: first.TreeHash, ReviewHash: second.ReviewHash},
	} {
		if _, err := e.svc.Approve(ctx, "demo", []string{"a"}, seen); !errors.Is(err, skills.ErrChanged) {
			t.Fatalf("approved a version the owner did not see: %v", err)
		}
	}
	if sk, _ := e.svc.Get(ctx, "demo"); sk.Functions[0].Status != skills.StatusPending || sk.Functions[0].ApprovedAt != 0 {
		t.Fatalf("a refused approval was recorded: %+v", sk.Functions[0])
	}
	if _, err := e.svc.Approve(ctx, "demo", []string{"a"}, second); err != nil {
		t.Fatal(err)
	}
	third := save(head+`export const a = fn({ why: "a" }, () => 3)`, "Token tok_1")
	fourth := save(head+`export const a = fn({ why: "a" }, () => 4)`, "Token tok_1")
	if _, err := e.svc.Reject(ctx, "demo", third, "Owner"); !errors.Is(err, skills.ErrChanged) {
		t.Fatalf("rejected a version the owner did not see: %v", err)
	}
	if sk, _ := e.svc.Get(ctx, "demo"); sk.TreeHash != fourth.TreeHash {
		t.Fatal("a refused reject changed the skill")
	}
	if _, err := e.svc.Approve(ctx, "nope", []string{"a"}, first); !errors.Is(err, skills.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestApproveRacesSaves(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	safe := scripthost.Files{"index.ts": `import { fn } from "popcan"; export const a = fn({ why: "safe" }, () => 1)`}
	risky := scripthost.Files{"index.ts": `import { fn } from "popcan"; export const a = fn({ why: "risky", needs: ["kv"] }, () => 2)`}
	if _, err := e.svc.Save(ctx, "demo", safe, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	shown, err := e.svc.Review(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, files := range []scripthost.Files{safe, risky} {
		wg.Go(func() {
			for range 20 {
				if _, err := e.svc.Save(ctx, "demo", files, "x", "Token tok_1"); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Go(func() {
		for range 60 {
			sk, err := e.svc.Approve(ctx, "demo", []string{"a"}, shown.Shown)
			if errors.Is(err, skills.ErrChanged) {
				continue
			}
			if err != nil {
				t.Error(err)
				return
			}
			if sk.TreeHash != shown.TreeHash || len(sk.Functions) != 1 || sk.Functions[0].Why != "safe" || len(sk.Functions[0].ApprovedNeeds) != 0 {
				t.Errorf("approved something else: %+v", sk)
			}
			if _, err := e.svc.Revoke(ctx, "demo", "a"); err != nil {
				t.Error(err)
			}
		}
	})
	wg.Wait()
	rv, err := e.svc.Review(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if (rv.TreeHash == shown.TreeHash) != (len(rv.Needs.Added) == 0) {
		t.Fatalf("functions of one version indexed under another: %+v", rv)
	}
	if _, err := e.svc.Save(ctx, "demo", risky, "x", "Token tok_1"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Call(ctx, agent, "demo#a", nil, skills.Hooks{}); !errors.Is(err, skills.ErrNotApproved) {
		t.Fatalf("unseen code ran: %v", err)
	}
}
