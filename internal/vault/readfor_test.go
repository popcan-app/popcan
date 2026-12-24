package vault

import (
	"errors"
	"testing"
	"time"
)

func TestAFeaturesReadsAreNotedOnceADay(t *testing.T) {
	svc, _, _ := newSvc(t)
	at := time.Unix(1_700_000_000, 0)
	svc.now = func() time.Time { return at }
	ctx := t.Context()
	pw := "mail-secret"
	e, err := svc.Create(ctx, StashInput{Kind: KindPassword, Name: "Mail", Value: &pw}, StashActor{Kind: "you"})
	if err != nil {
		t.Fatal(err)
	}
	read := func(feature string) {
		t.Helper()
		if v, err := svc.ReadFor(ctx, e.ID, feature); err != nil || v != pw {
			t.Fatal("wrong value", err)
		}
	}
	reads := func() map[string]int {
		t.Helper()
		got, err := svc.Get(ctx, e.ID)
		if err != nil {
			t.Fatal(err)
		}
		n := map[string]int{}
		for _, h := range got.History {
			n[h.Change+" "+h.StashActor.Kind+" "+h.StashActor.Name]++
		}
		return n
	}
	for range 288 {
		read("Mail")
		at = at.Add(5 * time.Minute)
	}
	read("calls")
	if n := reads(); n["read task Mail"] != 1 || n["read task calls"] != 1 || n["create you "] != 1 {
		t.Fatalf("after a day: %v", n)
	}
	read("Mail")
	if n := reads(); n["read task Mail"] != 2 {
		t.Fatalf("the next day is not noted: %v", n)
	}
	for range 3 {
		if _, err := svc.Resolve(ctx, e.Slug, StashActor{Kind: "skill", Name: "bills"}); err != nil {
			t.Fatal(err)
		}
	}
	if n := reads(); n["read skill bills"] != 3 {
		t.Fatalf("a skill's reads are not all noted: %v", n)
	}
	if _, err := svc.ReadFor(ctx, "stash_missing", "Mail"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}
