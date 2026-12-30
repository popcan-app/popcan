package dropbox_test

import (
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/clouds/cloudtest"
	"github.com/popcan-app/popcan/internal/backup/clouds/dropbox"
	"github.com/popcan-app/popcan/internal/backup/clouds/dropbox/dropboxtest"
	"github.com/popcan-app/popcan/internal/backup/engine"
)

const under = ""

func start(t *testing.T) (*cloudtest.World, func() clouds.Drive) {
	w := dropboxtest.New(t)
	return w, func() clouds.Drive {
		g := clouds.Grant{Refresh: engine.NewSecret(w.Auth.Grant()), Account: dropboxtest.Account}
		return dropbox.New(w.Client()).Open(clouds.Client{ID: "client"}, g, clouds.Options{HTTP: w.Client(), Now: time.Now})
	}
}

func TestFiles(t *testing.T) { t.Parallel(); cloudtest.Files(t, start) }

func TestTheProgram(t *testing.T) { t.Parallel(); cloudtest.Engine(t, under, start) }

func TestTheSignInInUse(t *testing.T) {
	t.Parallel()
	w := dropboxtest.New(t)
	cloudtest.Signed(t, dropbox.New(w.Client()), w, dropboxtest.Account)
}

func TestTheOwnerPastesTheCode(t *testing.T) {
	t.Parallel()
	w := dropboxtest.New(t)
	p, c := dropbox.New(w.Client()), clouds.Client{ID: "client"}
	a, err := p.Ask(t.Context(), c)
	if err != nil || !a.Paste || a.Code != "" || a.Page == "" {
		t.Fatalf("%+v %v", a, err)
	}
	if _, err := p.Finish(t.Context(), c, a, "wrong"); !errors.Is(err, clouds.ErrCode) {
		t.Fatal(err)
	}
	g, err := p.Finish(t.Context(), c, a, w.Auth.Code+" ")
	if err != nil || g.Account != dropboxtest.Account || g.Name != dropboxtest.Mail {
		t.Fatalf("%+v %v", g, err)
	}
	if err := p.End(t.Context(), c, g); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Open(c, g, clouds.Options{HTTP: w.Client(), Now: time.Now}).Knock(t.Context()); !errors.Is(err, engine.ErrSignedOut) {
		t.Fatal(err)
	}
}
