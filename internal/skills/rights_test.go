package skills_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/skills"
)

func TestAChangeListsTheRightsItAdds(t *testing.T) {
	t.Parallel()
	e, n := shop(t)
	stranger := skills.Caller{Kind: "token", ID: "tok_1", Allow: func(string) bool { return false }}
	propose := func(from, to string) skills.SkillApply {
		t.Helper()
		edit(t, e, stranger, from, to)
		res, err := e.svc.ApplyDraft(t.Context(), stranger, "Helper", "shop", "")
		if err != nil || !res.Review {
			t.Fatalf("%+v %v", res, err)
		}
		return n.proposed[len(n.proposed)-1]
	}
	names := func(rights []skills.SkillRight) string {
		var out strings.Builder
		for _, r := range rights {
			if r.Skill != "shop" {
				t.Fatalf("%+v", r)
			}
			out.WriteString(r.Name + " ")
		}
		return out.String()
	}
	a := propose(`hosts: ["api.example.com"], needs: ["net", "devices"]`, `hosts: ["api.example.com", "pay.example.com"], needs: ["net", "devices", "calendar.read"]`)
	if got := names(a.Added); got != "calendar.read host:pay.example.com " || names(a.Kept) != "devices host:api.example.com net " {
		t.Fatalf("added %q, kept %q", got, names(a.Kept))
	}
	l, err := e.svc.Applies(t.Context(), "", 5)
	if err != nil || len(l) == 0 || names(l[0].Added) != names(a.Added) {
		t.Fatalf("%+v %v", l, err)
	}
}

func TestRightsTheOwnerHasNotReviewedStayAdded(t *testing.T) {
	t.Parallel()
	e, n := shop(t)
	stranger := skills.Caller{Kind: "token", ID: "tok_1", Allow: func(string) bool { return false }}
	propose := func(from, to string) skills.SkillApply {
		t.Helper()
		edit(t, e, stranger, from, to)
		res, err := e.svc.ApplyDraft(t.Context(), stranger, "Helper", "shop", "")
		if err != nil || !res.Review {
			t.Fatalf("%+v %v", res, err)
		}
		return n.proposed[len(n.proposed)-1]
	}
	first := propose(`needs: ["net", "devices"]`, `needs: ["net", "devices", "calendar.read"]`)
	if _, err := e.svc.TakeDraft(t.Context(), first.ID); err != nil {
		t.Fatal(err)
	}
	second := propose(`needs: ["net", "devices", "calendar.read"]`, `needs: ["net", "devices", "calendar.read", "db"]`)
	if !slices.Contains(second.Added, skills.SkillRight{Name: "calendar.read", Skill: "shop"}) || slices.ContainsFunc(second.Kept, func(r skills.SkillRight) bool { return r.Name == "calendar.read" }) {
		t.Fatalf("added %+v, kept %+v", second.Added, second.Kept)
	}
}
