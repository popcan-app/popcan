package skills_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
)

func approveBody(rv skills.SkillReview, names ...string) string {
	b, _ := json.Marshal(map[string]any{"functions": names, "treeHash": rv.TreeHash, "reviewHash": rv.ReviewHash})
	return string(b)
}

func namesOf(rv skills.SkillReview) []string {
	out := []string{}
	for _, f := range rv.Functions {
		out = append(out, f.Name)
	}
	return out
}

func approveAll(t *testing.T, svc *skills.Service, slug string) skills.Skill {
	t.Helper()
	rv, err := svc.Review(t.Context(), slug)
	if err != nil {
		t.Fatal(err)
	}
	sk, err := svc.ApproveAnyway(t.Context(), slug, namesOf(rv), rv.Shown)
	if err != nil {
		t.Fatal(err)
	}
	return sk
}

func (b skillBench) wantPending(when string, want ...string) {
	b.t.Helper()
	got := []string{}
	for name, st := range b.status() {
		if st == skills.StatusPending {
			got = append(got, name)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		b.t.Fatalf("%s: pending %v, want %v", when, got, want)
	}
}

func TestAPIApproveNamesWhatItApproves(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	svc := skills.New(skills.MemoryRepo(clock), e.Store.Q, runnertest.New(t), skills.Deps{}, clock)
	skills.Register(e.API, svc)
	e.Start()
	e.Owner()
	if c, b := e.Do(http.MethodPut, "/api/v1/skills/demo", saveBody(map[string]string{"index.ts": module(map[string]string{"a": ":1", "b": ":1"})})); c != 200 {
		t.Fatal(c, b)
	}
	rv, err := svc.Review(t.Context(), "demo")
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{"treeHash":"` + rv.TreeHash + `"}`,
		`{"function":"","treeHash":"` + rv.TreeHash + `"}`,
		`{"functions":["a"],"treeHash":"` + rv.TreeHash + `"}`,
		strings.Replace(approveBody(rv, "a"), `["a"]`, `null`, 1),
		strings.Replace(approveBody(rv, "a"), `["a"]`, `[]`, 1),
	} {
		if c, b := e.Do(http.MethodPost, "/api/v1/skills/demo/approve", body); c != 422 {
			t.Errorf("%s: %d %s", body, c, b)
		}
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/skills/demo/approve", approveBody(rv, "")); c != 404 {
		t.Errorf("an empty name: %d %s", c, b)
	}
	if sk, _ := svc.Get(t.Context(), "demo"); sk.Functions[0].Status != skills.StatusPending || sk.Functions[1].Status != skills.StatusPending {
		t.Fatalf("approved without being named: %+v", sk.Functions)
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/skills/demo/approve", approveBody(rv, "b")); c != 200 || strings.Count(b, `"status":"approved"`) != 1 {
		t.Fatal(c, b)
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/skills/demo/approve", approveBody(rv, "a")); c != 409 {
		t.Fatalf("an answered review approved more: %d %s", c, b)
	}
}

func TestApproveCoversOnlyTheReview(t *testing.T) {
	t.Parallel()
	files := scripthost.Files{"index.ts": module(map[string]string{"a": ":1", "b": ":1", "c": ":1"})}
	approve := func(b skillBench, rv skills.SkillReview, names ...string) error {
		_, err := b.svc.Approve(b.t.Context(), "demo", names, rv.Shown)
		return err
	}
	revoke := func(b skillBench, name string) {
		b.t.Helper()
		if _, err := b.svc.Revoke(b.t.Context(), "demo", name); err != nil {
			b.t.Fatal(err)
		}
	}

	t.Run("another function was revoked", func(t *testing.T) {
		b := newBench(t)
		b.save(files)
		approveAll(t, b.svc, "demo")
		revoke(b, "b")
		rv := b.review()
		revoke(b, "a")
		if err := approve(b, rv, "b"); !errors.Is(err, skills.ErrChanged) {
			t.Errorf("a stale review approved: %v", err)
		}
		b.wantPending("after a refusal", "a", "b")
		if err := approve(b, b.review(), "b"); err != nil {
			t.Fatal(err)
		}
		b.wantPending("a revoked function stays revoked", "a")
	})
	t.Run("the same function was revoked", func(t *testing.T) {
		b := newBench(t)
		b.save(files)
		approveAll(t, b.svc, "demo")
		b.save(scripthost.Files{"index.ts": files["index.ts"], "n.ts": "export {}"})
		rv := b.review()
		revoke(b, "a")
		if err := approve(b, rv, "a"); !errors.Is(err, skills.ErrChanged) {
			t.Errorf("approved against a withdrawn baseline: %v", err)
		}
		if _, err := b.svc.Reject(t.Context(), "demo", rv.Shown, "Owner"); !errors.Is(err, skills.ErrChanged) {
			t.Errorf("rejected from a stale review: %v", err)
		}
		b.wantPending("after a refusal", "a", "b", "c")
	})
	t.Run("all names or none", func(t *testing.T) {
		b := newBench(t)
		b.save(files)
		if err := approve(b, b.review(), "c"); err != nil {
			t.Fatal(err)
		}
		rv := b.review()
		for _, c := range []struct {
			names []string
			want  error
		}{
			{nil, skills.ErrInvalid},
			{[]string{}, skills.ErrInvalid},
			{[]string{"a", ""}, skills.ErrNotFound},
			{[]string{"a", "nope"}, skills.ErrNotFound},
			{[]string{"a", "c"}, skills.ErrChanged},
		} {
			if err := approve(b, rv, c.names...); !errors.Is(err, c.want) {
				t.Errorf("%q: %v", c.names, err)
			}
			b.wantPending("after a refusal", "a", "b")
		}
		if _, err := b.st.DB.ExecContext(t.Context(), `CREATE TRIGGER fail BEFORE INSERT ON skill_approvals WHEN NEW.name = 'b' BEGIN SELECT RAISE(ABORT, 'no'); END`); err != nil {
			t.Fatal(err)
		}
		if err := approve(b, rv, "a", "b"); !errors.Is(err, skills.ErrStorage) {
			t.Errorf("failed write: %v", err)
		}
		b.wantPending("after a failed write", "a", "b")
	})
	t.Run("each function is granted its own needs", func(t *testing.T) {
		b := newBench(t)
		b.save(scripthost.Files{"index.ts": `export const meta = { hosts: ["b.example"] }` + "\n" + module(map[string]string{"a": "kv:1", "b": ":1"})})
		f := approveAll(t, b.svc, "demo").Functions
		if !slices.Equal(f[0].ApprovedNeeds, []string{"kv"}) || len(f[1].ApprovedNeeds) != 0 || len(f[0].NewHosts) != 0 || f[0].ApprovedAt == 0 {
			t.Fatalf("%+v", f)
		}
	})
}
