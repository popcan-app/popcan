package vault

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/store/db"
)

func (s *Service) signInForTest(ctx context.Context, in SignIn) (slug, id string, err error) {
	err = s.SaveSignIn(ctx, in, you, func(*db.Queries) error { return nil }, func(_ *db.Queries, i, sl string) error { id, slug = i, sl; return nil })
	return slug, id, err
}

func TestSignInsAreBoundAndKept(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newSvc(t)
	in := SignIn{Client: true, Name: "Shop", Username: "kim@example.com", Password: "first-secret", App: "com.example.shop", Fields: []StashField{{Label: "PIN", Value: "4711"}}}
	_, id, err := s.signInForTest(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Bound(ctx, "com.example.shop", "")
	if err != nil || len(b) != 1 || b[0].ID != id || !b[0].HasPassword || !slices.Equal(b[0].Fields, []string{"PIN"}) || b[0].Username != "kim@example.com" {
		t.Fatalf("%+v %v", b, err)
	}
	for _, near := range []string{"com.example.sho", "com.example.shop2", "com.example.shop@10", "com.example", "", "%"} {
		if b, _ := s.Bound(ctx, near, ""); len(b) != 0 {
			t.Fatalf("%q matched", near)
		}
	}
	for part, want := range map[string]string{PartLogin: "kim@example.com", PartPassword: "first-secret", PartField + "PIN": "4711"} {
		if v, err := s.Part(ctx, id, part); err != nil || v != want {
			t.Fatalf("%s: %q %v", part, v, err)
		}
	}
	for _, part := range []string{PartCode, PartField + "nope", "value", ""} {
		if v, err := s.Part(ctx, id, part); err == nil || v != "" {
			t.Fatalf("%s: %q", part, v)
		}
	}

	in.Password, in.Fields = "second-secret", nil
	if _, again, err := s.signInForTest(ctx, in); err != nil || again == id {
		t.Fatalf("a client's answer replaced a saved password: %v", err)
	}
	in.Client = false
	if _, again, err := s.signInForTest(ctx, in); err != nil {
		t.Fatal(err)
	} else if v, _ := s.Part(ctx, again, PartPassword); v != "second-secret" {
		t.Fatal(v)
	}
	if err := s.SaveSignIn(ctx, SignIn{Name: "Lost", Password: "never-saved", App: "com.example.lost"}, you, func(*db.Queries) error { return ErrInvalid }, func(*db.Queries, string, string) error { return nil }); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if b, _ := s.Bound(ctx, "com.example.lost", ""); len(b) != 0 {
		t.Fatal("saved although the request was taken")
	}
}

func TestSealForIsBoundToItsID(t *testing.T) {
	s, _, _ := newSvc(t)
	sealed, err := s.SealFor("signin_1", []byte("private key"))
	if err != nil || bytes.Contains(sealed, []byte("private key")) {
		t.Fatal(err)
	}
	if got, err := s.OpenFor("signin_1", sealed); err != nil || string(got) != "private key" {
		t.Fatal(err)
	}
	if _, err := s.OpenFor("signin_2", sealed); err == nil {
		t.Fatal("opened for another request")
	}
}
