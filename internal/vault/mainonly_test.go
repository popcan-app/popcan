package vault

import (
	"slices"
	"testing"
)

func TestALoginMayBeForTheMainProfileAlone(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	e, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "Shop", Username: "kim", Value: new("x1"), Apps: []string{"com.example.shop@0"}}, you)
	if err != nil {
		t.Fatal(err)
	}
	for app, want := range map[string]int{"com.example.shop": 1, "com.example.shop@10": 0} {
		if b, err := s.Bound(ctx, app, ""); err != nil || len(b) != want {
			t.Errorf("%s: bound %+v %v", app, b, err)
		}
		if l, err := s.List(ctx, "", "", "", app, "", 0); err != nil || len(l.Items) != want {
			t.Errorf("%s: listed %+v %v", app, l.Items, err)
		}
	}
	recs, err := s.AutofillRecords(ctx)
	if err != nil || len(recs) != 1 || len(recs[0].Apps) != 1 || !recs[0].Apps[0].Main || recs[0].Apps[0].Package != "com.example.shop" {
		t.Fatalf("%+v %v", recs, err)
	}
	if err := s.AutofillBindCert(ctx, e.ID, recs[0].Apps[0].Target, "C1"); err != nil {
		t.Fatal(err)
	}
	if recs, err = s.AutofillRecords(ctx); err != nil || recs[0].Apps[0].Cert != "C1" {
		t.Fatalf("%+v %v", recs, err)
	}
	if _, err := s.CreatePasskey(ctx, createReq("shop.example", algES256), e.ID, you); err != nil {
		t.Fatal(err)
	}
	if keys, err := s.Passkeys(ctx); err != nil || len(keys) != 1 || !slices.Equal(keys[0].Users, []int{0}) {
		t.Fatalf("%+v %v", keys, err)
	}
}
