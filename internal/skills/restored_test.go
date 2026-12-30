package skills_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/workspace"
)

func pending(t *testing.T, e env) []skills.SkillApply {
	t.Helper()
	all, err := e.svc.Applies(t.Context(), "", 50)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(all, func(a skills.SkillApply) bool { return a.Status != skills.ApplyPending })
}

func TestCodeOutOfABackupIsAQuestion(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	ctx := t.Context()
	now, err := e.svc.Get(ctx, "alone")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.OfferSkill(ctx, "bp_1", "alone", map[string]string{"index.ts": aloneSrc}); err != nil || len(pending(t, e)) != 0 {
		t.Fatalf("the same code is a question: %v", err)
	}
	old := aloneSrc + "// as it was\n"
	if err := e.svc.OfferSkill(ctx, "bp_1", "alone", map[string]string{"index.ts": old}); err != nil {
		t.Fatal(err)
	}
	asked := pending(t, e)
	if len(asked) != 1 {
		t.Fatalf("%+v", asked)
	}
	if got, err := e.svc.Get(ctx, "alone"); err != nil || got.TreeHash != now.TreeHash {
		t.Fatalf("the code changed before the owner agreed: %v", err)
	}
	if err := e.svc.Unoffer(ctx, "bp_2"); err != nil || len(pending(t, e)) != 1 {
		t.Fatalf("another part took the question back: %v", err)
	}
	for range 2 {
		if err := e.svc.Unoffer(ctx, "bp_1"); err != nil || len(pending(t, e)) != 0 {
			t.Fatalf("%v", err)
		}
	}
	if err := e.svc.OfferSkill(ctx, "bp_3", "alone", map[string]string{"index.ts": "export const = ;\n"}); !errors.Is(err, skills.ErrNotOffered) || len(pending(t, e)) != 0 {
		t.Fatalf("broken code: %v", err)
	}
	if err := e.svc.OfferSkill(ctx, "bp_4", "alone", map[string]string{"index.ts": old}); err != nil || len(pending(t, e)) != 1 {
		t.Fatalf("after broken code: %v", err)
	}
}

func TestASkillThatIsGoneIsOfferedWithTheSharedCodeItLoads(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	ctx := t.Context()
	if err := e.svc.Delete(ctx, "one", "Owner"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.OfferSkill(ctx, "bp_1", "one", map[string]string{"index.ts": usesShared, "../../shared/money.ts": "// old and not wanted\n"}); err != nil {
		t.Fatal(err)
	}
	asked := pending(t, e)
	if len(asked) != 1 {
		t.Fatalf("%+v", asked)
	}
	if _, err := e.svc.Get(ctx, "one"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatalf("it is here before the owner agreed: %v", err)
	}
	if err := e.svc.Unoffer(ctx, "bp_1"); err != nil || len(pending(t, e)) != 0 {
		t.Fatal(err)
	}
}

func TestAPageOutOfABackupIsAQuestion(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	ctx := t.Context()
	k := &pageKind{}
	e.svc.SetPrograms(workspace.PublicPage, k)
	put(t, e, map[string]string{pagePath: "// v2\n"})
	if names, err := e.svc.Pages(); err != nil || !slices.Equal(names, []string{"prices"}) {
		t.Fatalf("%q %v", names, err)
	}
	if err := e.svc.OfferPage(ctx, "bp_1", "prices", "// v2\n"); err != nil || len(pending(t, e)) != 0 {
		t.Fatalf("the same page: %v", err)
	}
	if err := e.svc.OfferPage(ctx, "bp_1", "prices", "// v1\n"); err != nil || len(pending(t, e)) != 1 || k.kept("prices") != "// v2\n" {
		t.Fatalf("%v %+v", err, pending(t, e))
	}
	if err := e.svc.Unoffer(ctx, "bp_1"); err != nil || len(pending(t, e)) != 0 {
		t.Fatal(err)
	}
	if err := e.svc.OfferPage(ctx, "bp_2", "prices", "bad"); !errors.Is(err, skills.ErrNotOffered) || len(pending(t, e)) != 0 {
		t.Fatalf("a bad page: %v", err)
	}
}
