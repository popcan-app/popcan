package skills_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

type skillBench struct {
	t   *testing.T
	svc *skills.Service
	q   *db.Queries
	st  *store.Store
}

func newBench(t *testing.T) skillBench {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	var secs atomic.Int64
	now := func() time.Time { return clock().Add(time.Duration(secs.Add(1)) * time.Second) }
	return skillBench{t: t, q: st.Q, st: st, svc: skills.New(skills.MemoryRepo(now), st.Q, runnertest.New(t), skills.Deps{Devices: fake.New()}, now)}
}

func (b skillBench) save(files scripthost.Files) string {
	b.t.Helper()
	sk, err := b.svc.Save(b.t.Context(), "demo", files, "x", "Token tok_1")
	if err != nil {
		b.t.Fatal(err)
	}
	return sk.TreeHash
}

func (b skillBench) approve(tree string, names ...string) {
	b.t.Helper()
	rv := b.review()
	if rv.TreeHash != tree {
		b.t.Fatal("another version is under review")
	}
	if _, err := b.svc.Approve(b.t.Context(), "demo", names, rv.Shown); err != nil {
		b.t.Fatal(err)
	}
}

func (b skillBench) review() skills.SkillReview {
	b.t.Helper()
	rv, err := b.svc.Review(b.t.Context(), "demo")
	if err != nil {
		b.t.Fatal(err)
	}
	return rv
}

