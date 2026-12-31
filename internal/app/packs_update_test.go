package app

import (
	"context"
	"log/slog"
	"maps"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/packs"
	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/packs/sources"
)

type shopSource struct {
	oneSource
}

func (o *shopSource) List(context.Context) ([]sources.Source, error) {
	return []sources.Source{{ID: sources.Community, Name: "Community", Community: true}}, nil
}

func (o *shopSource) Packs(context.Context) ([]sources.Listed, error) {
	return []sources.Listed{{Source: sources.Community, Header: o.pack.Header, Digest: o.pack.Digest, SeenAt: 1}}, nil
}

func TestAServerAppOfAPackIsUpdatedAndGoesBack(t *testing.T) {
	t.Parallel()
	t.Run("another value", func(t *testing.T) {
		t.Parallel()
		updatesAndGoesBack(t, "", "    environment:\n", "    environment:\n      MORE: \"1\"\n")
	})
	t.Run("another image", func(t *testing.T) {
		t.Parallel()
		updatesAndGoesBack(t, "", "mealie:v3.33.0@sha256:43e3", "mealie:v3.34.0@sha256:53e3")
	})
	t.Run("another name of a part", func(t *testing.T) {
		t.Parallel()
		s := updatesAndGoesBack(t, "faces", "faces", "people")
		d, err := s.a.setupsOf().Get(t.Context(), mealApp)
		if err != nil || len(d.Services) != 2 || len(d.Include) != 1 || !d.Include[0].Use || d.Include[0].ID != "faces" {
			t.Errorf("going back switched something off: %v %+v", err, d.Include)
		}
	})
}

// updatesAndGoesBack goes to a version where next stands in place of old, and back. part is one the pack has from the start.
func updatesAndGoesBack(t *testing.T, part, old, next string) *setupEnv {
	t.Helper()
	s, _ := newOwnEnv(t, usual(nil))
	ctx := api.WithPrincipal(t.Context(), auth.Principal{Kind: "owner"})
	v1, err := s.a.packSources.Pack(ctx, sources.Community, mealApp)
	if err != nil {
		t.Fatal(err)
	}
	if part != "" {
		text := strings.Replace(string(v1.Files[packfile.ComposeFile]), "x-popcan:\n", "  more:\n    image: ghcr.io/mealie-recipes/more:v1@sha256:"+strings.Repeat("5", 64)+
			"\n    profiles: ["+part+"]\nx-popcan:\n  parts:\n    "+part+": {name: More, text: Does more., default: true}\n", 1)
		v1.Files = maps.Clone(v1.Files)
		v1.Files[packfile.ComposeFile] = []byte(text)
		v1.Digest = packfile.Digest(v1.Files)
	}
	from := &shopSource{oneSource{pack: v1}}
	o := s.a.packOptions(from)
	o.Processor = ""
	o.Log = slog.New(slog.NewTextHandler(os.Stderr, nil))
	svc := packs.New(o)
	t.Cleanup(func() { _ = svc.Close() })
	s.a.packs.Store(svc)
	if _, err := svc.Agree(ctx, packs.NoticeVersion); err != nil {
		t.Fatal(err)
	}
	card := func() packs.View {
		t.Helper()
		v, err := svc.Get(ctx, sources.Community, mealApp, nil)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	rests := func(err error) packs.View {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if v := card(); v.State != packs.Adding {
				if v.State != packs.Added {
					t.Fatalf("%+v\n%s", v, s.log)
				}
				return v
			}
		}
		t.Fatalf("it does not end: %+v", card())
		return packs.View{}
	}
	v := card()
	_, err = svc.Add(ctx, sources.Community, mealApp, packs.Yes{Digest: v.Digest, CardHash: v.CardHash})
	rests(err)

	const at = packfile.ComposeFile
	files := map[string][]byte{}
	maps.Copy(files, v1.Files)
	files[at] = []byte(strings.ReplaceAll(string(v1.Files[at]), old, next))
	if string(files[at]) == string(v1.Files[at]) {
		t.Fatal("nothing changed")
	}
	h := v1.Header
	h.Version++
	from.pack = packfile.Pack{Header: h, Files: files, Digest: packfile.Digest(files)}
	if v = card(); v.Waiting != h.Version || !svc.Alone(ctx, mealApp) {
		t.Fatalf("%+v", v)
	}
	_, err = svc.Update(ctx, sources.Community, mealApp, packs.Yes{Digest: v.Digest, CardHash: v.CardHash})
	if v = rests(err); v.Installed != h.Version || v.Back != h.Version-1 {
		t.Fatalf("%+v", v)
	}
	_, err = svc.Back(ctx, sources.Community, mealApp)
	if v = rests(err); v.Installed != h.Version-1 || v.Waiting != h.Version {
		t.Fatalf("%+v", v)
	}
	if heard := s.agent.all(); len(heard) != 0 {
		t.Errorf("a model was called: %q", heard)
	}
	return s
}
