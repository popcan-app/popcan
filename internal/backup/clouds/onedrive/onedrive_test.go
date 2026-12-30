package onedrive_test

import (
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/clouds/cloudtest"
	"github.com/popcan-app/popcan/internal/backup/clouds/onedrive"
	"github.com/popcan-app/popcan/internal/backup/clouds/onedrive/onedrivetest"
	"github.com/popcan-app/popcan/internal/backup/engine"
)

const under = ""

func start(t *testing.T) (*cloudtest.World, func() clouds.Drive) {
	w := onedrivetest.New(t)
	return w, func() clouds.Drive {
		g := clouds.Grant{Refresh: engine.NewSecret(w.Auth.Grant()), Account: onedrivetest.Account}
		return onedrive.New(w.Client()).Open(clouds.Client{ID: "client"}, g, clouds.Options{HTTP: w.Client(), Now: time.Now})
	}
}

func TestFiles(t *testing.T) { t.Parallel(); cloudtest.Files(t, start) }

func TestTheProgram(t *testing.T) { t.Parallel(); cloudtest.Engine(t, under, start) }

func TestTheSignInInUse(t *testing.T) {
	t.Parallel()
	w := onedrivetest.New(t)
	cloudtest.Signed(t, onedrive.New(w.Client()), w, onedrivetest.Account)
}

func TestTheOwnerSignsIn(t *testing.T) {
	t.Parallel()
	w := onedrivetest.New(t)
	p, c := onedrive.New(w.Client()), clouds.Client{ID: "client"}
	a, err := p.Ask(t.Context(), c)
	if err != nil || a.Code != w.Auth.Code || a.Page == "" || a.Paste {
		t.Fatalf("%+v %v", a, err)
	}
	if _, err := p.Finish(t.Context(), c, a, ""); !errors.Is(err, clouds.ErrPending) {
		t.Fatal(err)
	}
	w.Auth.Deny()
	if _, err := p.Finish(t.Context(), c, a, ""); !errors.Is(err, clouds.ErrDenied) {
		t.Fatal(err)
	}
	w.Auth.Allow()
	g, err := p.Finish(t.Context(), c, a, "")
	if err != nil || g.Account != onedrivetest.Account || g.Name != onedrivetest.Name || g.Refresh.Empty() {
		t.Fatalf("%+v %v", g, err)
	}
	if _, err := p.Open(c, g, clouds.Options{HTTP: w.Client(), Now: time.Now}).Knock(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := p.End(t.Context(), c, g); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Open(c, g, clouds.Options{HTTP: w.Client(), Now: time.Now}).Knock(t.Context()); err != nil {
		t.Fatal("another server of the owner was signed out:", err)
	}
}