func (b skillBench) status() map[string]string {
	b.t.Helper()
	sk, err := b.svc.Get(b.t.Context(), "demo")
	if err != nil {
		b.t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range sk.Functions {
		out[f.Name] = f.Status
	}
	return out
}

func module(fns map[string]string) string {
	var out strings.Builder
	out.WriteString(`import { fn } from "popcan"` + "\n")
	for _, name := range []string{"a", "b", "c"} {
		if needs, ok := fns[name]; ok {
			list := ""
			if need, body, ok := strings.Cut(needs, ":"); ok {
				if need != "" {
					list = `"` + need + `"`
				}
				needs = body
			}
			fmt.Fprintf(&out, "export const %s = fn({ needs: [%s] }, () => %s)\n", name, list, needs)
		}
	}
	return out.String()
}

func TestReviewShowsAFunctionApprovedEarlierThanTheOthers(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	before := module(map[string]string{"a": "kv:1", "b": "kv:1"})
	t1 := b.save(scripthost.Files{"index.ts": before})
	b.approve(t1, "a", "b")
	after := module(map[string]string{"a": "sms.send:2", "b": "kv:1"})
	t2 := b.save(scripthost.Files{"index.ts": after})
	b.approve(t2, "b")
	rv := b.review()
	if len(rv.Files) != 1 || rv.Files[0].Before != before || rv.Files[0].After != after || len(rv.Commits) != 1 {
		t.Errorf("a waits for approval with unseen code and the review shows %+v %+v", rv.Files, rv.Commits)
	}
	if !slices.Equal(rv.Needs.Added, []string{"sms.send"}) {
		t.Errorf("needs %+v", rv.Needs)
	}
	sk, err := b.svc.Reject(t.Context(), "demo", rv.Shown, "Owner")
	if err != nil || sk.TreeHash != t1 {
		t.Errorf("the pending change was not undone: %s %v", sk.TreeHash, err)
	}
	if got := b.status(); got["a"] != skills.StatusApproved {
		t.Errorf("after the reject: %v", got)
	}
}

func TestReviewCountsPrivilegesPerFunction(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.approve(b.save(scripthost.Files{"index.ts": module(map[string]string{"a": "kv:1", "b": "sms.send:1"})}), "a", "b")
	b.save(scripthost.Files{"index.ts": module(map[string]string{"a": "sms.send:1"})})
	rv := b.review()
	if !slices.Equal(rv.Needs.Added, []string{"sms.send"}) || slices.Contains(rv.Needs.Unchanged, "sms.send") || !slices.Equal(rv.Needs.Removed, []string{"kv"}) {
		t.Errorf("a never could send messages and the review says %+v", rv.Needs)
	}

	b = newBench(t)
	b.approve(b.save(scripthost.Files{"index.ts": `export const meta = { hosts: ["b.example"] }` + "\n" + module(map[string]string{"b": "net:1"})}), "b")
	tree := b.save(scripthost.Files{"index.ts": `export const meta = { hosts: ["b.example"] }` + "\n" + module(map[string]string{"a": "net:1", "b": "net:1"})})
	b.approve(tree, "b")
	rv = b.review()
	if !slices.Equal(rv.Hosts.Added, []string{"b.example"}) || !slices.Equal(rv.Needs.Added, []string{"net"}) || len(rv.Files) != 1 || rv.Files[0].Before != "" {
		t.Errorf("a was never approved and the review says %+v %+v %+v", rv.Hosts, rv.Needs, rv.Files)
	}
	if _, err := b.svc.Reject(t.Context(), "demo", rv.Shown, "Owner"); !errors.Is(err, skills.ErrNoApproval) {
		t.Errorf("a reject that undoes nothing: %v", err)
	}
}

func TestReviewShowsChangesPastAnyOffset(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	pad := strings.Repeat("// padding\n", 480<<10/11)
	one, two := module(map[string]string{"a": ":1"})+pad, module(map[string]string{"a": ":1"})+pad
	one, two = one+"export const z = 1\n", two+"export const z = 2\n"
	b.approve(b.save(scripthost.Files{"index.ts": one}), "a")
	b.save(scripthost.Files{"index.ts": two})
	rv := b.review()
	if len(rv.Files) != 1 || rv.Files[0].Before != one || rv.Files[0].After != two {
		t.Fatal("the review hides a change at the end of a long file")
	}
}

func TestEveryPendingFunctionHasItsOwnDiff(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	helper := func(n int) string { return fmt.Sprintf("export const h = %d\n", n) }
	index := `import { h } from "./lib/h"` + "\n" + module(map[string]string{"a": ":h", "b": ":h", "c": ":h"})
	files := func(n int) scripthost.Files { return scripthost.Files{"index.ts": index, "lib/h.ts": helper(n)} }
	for i, name := range []string{"a", "b"} {
		b.approve(b.save(files(i)), name)
	}
	b.save(files(9))
	rv := b.review()
	seen := map[string][]string{}
	for _, f := range rv.Files {
		if f.After != files(9)[f.Path] {
			t.Errorf("%s: after is not the reviewed tree", f.Path)
		}
		for _, name := range f.Functions {
			seen[name] = append(seen[name], f.Path+"="+f.Before)
		}
	}
	want := map[string][]string{
		"a": {"lib/h.ts=" + helper(0)},
		"b": {"lib/h.ts=" + helper(1)},
		"c": {"index.ts=", "lib/h.ts="},
	}
	for name, w := range want {
		if !slices.Equal(seen[name], w) {
			t.Errorf("%s: %q, want %q", name, seen[name], w)
		}
	}
	if len(rv.Functions) != 3 || rv.Functions[0].ApprovedAt == 0 || rv.Functions[2].ApprovedAt != 0 {
		t.Errorf("functions %+v", rv.Functions)
	}
	if rv.Reject == nil || !slices.Equal(rv.Reject.Approved, []string{"b"}) || !slices.Equal(rv.Reject.NotApproved, []string{"a", "c"}) {
		t.Errorf("reject %+v", rv.Reject)
	}
	sk, err := b.svc.Reject(t.Context(), "demo", rv.Shown, "Owner")
	if err != nil || sk.TreeHash != rv.Reject.TreeHash {
		t.Fatal(sk.TreeHash, err)
	}
	if got := b.status(); got["b"] != skills.StatusApproved || got["a"] != skills.StatusPending {
		t.Fatalf("%v", got)
	}
}

func TestReviewBaselinesAreCapped(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	var src strings.Builder
	src.WriteString(`import { fn } from "popcan"` + "\n")
	const n = skills.MaxReviewBaselines + 3
	for i := range n {
		fmt.Fprintf(&src, "export const f%02d = fn({}, () => 1)\n", i)
	}
	for i := range n {
		b.approve(b.save(scripthost.Files{"index.ts": src.String(), "n.ts": fmt.Sprintf("export const n = %d\n", i)}), fmt.Sprintf("f%02d", i))
	}
	b.save(scripthost.Files{"index.ts": src.String(), "n.ts": "export const n = -1\n"})
	rv := b.review()
	if len(rv.Files) != skills.MaxReviewBaselines+2 {
		t.Fatalf("%d files", len(rv.Files))
	}
	if f := rv.Files[0]; f.Path != "index.ts" || f.Before != "" || !slices.Equal(f.Functions, []string{"f00", "f01", "f02"}) {
		t.Fatalf("functions past the cap do not get whole files: %+v", f.Functions)
	}
}

func TestRunOfADeletedSkillSavesNothing(t *testing.T) {
	t.Parallel()
	for name, recreate := range map[string]bool{"deleted": false, "a new skill took its name": true} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			ctx := t.Context()
			started, resume := make(chan struct{}), make(chan struct{})
			b.save(scripthost.Files{"index.ts": `import { fn, artifacts, step } from "popcan"
export const run = fn({ needs: ["artifacts"] }, () => { step("go"); artifacts.text("late", "secret") })`})
			done := make(chan error, 1)
			go func() {
				_, err := b.svc.Call(context.WithoutCancel(ctx), owner, "demo#run", nil, skills.Hooks{Step: func(string) {
					close(started)
					<-resume
				}})
				done <- err
			}()
			<-started
			if err := b.svc.Delete(ctx, "demo", "Owner"); err != nil {
				t.Fatal(err)
			}
			if recreate {
				b.save(scripthost.Files{"index.ts": "export const other = 1"})
			}
			close(resume)
			if err := <-done; err == nil {
				t.Error("the run of a deleted skill saved an artifact")
			}
			if l, err := b.q.ListSkillArtifacts(ctx, "demo"); err != nil || len(l) != 0 {
				t.Fatalf("%d artifacts left: %v", len(l), err)
			}
		})
	}
}

