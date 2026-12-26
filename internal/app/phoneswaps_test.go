package app

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/phonefit"
)

type shelfOf struct {
	catalogue.Source
	versions []catalogue.Version
}

func (s shelfOf) App(_ context.Context, id string) (catalogue.App, error) {
	if id != "org.example.player" {
		return catalogue.App{}, catalogue.ErrNotFound
	}
	return catalogue.App{Package: id, Versions: s.versions}, nil
}

func (shelfOf) Open(context.Context, string, int64) (catalogue.Download, error) {
	return catalogue.Download{Body: io.NopCloser(strings.NewReader(""))}, nil
}

func TestAnAppGetsTheSameVersionOfTheSameSigner(t *testing.T) {
	t.Parallel()
	app := phonefit.App{Package: "org.example.player", Code: 13070208, Signers: []string{"a"}}
	v := func(code int64, name, abi, signer string) catalogue.Version {
		return catalogue.Version{Code: code, Name: name, ABIs: []string{abi}, Signers: []string{signer}}
	}
	for name, x := range map[string]struct {
		have []catalogue.Version
		want int64
	}{
		"a lower number":     {[]catalogue.Version{v(13070208, "3.7.2", "x86_64", "a"), v(13070206, "3.7.2", "arm64-v8a", "a")}, 13070206},
		"another version":    {[]catalogue.Version{v(13080006, "3.8.0", "arm64-v8a", "a")}, 0},
		"another signer":     {[]catalogue.Version{v(13070206, "3.7.2", "arm64-v8a", "b")}, 0},
		"only the old kind":  {[]catalogue.Version{v(13070208, "3.7.2", "x86_64", "a")}, 0},
		"nothing in the app": {[]catalogue.Version{{Code: 13070208, Signers: []string{"a"}}}, 13070208},
	} {
		from, _, ok := phoneSwaps{}.offer(t.Context(), []catalogue.Source{shelfOf{versions: x.have}}, "arm64", "3.7.2", app)
		if ok != (x.want != 0) || from.code != x.want {
			t.Errorf("%s: %d %v", name, from.code, ok)
		}
	}
	app.Signers = nil
	if _, _, ok := (phoneSwaps{}).offer(t.Context(), []catalogue.Source{shelfOf{versions: []catalogue.Version{v(13070208, "", "arm64-v8a", "a")}}}, "arm64", "", app); ok {
		t.Error("an app without a known signer got a file")
	}
}

func TestAFileOfTheOwnerIsForOneVersionAndWaitsAWeek(t *testing.T) {
	t.Parallel()
	a := &App{Config: config.Config{DataDir: t.TempDir()}, Fleet: &fleet.Manager{}}
	s := phoneSwaps{a}
	app := phonefit.App{Package: "org.example.game", Code: 7, Fate: phonefit.Off}
	if err := os.MkdirAll(s.dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.own("arm64", app), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	found := func(app phonefit.App) bool {
		if err := s.tidy(); err != nil {
			t.Fatal(err)
		}
		got, err := s.Find(t.Context(), "arm64", []phonefit.App{app})
		if err != nil {
			t.Fatal(err)
		}
		return got[app.Package].Fate == machines.AppFile
	}
	if !found(app) {
		t.Error("the next try does not find the file")
	}
	newer := app
	newer.Code++
	if found(newer) {
		t.Error("an app that was updated since gets the file of the old version")
	}
	old := time.Now().Add(-ownKeeps - time.Hour)
	if err := os.Chtimes(filepath.Join(s.dir(), "arm64-org.example.game-7.apk"), old, old); err != nil {
		t.Fatal(err)
	}
	if found(app) {
		t.Error("the file is kept for good")
	}
}
