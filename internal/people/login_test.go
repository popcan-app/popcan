package people_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/people"
)

func (h *house) guest(name string) people.Person {
	h.t.Helper()
	return ok[people.PersonInvitation](h.t)(h.Invite(h.t.Context(), people.PersonInput{Name: name}, nil)).Person
}

func TestEverybodyGetsALastingLogin(t *testing.T) {
	t.Parallel()
	h := newHouse(t)
	for _, x := range []struct{ name, want string }{
		{"Anna", "anna"},
		{"anna K.", "anna2"},
		{"Анна", "anna3"},
		{"Щукин Юрий", "shchukin"},
		{"Андрей", "andrey"},
		{"Zoë", "zoe"},
		{"Zoe\u0308", "zoe2"},
		{"Łukasz Đorđević", "lukasz"},
		{"Dr. Maria", "maria"},
		{"Jo", "jo"},
		{"J. R.", "jr"},
		{"李雷", "person2"},
		{"007", "person3"},
		{"Person", "person4"},
		{"Admin", "admin2"},
		{"Root", "root2"},
		{"2pac", "pac"},
		{"Wolfeschlegelsteinhausen", "wolfeschlegelsteinha"},
	} {
		if got := ok[string](t)(h.LoginOf(t.Context(), h.guest(x.name).ID)); got != x.want {
			t.Errorf("%s: %q, not %q", x.name, got, x.want)
		}
	}
}

func TestALastingLoginStaysAndIsNeverGivenOutAgain(t *testing.T) {
	t.Parallel()
	h := newHouse(t)
	ctx, anna := t.Context(), h.guest("Anna")
	ok[people.Person](t)(h.Update(ctx, anna.ID, people.PersonInput{Name: "Bella"}))
	if got := ok[string](t)(h.LoginOf(ctx, anna.ID)); got != "anna" {
		t.Error(got)
	}
	if err := h.Remove(ctx, anna.ID); err != nil {
		t.Fatal(err)
	}
	_, err := h.LoginOf(ctx, anna.ID)
	h.fails(err, people.ErrNotFound)
	if got := ok[string](t)(h.LoginOf(ctx, h.guest("Anna").ID)); got != "anna2" {
		t.Error(got)
	}
}

func TestSomebodyInvitedBeforeGetsALoginWhenItIsNeeded(t *testing.T) {
	t.Parallel()
	h := newHouse(t)
	ctx := t.Context()
	h.guest("Ben")
	if _, err := h.st.DB.ExecContext(ctx, "INSERT INTO people (id, name, webauthn_id, created_at) VALUES ('old', 'Ben', 'old', 1)"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if got := ok[string](t)(h.LoginOf(ctx, "old")); got != "ben2" {
			t.Error(got)
		}
	}
}
