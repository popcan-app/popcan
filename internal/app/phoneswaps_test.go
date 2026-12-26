package app

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/catalogue"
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
