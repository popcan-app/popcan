package doortest

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/door"
)

func TestTheFakes(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n := Names{Zone: "example.com"}
	for host, want := range map[string]string{"notes.example.com": "notes", "a.notes.example.com": "", "example.com": "", "notes.example.org": ""} {
		if app, ok := n.App(ctx, host); ok != (want != "") || ok && app != want {
			t.Errorf("%s: %s %v", host, app, ok)
		}
	}
	a := &Apps{}
	a.Set(door.Page{App: "notes", State: door.Open})
	if p, err := a.Page(ctx, "notes"); err != nil || p.State != door.Open {
		t.Error(p, err)
	}
	if _, err := a.Page(ctx, "photos"); !errors.Is(err, door.ErrNoApp) {
		t.Error(err)
	}
	r, anna := &Rights{}, door.Visitor{Session: "s", Person: "anna"}
	if err := r.May(ctx, anna, "notes"); !errors.Is(err, door.ErrClosed) {
		t.Error(err)
	}
	r.Allow("anna", "notes", true)
	if err := r.May(ctx, anna, "notes"); err != nil {
		t.Error(err)
	}
	r.End("s")
	if err := r.May(ctx, anna, "notes"); !errors.Is(err, door.ErrSignedOut) {
		t.Error(err)
	}
	if _, err := (Dialer{}).Dial(ctx, "notes", "web", 80); !errors.Is(err, door.ErrAway) {
		t.Error(err)
	}
}
