package places

import (
	"context"
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

func cloud(grant, account string) Place {
	return Place{Name: "Drive", Kind: KindGoogle, Account: account, AccountName: "a@example.com", Grant: engine.NewSecret(grant)}
}

func TestARenewedSignInIsNeverLost(t *testing.T) {
	o := options(t)
	b := open(t, o)
	renews := func(was, now string) func(context.Context, Place) error {
		return func(_ context.Context, p Place) error {
			return b.Renew(p.ID, engine.NewSecret(was), engine.NewSecret(now))
		}
	}
	p, err := b.Save(t.Context(), cloud("one", "1"), renews("one", "two"))
	must(t, err)
	if p.Grant.Open() != "two" {
		t.Errorf("added with %q", p.Grant.Open())
	}
	_, err = b.Save(t.Context(), Place{ID: p.ID, Kind: KindGoogle, Name: "Other"}, renews("two", "three"))
	must(t, err)
	must(t, b.Renew(p.ID, engine.NewSecret("three"), engine.NewSecret("four")))
	if err := b.Renew(p.ID, engine.NewSecret("three"), engine.NewSecret("old")); !errors.Is(err, ErrNotFound) {
		t.Errorf("an old token was taken: %v", err)
	}
	if _, err := b.Save(t.Context(), Place{ID: p.ID, Kind: KindGoogle, Name: "Bad"}, func(ctx context.Context, p Place) error {
		must(t, renews("four", "five")(ctx, p))
		return engine.ErrPlaceGone
	}); !errors.Is(err, engine.ErrPlaceGone) {
		t.Errorf("a failed test: %v", err)
	}
	got, err := open(t, o).Get(p.ID)
	must(t, err)
	if got.Grant.Open() != "five" || got.Name != "Other" {
		t.Errorf("kept %q of %q", got.Grant.Open(), got.Name)
	}
}

func TestACloudKeepsItsAccount(t *testing.T) {
	b := open(t, options(t))
	p := save(t, b, cloud("one", "1"))
	in := cloud("two", "2")
	in.ID = p.ID
	var field *Wrong
	if _, err := b.Save(t.Context(), in, nil); !errors.As(err, &field) || field.Field != "signIn" {
		t.Errorf("another account: %v", err)
	}
	in.Account = "1"
	if got := save(t, b, in); got.Grant.Open() != "two" {
		t.Errorf("a new sign-in was not kept")
	}
	if _, err := b.Save(t.Context(), Place{Name: "Drive", Kind: KindDropbox}, nil); !errors.As(err, &field) || field.Field != "signIn" {
		t.Errorf("without a sign-in: %v", err)
	}
}

func TestAddressesOfWebDAV(t *testing.T) {
	for in, want := range map[string]string{
		"cloud.example.com":                         "https://cloud.example.com",
		"https://cloud.example.com/dav/":            "https://cloud.example.com/dav",
		"https://cloud.example.com/remote.php/a b/": "https://cloud.example.com/remote.php/a%20b",
		"https://u:p@cloud.example.com/dav":         "",
		"https://cloud.example.com/a/../b":          "",
		"https://cloud.example.com/dav?x=1":         "",
	} {
		if got, ok := page(in); got != want || ok != (want != "") {
			t.Errorf("%s became %q", in, got)
		}
	}
}

func TestKindsBehindADoorThatIsClosed(t *testing.T) {
	b := open(t, options(t))
	for _, p := range []Place{
		cloud("one", "1"),
		{Name: "Shed", Kind: KindMachine, Machine: "m_aaaaaaaaaaaaaaaa"},
		{Name: "NC", Kind: KindWebDAV, Address: "https://cloud.example.com", User: "a@b", Password: engine.NewSecret("x")},
	} {
		if _, err := b.Browse(t.Context(), p); !errors.Is(err, ErrNotBuilt) {
			t.Errorf("%s answered %v", p.Kind, err)
		}
		if _, err := b.At(save(t, b, p)).Reach(t.Context(), "popcan"); !errors.Is(err, ErrNotBuilt) {
			t.Errorf("%s leads somewhere: %v", p.Kind, err)
		}
	}
}