func TestDeleteAndSyncFinishWhatAFailureLeft(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	ctx := t.Context()
	src := scripthost.Files{"index.ts": module(map[string]string{"a": "kv:1"})}
	leave := func() {
		b.approve(b.save(src), "a")
		if _, err := skills.SQLArtifacts(b.q).Put(ctx, "demo", skills.SkillArtifact{ID: "a", Kind: skills.ArtifactText}, []byte("x")); err != nil {
			t.Fatal(err)
		}
		if _, err := b.svc.Repo().Delete("demo", "Owner"); err != nil {
			t.Fatal(err)
		}
	}
	gone := func(when string) {
		t.Helper()
		arts, _ := b.q.ListSkillArtifacts(ctx, "demo")
		approvals, _ := b.q.ListSkillApprovals(ctx, "demo")
		if _, err := b.svc.Get(ctx, "demo"); !errors.Is(err, skills.ErrNotFound) || len(arts) != 0 || len(approvals) != 0 {
			t.Fatalf("%s: %v, %d artifacts, %d approvals", when, err, len(arts), len(approvals))
		}
	}
	leave()
	if err := b.svc.Delete(ctx, "demo", "Owner"); err != nil {
		t.Fatalf("retrying a half-done delete: %v", err)
	}
	gone("delete")
	if err := b.svc.Delete(ctx, "demo", "Owner"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatalf("deleted twice: %v", err)
	}
	leave()
	if err := b.svc.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	gone("sync")
	if _, err := b.st.DB.ExecContext(ctx, `INSERT INTO skill_approvals (slug, name, tree_hash, needs, approved_at) VALUES ('demo', 'a', ?, '["kv"]', 1)`, strings.Repeat("0", 40)); err != nil {
		t.Fatal(err)
	}
	b.save(src)
	if rv := b.review(); !slices.Equal(rv.Needs.Added, []string{"kv"}) {
		t.Fatalf("a new skill inherited grants: %+v", rv.Needs)
	}
}
